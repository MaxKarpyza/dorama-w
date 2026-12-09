package download

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"doramaw/internal/media"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

type FileInfo struct {
	DurationMs int64
	Width      int
	Height     int
	VCodec     string
	ACodec     string
	Container  string
}

type ProbeFunc func(ctx context.Context, path string) (FileInfo, error)

// Job is the download job model exposed to the frontend.
type Job = models.Job

type runner struct {
	c      *counters
	cancel context.CancelFunc
}

type Manager struct {
	store    *store.Store
	settings func() models.Settings
	emit     func(string, any)
	client   *http.Client
	probeFn  ProbeFunc
	keyCache keyCache

	// browserResolve раскрывает browser://-маркер в реальную ссылку перед
	// стартом задачи (задаётся приложением, см. SetBrowserResolver).
	browserResolve func(ctx context.Context, marker string) (string, map[string]string, error)
	// allohaResolve открывает сессию источника по alloha://-маркеру.
	allohaResolve func(ctx context.Context, marker string) (AllohaSession, error)

	// OnState is called after every job status change (Android keeps the
	// foreground service in sync with the queue through it).
	OnState func()

	mu        sync.Mutex
	runners   map[string]*runner
	cancelled map[string]bool
	ctx       context.Context
	active    atomic.Int32
	limiter   atomic.Pointer[rate.Limiter]
	wg        sync.WaitGroup

	proxyMu      sync.Mutex
	proxyClients map[string]*http.Client

	// protoCache remembers for every ffmpeg binary whether it can open https
	// URLs on its own.
	protoMu    sync.Mutex
	protoCache map[string]bool
}

func NewManager(st *store.Store, settings func() models.Settings, emit func(string, any)) *Manager {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	m := &Manager{
		store:        st,
		settings:     settings,
		emit:         emit,
		runners:      map[string]*runner{},
		cancelled:    map[string]bool{},
		proxyClients: map[string]*http.Client{},
		protoCache:   map[string]bool{},
		client:       &http.Client{Transport: transport},
	}
	m.ApplySettings()
	return m
}

func (m *Manager) SetProbe(fn ProbeFunc) { m.probeFn = fn }

// SetBrowserResolver задаёт раскрытие browser://-маркеров перед стартом задачи.
func (m *Manager) SetBrowserResolver(fn func(ctx context.Context, marker string) (string, map[string]string, error)) {
	m.browserResolve = fn
}

// AllohaSession — сессия источника Alloha: текущая ссылка, заголовки и
// возможность открыть следующую сессию после исчерпания квоты.
type AllohaSession interface {
	URL() string
	Headers() map[string]string
	Refresh(ctx context.Context) (string, map[string]string, error)
	Close()
}

// SetAllohaResolver задаёт раскрытие alloha://-маркеров перед стартом задачи.
func (m *Manager) SetAllohaResolver(fn func(ctx context.Context, marker string) (AllohaSession, error)) {
	m.allohaResolve = fn
}

// ApplySettings rebuilds the global speed limiter.
func (m *Manager) ApplySettings() {
	kbps := m.settings().SpeedLimitKBps
	if kbps <= 0 {
		m.limiter.Store(nil)
		return
	}
	bytesPerSec := rate.Limit(kbps * 1024)
	burst := kbps * 1024 / 4
	if burst < 64*1024 {
		burst = 64 * 1024
	}
	m.limiter.Store(rate.NewLimiter(bytesPerSec, burst))
}

// clientFor returns the shared client, or a cached per-proxy client.
func (m *Manager) clientFor(proxy string) *http.Client {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return m.client
	}
	m.proxyMu.Lock()
	defer m.proxyMu.Unlock()
	if c, ok := m.proxyClients[proxy]; ok {
		return c
	}
	base, ok := m.client.Transport.(*http.Transport)
	if !ok {
		return m.client
	}
	u, err := url.Parse(proxy)
	if err != nil || u.Host == "" {
		return m.client
	}
	t := base.Clone()
	t.Proxy = http.ProxyURL(u)
	c := &http.Client{Transport: t}
	m.proxyClients[proxy] = c
	return c
}

// doerFor carries per-job headers (Referer and friends) on every request.
func (m *Manager) doerFor(h map[string]string, proxy string) *httpDoer {
	return &httpDoer{client: m.clientFor(proxy), limiter: m.limiter.Load(), headers: h}
}

// pickDefaultVariant returns the requested variant, or the best one that fits
// the height limit. When every variant is too tall, the smallest is returned.
func pickDefaultVariant(list []models.Variant, id string, maxHeight int) models.Variant {
	if len(list) == 0 {
		return models.Variant{}
	}
	if id != "" {
		for _, v := range list {
			if v.ID == id {
				return v
			}
		}
	}
	best := list[0]
	found := false
	for _, v := range list {
		if maxHeight > 0 && v.Height > maxHeight {
			continue
		}
		if !found || v.Height > best.Height || (v.Height == best.Height && v.Bandwidth > best.Bandwidth) {
			best = v
			found = true
		}
	}
	if found {
		return best
	}
	best = list[0]
	for _, v := range list {
		if v.Height > 0 && (best.Height == 0 || v.Height < best.Height) {
			best = v
		}
	}
	return best
}

func (m *Manager) ffmpegPath() string {
	p := m.settings().FFmpegPath
	if p == "" {
		p = media.DefaultFFmpeg()
	}
	if p == "" {
		p = "ffmpeg"
	}
	return p
}

func (m *Manager) Start(ctx context.Context) {
	m.mu.Lock()
	m.ctx = ctx
	m.mu.Unlock()
	m.ApplySettings()
	go func() {
		m.CleanupStaleTemp()
		m.NormalizeDownloads()
	}()
	jobs, err := m.store.UnfinishedJobs()
	if err != nil {
		return
	}
	autoResume := m.settings().AutoResume
	for _, j := range jobs {
		if autoResume {
			if err := m.store.SetJobStatus(j.ID, models.StatusQueued, ""); err == nil {
				m.dispatch(j.ID)
			}
		} else {
			_ = m.store.SetJobStatus(j.ID, models.StatusPaused, "")
			m.emitState(j.ID, models.StatusPaused, "")
		}
	}
}

func (m *Manager) Stop() {
	m.mu.Lock()
	for _, r := range m.runners {
		r.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
	jobs, _ := m.store.UnfinishedJobs()
	for _, j := range jobs {
		_ = m.store.SetJobStatus(j.ID, models.StatusPaused, "")
	}
}

func (m *Manager) Add(req models.AddDownload) (*models.Job, error) {
	url := strings.TrimSpace(req.URL)
	if url == "" {
		return nil, errors.New("пустая ссылка")
	}
	kind := req.Kind
	variant := req.Variant
	label := req.Label
	if kind == "" || variant.URL == "" {
		baseCtx := m.ctx
		if baseCtx == nil {
			baseCtx = context.Background()
		}
		ctx, cancel := context.WithTimeout(baseCtx, 45*time.Second)
		defer cancel()
		probe, err := m.ProbeHeadersProxy(ctx, url, req.Headers, req.Proxy)
		if err != nil {
			return nil, err
		}
		kind = probe.Kind
		if len(probe.Variants) > 0 {
			variant = pickDefaultVariant(probe.Variants, req.Variant.ID, m.settings().MaxHeight)
		}
		if label == "" {
			label = probe.SuggestedName
		}
	}
	titleName := ""
	if req.TitleID != "" {
		if t, err := m.store.GetTitle(req.TitleID); err == nil && t != nil {
			titleName = t.Name
		}
	}
	if label == "" {
		label = urlBaseName(url)
	}
	job := models.Job{
		ID: uuid.NewString(), TitleID: req.TitleID, TitleName: titleName,
		Season: req.Season, Episode: req.Episode, Label: label,
		Translation: req.Translation, Conflict: req.Conflict,
		URL: url, Headers: req.Headers, Proxy: req.Proxy, Kind: kind, VariantID: variant.ID, Variant: variant, Status: models.StatusQueued,
	}
	if err := m.store.CreateJob(job); err != nil {
		return nil, err
	}
	m.emitState(job.ID, job.Status, "")
	m.dispatch(job.ID)
	return &job, nil
}

func (m *Manager) Jobs() ([]models.Job, error) { return m.store.Jobs() }

func (m *Manager) dispatch(id string) {
	baseCtx := m.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	ctx, cancel := context.WithCancel(baseCtx)
	r := &runner{c: &counters{}, cancel: cancel}
	// The runner is registered under the lock: a repeated Resume for the same
	// job must not start a second copy that would delete the first one's entry.
	m.mu.Lock()
	if _, running := m.runners[id]; running {
		cancel()
		m.mu.Unlock()
		return
	}
	m.runners[id] = r
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.runners, id)
			m.mu.Unlock()
		}()
		if !m.acquire(ctx) {
			m.mu.Lock()
			wasCancelled := m.cancelled[id]
			m.mu.Unlock()
			if wasCancelled {
				_ = m.store.SetJobStatus(id, models.StatusCancelled, "")
				m.emitState(id, models.StatusCancelled, "")
			} else {
				_ = m.store.SetJobStatus(id, models.StatusPaused, "")
				m.emitState(id, models.StatusPaused, "")
			}
			return
		}
		defer m.active.Add(-1)
		m.runJob(ctx, id, r)
	}()
}

func (m *Manager) acquire(ctx context.Context) bool {
	for {
		maxJobs := m.settings().MaxJobs
		if maxJobs < 1 {
			maxJobs = 1
		}
		// Compare and increment in one step, otherwise two runners can pass
		// the check together and push the count above MaxJobs.
		for n := m.active.Load(); n < int32(maxJobs); n = m.active.Load() {
			if m.active.CompareAndSwap(n, n+1) {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (m *Manager) runJob(ctx context.Context, id string, r *runner) {
	job, err := m.store.Job(id)
	if err != nil || job == nil {
		return
	}
	if job.Status == models.StatusDone || job.Status == models.StatusCancelled {
		return
	}
	settings := m.settings()
	workDir := filepath.Join(settings.DownloadDir, ".tmp", id)
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		m.fail(job, err)
		return
	}
	defer m.cleanupIfFinal(job)
	m.setStatus(job, models.StatusProbing, "")
	// Маркер резолвится браузером прямо перед стартом; раскрытая ссылка живёт
	// только в памяти задачи — в store остаётся маркер, поэтому повторный
	// запуск снова резолвится заново.
	if strings.HasPrefix(job.URL, "alloha://") {
		if m.allohaResolve == nil {
			m.setStatus(job, models.StatusFailed, "резолв Alloha недоступен")
			return
		}
		session, err := m.allohaResolve(ctx, job.URL)
		if err != nil {
			m.fail(job, err)
			return
		}
		defer session.Close()
		link := session.URL()
		job.URL = link
		job.Variant.URL = link
		job.Variant.Kind = "hls"
		job.HeadersFn = session.Headers
		job.SegmentRefresh = func(ctx context.Context) (string, map[string]string, error) {
			return session.Refresh(ctx)
		}
		job.Kind = "hls"
	}
	if strings.HasPrefix(job.URL, "browser://") {
		if m.browserResolve == nil {
			m.setStatus(job, models.StatusFailed, "браузерный резолв недоступен")
			return
		}
		link, headers, err := m.browserResolve(ctx, job.URL)
		if err != nil {
			m.fail(job, err)
			return
		}
		job.URL = link
		// Движок берёт адрес из Variant.URL — маркер там же, что и в job.URL.
		job.Variant.URL = link
		job.Variant.Kind = "hls"
		if job.Headers == nil {
			job.Headers = map[string]string{}
		}
		for k, v := range headers {
			job.Headers[k] = v
		}
		job.Kind = "hls"
	}
	if job.Kind == "" {
		probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		probe, err := m.ProbeHeadersProxy(probeCtx, job.URL, nil, job.Proxy)
		cancel()
		if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			// The source did not answer in time; this is not a user pause.
			err = &sourceTimeoutError{Err: err}
		}
		if err != nil {
			m.fail(job, err)
			return
		}
		job.Kind = probe.Kind
	}
	m.setStatus(job, models.StatusDownloading, "")

	tickDone := make(chan struct{})
	go m.ticker(ctx, job.ID, r.c, tickDone)

	var p *produced
	var runErr error
	switch job.Kind {
	case "hls":
		p, runErr = m.runHLS(ctx, job, r.c, workDir)
	case "dash":
		p, runErr = m.runDASH(ctx, job, r.c, workDir)
	case "file":
		p, runErr = m.runFile(ctx, job, r.c, workDir)
	default:
		p, runErr = m.runFFmpeg(ctx, job, r.c, workDir, job.URL)
	}
	if runErr == nil {
		m.setStatus(job, models.StatusMuxing, "")
		var out string
		out, runErr = m.finalize(ctx, job, p, workDir)
		if runErr == nil {
			m.complete(job, out)
		}
	}
	close(tickDone)
	if runErr != nil {
		m.handleFailure(job, runErr)
	}
}

func (m *Manager) ticker(ctx context.Context, id string, c *counters, done chan struct{}) {
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	var lastBytes int64
	var lastAt = time.Now()
	ticks := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			now := time.Now()
			bytes := c.bytesDone.Load()
			elapsed := now.Sub(lastAt).Seconds()
			speed := int64(0)
			if elapsed > 0 {
				speed = int64(float64(bytes-lastBytes) / elapsed)
			}
			if speed < 0 {
				speed = 0
			}
			c.speed.Store(speed)
			lastBytes = bytes
			lastAt = now
			m.emitProgress(id, c, models.StatusDownloading)
			ticks++
			if ticks%5 == 0 {
				_ = m.store.SetJobProgress(id, bytes, c.bytesTotal.Load(), speed,
					int(c.segDone.Load()), int(c.segTotal.Load()))
			}
		}
	}
}

func (m *Manager) emitProgress(id string, c *counters, status string) {
	p := models.DownloadProgress{ID: id, Status: status, BytesDone: c.bytesDone.Load(),
		BytesTotal: c.bytesTotal.Load(), SpeedBps: c.speed.Load(),
		SegmentsDone: int(c.segDone.Load()), SegmentsTotal: int(c.segTotal.Load())}
	switch {
	case p.SegmentsTotal > 0:
		p.Percent = float64(p.SegmentsDone) / float64(p.SegmentsTotal) * 100
	case p.BytesTotal > 0:
		p.Percent = float64(p.BytesDone) / float64(p.BytesTotal) * 100
	}
	if p.Percent > 100 {
		p.Percent = 100
	}
	if p.BytesTotal > 0 && p.SpeedBps > 0 && p.BytesDone < p.BytesTotal {
		p.ETASec = int((p.BytesTotal - p.BytesDone) / p.SpeedBps)
	}
	m.emit("download:progress", p)
}

func (m *Manager) setStatus(job *models.Job, status, errMsg string) {
	job.Status = status
	job.Error = errMsg
	_ = m.store.SetJobStatus(job.ID, status, errMsg)
	m.emitState(job.ID, status, errMsg)
}

func (m *Manager) emitState(id, status, errMsg string) {
	m.emit("download:state", models.DownloadState{ID: id, Status: status, Error: errMsg})
	if m.OnState != nil {
		m.OnState()
	}
}

func (m *Manager) complete(job *models.Job, out string) {
	job.Status = models.StatusDone
	job.OutputPath = out
	job.Error = ""
	if info, err := os.Stat(out); err == nil {
		job.BytesTotal = info.Size()
		job.BytesDone = info.Size()
	}
	_ = m.store.SetJobOutput(job.ID, out)
	_ = m.store.SetJobProgress(job.ID, job.BytesDone, job.BytesTotal, 0, job.SegmentsTotal, job.SegmentsTotal)
	_ = m.store.SetJobStatus(job.ID, models.StatusDone, "")
	m.indexFile(job, out)
	m.emitState(job.ID, models.StatusDone, "")
}

func (m *Manager) indexFile(job *models.Job, out string) {
	file := models.LocalFile{Path: out, TitleID: job.TitleID, Season: job.Season, Episode: job.Episode}
	if info, err := os.Stat(out); err == nil {
		file.Size = info.Size()
	}
	if m.probeFn != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if info, err := m.probeFn(ctx, out); err == nil {
			file.DurationMs = info.DurationMs
			file.Width = info.Width
			file.Height = info.Height
			file.VCodec = info.VCodec
			file.ACodec = info.ACodec
			file.Container = info.Container
		}
	}
	if id, err := m.store.UpsertLocalFile(file); err == nil && job.TitleID != "" {
		_ = m.store.AttachLocalFile(id, job.TitleID, job.Season, job.Episode, "download")
	}
	m.emit("library:changed", models.LibraryChanged{TitleID: job.TitleID})
}

func (m *Manager) handleFailure(job *models.Job, err error) {
	m.mu.Lock()
	wasCancelled := m.cancelled[job.ID]
	m.mu.Unlock()
	// Only a cancelled context means a pause (user, app stop). An expired
	// deadline of a source probe is a failure with its own message.
	var timeout *sourceTimeoutError
	if errors.As(err, &timeout) {
		m.fail(job, err)
		return
	}
	if errors.Is(err, context.Canceled) {
		if wasCancelled {
			m.setStatus(job, models.StatusCancelled, "")
			m.cleanup(job.ID)
			return
		}
		m.setStatus(job, models.StatusPaused, "")
		return
	}
	m.fail(job, err)
}

func (m *Manager) fail(job *models.Job, err error) {
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	m.setStatus(job, models.StatusFailed, msg)
}

func (m *Manager) Pause(id string) error {
	m.mu.Lock()
	if r, ok := m.runners[id]; ok {
		r.cancel()
	}
	m.mu.Unlock()
	if job, err := m.store.Job(id); err == nil && job != nil {
		switch job.Status {
		case models.StatusQueued, models.StatusProbing:
			m.setStatus(job, models.StatusPaused, "")
		}
	}
	return nil
}

func (m *Manager) Resume(id string) error {
	job, err := m.store.Job(id)
	if err != nil {
		return err
	}
	if job == nil {
		return errors.New("задача не найдена")
	}
	if job.Status == models.StatusDone {
		return nil
	}
	m.mu.Lock()
	delete(m.cancelled, id)
	m.mu.Unlock()
	if err := m.store.SetJobStatus(id, models.StatusQueued, ""); err != nil {
		return err
	}
	m.emitState(id, models.StatusQueued, "")
	m.dispatch(id)
	return nil
}

func (m *Manager) Cancel(id string) error {
	job, err := m.store.Job(id)
	if err != nil || job == nil {
		return err
	}
	m.mu.Lock()
	m.cancelled[id] = true
	r, running := m.runners[id]
	m.mu.Unlock()
	if running {
		r.cancel()
		return nil
	}
	m.setStatus(job, models.StatusCancelled, "")
	m.cleanup(id)
	return nil
}

func (m *Manager) Remove(id string, deleteFile bool) error {
	job, err := m.store.Job(id)
	if err != nil {
		return err
	}
	if job == nil {
		return nil
	}
	m.mu.Lock()
	m.cancelled[id] = true
	if r, ok := m.runners[id]; ok {
		r.cancel()
	}
	m.mu.Unlock()
	m.waitRunnerGone(id)
	if deleteFile && job.OutputPath != "" {
		_ = os.Remove(job.OutputPath)
		if f, err := m.store.LocalFileByPath(job.OutputPath); err == nil && f != nil {
			_ = m.store.DeleteLocalFile(f.ID)
		}
	}
	m.cleanup(id)
	return m.store.DeleteJob(id)
}

func (m *Manager) Clear() error {
	jobs, err := m.store.Jobs()
	if err != nil {
		return err
	}
	for _, job := range jobs {
		switch job.Status {
		case models.StatusDone, models.StatusFailed, models.StatusCancelled:
		default:
			continue
		}
		if err := m.Remove(job.ID, false); err != nil {
			return err
		}
	}
	return nil
}

// waitRunnerGone blocks until the job's runner has exited, so it cannot write
// segment rows or temp files after the job is deleted from the store. A runner
// that refuses to stop is abandoned after runnerStopTimeout.
func (m *Manager) waitRunnerGone(id string) {
	deadline := time.Now().Add(15 * time.Second)
	for {
		m.mu.Lock()
		_, running := m.runners[id]
		m.mu.Unlock()
		if !running || time.Now().After(deadline) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (m *Manager) cleanup(id string) {
	dir := filepath.Join(m.settings().DownloadDir, ".tmp", id)
	_ = os.RemoveAll(dir)
}

func (m *Manager) String() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return fmt.Sprintf("download.Manager(runners=%d)", len(m.runners))
}

// PauseAllAndWait pauses every unfinished job and waits until all runners
// have stopped, so files in the download dir are no longer written to.
func (m *Manager) PauseAllAndWait() {
	jobs, _ := m.store.UnfinishedJobs()
	m.mu.Lock()
	for _, j := range jobs {
		if r, ok := m.runners[j.ID]; ok {
			r.cancel()
		}
	}
	m.mu.Unlock()
	m.wg.Wait()
	for _, j := range jobs {
		_ = m.store.SetJobStatus(j.ID, models.StatusPaused, "")
		m.emitState(j.ID, models.StatusPaused, "")
	}
}

// PauseAll pauses every unfinished job: each runner is cancelled and queued
// or probing jobs switch to the paused status right away. Running jobs switch
// to paused by themselves once their runner notices the cancellation.
func (m *Manager) PauseAll() error {
	jobs, err := m.store.UnfinishedJobs()
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if err := m.Pause(job.ID); err != nil {
			return err
		}
	}
	return nil
}

// ResumeAll resumes every paused or failed job. Concurrency is still limited
// by MaxJobs: extra jobs wait in the queue for a free slot.
func (m *Manager) ResumeAll() error {
	jobs, err := m.store.Jobs()
	if err != nil {
		return err
	}
	for _, job := range jobs {
		switch job.Status {
		case models.StatusPaused, models.StatusFailed:
			if err := m.Resume(job.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

// EmitMove reports folder-move progress to the frontend.
func (m *Manager) EmitMove(p models.DirMoveProgress) {
	m.emit("download:move", p)
}
