package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"doramaw/internal/download"
	"doramaw/internal/logfile"
	"doramaw/internal/models"
	"doramaw/internal/resolve"
)

// EpisodeService exposes dubbed/subtitled episodes of catalog releases and
// queues their downloads. It ties the catalog, the extraction scenario runner
// and the download queue together.
type EpisodeService struct {
	app *App

	ovMu    sync.Mutex
	ovCache map[string]overviewEntry
}

type overviewEntry struct {
	at   time.Time
	data *models.SeasonOverview
}

// Overview cache limits: entries expire after a minute and, when the cache is
// full, the oldest ones are dropped so it does not grow with every visited
// season.
const (
	overviewTTL  = time.Minute
	overviewSize = 64
)

// errAlreadyQueued is returned by queueEpisode when the episode has a job.
var errAlreadyQueued = errors.New("уже в очереди")

func NewEpisodeService(a *App) *EpisodeService {
	return &EpisodeService{app: a, ovCache: map[string]overviewEntry{}}
}

func (e *EpisodeService) ServiceName() string { return "Серии" }

// isMovie reports that the release keeps its video sources at the release
// level instead of per-episode ones (films have no episode list in the API).
// The cached snapshot is enough here: the kind of a release never changes.
func (e *EpisodeService) isMovie(ctx context.Context, titleID string) bool {
	d, err := e.app.Catalog.TitleCached(ctx, titleID)
	return err == nil && d != nil && d.Kind == "movie"
}

// releaseSources returns the release-level downloadable tracks of a movie.
func (e *EpisodeService) releaseSources(ctx context.Context, titleID string) []models.Translation {
	list, err := e.app.Catalog.ReleaseSources(ctx, titleID)
	if err != nil {
		return []models.Translation{}
	}
	return list
}

// EpisodeTranslations lists downloadable tracks of exactly one episode.
func (e *EpisodeService) EpisodeTranslations(titleID string, season, episode int) ([]models.Translation, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if e.isMovie(ctx, titleID) {
		// у фильма один «эпизод»: источники живут в переводах релиза
		return sortTranslations(e.releaseSources(ctx, titleID)), nil
	}
	eps, err := e.app.episodeRefs(ctx, titleID, season)
	if err != nil {
		return nil, err
	}
	for _, ep := range eps {
		if ep.Number != episode {
			continue
		}
		list, err := e.app.Catalog.EpisodeTranslations(ctx, titleID, ep.Season, ep.Number, atoiSafe(ep.ID))
		if err != nil {
			return nil, err
		}
		out := make([]models.Translation, 0, len(list))
		for _, tr := range list {
			sources := usableSources(tr.Sources)
			if len(sources) == 0 {
				continue
			}
			tr.Sources = sources
			out = append(out, tr)
		}
		return sortTranslations(out), nil
	}
	return nil, errors.New("серия не найдена")
}

// Overview reports the voices, subtitles and original audio of a season and how
// many episodes each track covers. Results are cached for a minute because the
// scan costs one API request per episode — the tracks themselves are fetched
// live, so a new dub shows up on the next scan.
func (e *EpisodeService) Overview(titleID string, season int) (*models.SeasonOverview, error) {
	key := fmt.Sprintf("%s:%d", titleID, season)
	e.ovMu.Lock()
	if c, ok := e.ovCache[key]; ok && time.Since(c.at) < overviewTTL {
		e.ovMu.Unlock()
		return c.data, nil
	}
	e.ovMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if e.isMovie(ctx, titleID) {
		overview := &models.SeasonOverview{Season: season, Episodes: 1,
			Types: []models.TypeStat{}, Translations: []models.TranslationStat{}}
		for _, tr := range e.releaseSources(ctx, titleID) {
			kind := translationKind(tr.Title, tr.Type)
			overview.Translations = append(overview.Translations, models.TranslationStat{
				ID: tr.ID, Title: tr.Title, Type: kind, Episodes: 1, Total: 1,
				Numbers: []int{1}, Sources: tr.Sources,
			})
		}
		sort.SliceStable(overview.Translations, func(i, j int) bool {
			a, b := overview.Translations[i], overview.Translations[j]
			if kindOrder(a.Type) != kindOrder(b.Type) {
				return kindOrder(a.Type) < kindOrder(b.Type)
			}
			return a.Title < b.Title
		})
		return e.cacheOverview(key, overview), nil
	}
	eps, err := e.app.episodeRefs(ctx, titleID, season)
	if err != nil {
		return nil, err
	}
	overview := &models.SeasonOverview{Season: season, Episodes: len(eps),
		Types: []models.TypeStat{}, Translations: []models.TranslationStat{}}
	if len(eps) == 0 {
		return overview, nil
	}

	type agg struct {
		title    string
		kind     string
		episodes int
		numbers  []int
		sources  []models.TranslationSource
		seen     map[string]bool
	}
	stats := map[int]*agg{}
	typeCounts := map[string]int{}

	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, ep := range eps {
		wg.Add(1)
		go func(ep models.Episode) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			list, err := e.app.Catalog.EpisodeTranslations(ctx, titleID, ep.Season, ep.Number, atoiSafe(ep.ID))
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
				list, err = e.app.Catalog.EpisodeTranslations(ctx, titleID, ep.Season, ep.Number, atoiSafe(ep.ID))
			}
			if err != nil {
				return
			}
			kinds := map[string]bool{}
			mu.Lock()
			defer mu.Unlock()
			for _, tr := range list {
				sources := usableSources(tr.Sources)
				if len(sources) == 0 {
					continue
				}
				kind := translationKind(tr.Title, tr.Type)
				kinds[kind] = true
				st := stats[tr.ID]
				if st == nil {
					st = &agg{title: tr.Title, kind: kind, seen: map[string]bool{}}
					stats[tr.ID] = st
				}
				st.episodes++
				st.numbers = append(st.numbers, ep.Number)
				for _, src := range sources {
					k := fmt.Sprintf("%d:%d:%d", src.SourceID, src.LinkID, src.EpisodeID)
					if st.seen[k] {
						continue
					}
					st.seen[k] = true
					st.sources = append(st.sources, src)
				}
			}
			for kind := range kinds {
				typeCounts[kind]++
			}
		}(ep)
	}
	wg.Wait()

	for id, st := range stats {
		sort.Ints(st.numbers)
		overview.Translations = append(overview.Translations, models.TranslationStat{
			ID: id, Title: st.title, Type: st.kind, Episodes: st.episodes,
			Total: len(eps), Numbers: st.numbers, Sources: st.sources,
		})
	}
	sort.SliceStable(overview.Translations, func(i, j int) bool {
		a, b := overview.Translations[i], overview.Translations[j]
		if kindOrder(a.Type) != kindOrder(b.Type) {
			return kindOrder(a.Type) < kindOrder(b.Type)
		}
		if a.Episodes != b.Episodes {
			return a.Episodes > b.Episodes
		}
		return a.Title < b.Title
	})
	for _, kind := range []string{"voice", "subtitles", "auto_subtitles", "original"} {
		if n := typeCounts[kind]; n > 0 {
			overview.Types = append(overview.Types, models.TypeStat{Type: kind, Episodes: n})
		}
	}

	return e.cacheOverview(key, overview), nil
}

// cacheOverview stores a fresh overview, dropping expired entries and, when
// the cache is still over the limit, the oldest ones.
func (e *EpisodeService) cacheOverview(key string, overview *models.SeasonOverview) *models.SeasonOverview {
	now := time.Now()
	e.ovMu.Lock()
	defer e.ovMu.Unlock()
	for k, c := range e.ovCache {
		if now.Sub(c.at) >= overviewTTL {
			delete(e.ovCache, k)
		}
	}
	for len(e.ovCache) >= overviewSize {
		var oldest string
		var oldestAt time.Time
		for k, c := range e.ovCache {
			if oldest == "" || c.at.Before(oldestAt) {
				oldest, oldestAt = k, c.at
			}
		}
		delete(e.ovCache, oldest)
	}
	e.ovCache[key] = overviewEntry{at: now, data: overview}
	return overview
}

func sortTranslations(list []models.Translation) []models.Translation {
	out := append([]models.Translation(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := translationKind(out[i].Title, out[i].Type), translationKind(out[j].Title, out[j].Type)
		if kindOrder(a) != kindOrder(b) {
			return kindOrder(a) < kindOrder(b)
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// translationKind separates the original audio track from dubs: the API marks
// it as a voice track titled "Оригинал".
func translationKind(title, kind string) string {
	if kind == "voice" && isOriginalTitle(title) {
		return "original"
	}
	return kind
}

func isOriginalTitle(title string) bool {
	t := strings.ToLower(strings.TrimSpace(title))
	return t == "оригинал" || t == "original"
}

func kindOrder(kind string) int {
	switch kind {
	case "original":
		return 0
	case "voice":
		return 1
	case "subtitles":
		return 2
	case "auto_subtitles":
		return 3
	}
	return 4
}

// DownloadEpisodes starts queueing the chosen episodes in the background.
// Only the request itself is checked here (no title, no episodes, a batch of
// the same title already running): resolving sources costs network requests
// per episode, so the loop runs detached from the call and reports through
// "episodes:progress". The returned BatchResult is always empty; the totals
// come in the event with final = true.
func (e *EpisodeService) DownloadEpisodes(req models.BatchDownload) (*models.BatchResult, error) {
	if req.TitleID == "" {
		return nil, errors.New("не указан тайтл")
	}
	if len(req.Episodes) == 0 && len(req.Seasons) == 0 {
		return nil, errors.New("не выбраны серии")
	}
	if !e.app.batchTryLock(req.TitleID) {
		return nil, errBatchRunning
	}
	// Counted in subWg so App.Close waits for the batch instead of closing
	// the store under it.
	e.app.subWg.Add(1)
	go func() {
		defer e.app.subWg.Done()
		defer e.app.batchUnlock(req.TitleID)
		e.runBatch(req)
	}()
	return &models.BatchResult{Queued: []string{}, Failed: []models.EpisodeFailure{}}, nil
}

// errBatchRunning is returned when this title's episodes are already being queued.
var errBatchRunning = errors.New("серии этого тайтла уже добавляются в очередь")

// batchTryLock marks the title as having a batch in flight; a second start
// for the same title is refused.
func (a *App) batchTryLock(titleID string) bool {
	a.batchMu.Lock()
	defer a.batchMu.Unlock()
	if a.batchActive[titleID] {
		return false
	}
	if a.batchActive == nil {
		a.batchActive = map[string]bool{}
	}
	a.batchActive[titleID] = true
	return true
}

func (a *App) batchUnlock(titleID string) {
	a.batchMu.Lock()
	delete(a.batchActive, titleID)
	a.batchMu.Unlock()
}

// batchItem is one episode of a batch download with its season and number.
type batchItem struct {
	Season    int
	Number    int
	EpisodeID int
}

// planBatch строит очередь серий для одного или нескольких сезонов.
// refs — серии по сезону; only — фильтр номеров (пусто = все серии сезона).
func planBatch(refs map[int][]models.Episode, seasons []int, only []int) []batchItem {
	allowed := map[int]bool{}
	for _, n := range only {
		allowed[n] = true
	}
	var out []batchItem
	for _, s := range seasons {
		list := append([]models.Episode(nil), refs[s]...)
		sort.SliceStable(list, func(i, j int) bool { return list[i].Number < list[j].Number })
		for _, ep := range list {
			if len(only) > 0 && !allowed[ep.Number] {
				continue
			}
			out = append(out, batchItem{Season: s, Number: ep.Number, EpisodeID: atoiSafe(ep.ID)})
		}
	}
	return out
}

// runBatch resolves and queues the episodes one by one. The context is the
// watcher's one, so App.Close cancels a batch in progress.
func (e *EpisodeService) runBatch(req models.BatchDownload) {
	a := e.app
	ctx, cancel := context.WithTimeout(a.pollContext(), 10*time.Minute)
	defer cancel()
	seasons := req.Seasons
	if len(seasons) == 0 {
		seasons = []int{req.Season}
	}
	refs := map[int][]models.Episode{}
	var loadErr error
	for _, s := range seasons {
		eps, err := a.episodeRefs(ctx, req.TitleID, s)
		if err != nil {
			loadErr = err
			continue
		}
		refs[s] = eps
	}
	total := 0
	emit := func(p models.QueueProgress) {
		p.TitleID, p.Total = req.TitleID, total
		a.emit("episodes:progress", p)
	}
	if len(refs) == 0 {
		emit(models.QueueProgress{Final: true, Season: req.Season, Error: loadErr.Error()})
		return
	}
	plan := planBatch(refs, seasons, req.Episodes)
	total = len(plan)
	result := models.BatchResult{Queued: []string{}, Failed: []models.EpisodeFailure{}}
	for i, item := range plan {
		done := i + 1
		job, err := a.queueEpisode(ctx, queueRequest{
			TitleID: req.TitleID, EpisodeID: item.EpisodeID, Season: item.Season,
			Episode: item.Number, TranslationID: req.TranslationID, SourceID: req.SourceID,
			MaxQuality: req.MaxQuality, Label: req.Label, Conflict: req.Conflict,
		})
		if err != nil {
			result.Failed = append(result.Failed, models.EpisodeFailure{Episode: item.Number, Error: err.Error()})
			emit(models.QueueProgress{Done: done, Season: item.Season, Episode: item.Number, Error: err.Error()})
			continue
		}
		emit(models.QueueProgress{Done: done, Season: item.Season, Episode: item.Number, OK: true})
		result.Queued = append(result.Queued, job.ID)
	}
	// The last event repeats the totals so the dialog need not count them.
	// Season повторяет запрошенный, иначе одиночный диалог не узнает свой финал.
	emit(models.QueueProgress{Final: true, Season: req.Season, Queued: result.Queued, Failed: result.Failed})
}

// CheckExisting reports which episodes already have a target file on disk.
func (e *EpisodeService) CheckExisting(titleID string, season int, episodes []int) ([]models.ExistingFile, error) {
	out := []models.ExistingFile{}
	if titleID == "" || len(episodes) == 0 {
		return out, nil
	}
	t, err := e.app.Store.GetTitle(titleID)
	if err != nil {
		return nil, err
	}
	if t == nil || t.Name == "" {
		return out, nil
	}
	settings := e.app.Store.GetSettings()
	for _, n := range episodes {
		path := download.TargetPath(settings.DownloadDir, t.Name, season, n)
		if st, err := os.Stat(path); err == nil && !st.IsDir() {
			out = append(out, models.ExistingFile{
				TitleID: titleID, Season: season, Episode: n, Path: path,
			})
		}
	}
	return out, nil
}

type queueRequest struct {
	TitleID       string
	EpisodeID     int
	Season        int
	Episode       int
	TranslationID int
	SourceID      int
	MaxQuality    int
	Label         string
	Conflict      string
}

func (a *App) episodeRefs(ctx context.Context, titleID string, season int) ([]models.Episode, error) {
	out := []models.Episode{}
	seasons, err := a.Catalog.Season(ctx, titleID, 0)
	if err != nil {
		return nil, err
	}
	for _, ep := range seasons.Episodes {
		if season > 0 && ep.Season != season {
			continue
		}
		out = append(out, ep)
	}
	return out, nil
}

// queueEpisode resolves one episode into a playable source and adds a job.
// Фильмы приходят с EpisodeID=0: источники берутся из переводов релиза.
func (a *App) queueEpisode(ctx context.Context, req queueRequest) (*models.Job, error) {
	// While the folder is being moved a job would target the old directory,
	// which the move deletes afterwards.
	if movingDir.Load() {
		return nil, errors.New("идёт перенос папки загрузок, подождите")
	}
	if already, err := a.Store.JobForEpisode(req.TitleID, req.EpisodeID); err == nil && already {
		return nil, errAlreadyQueued
	}
	var translations []models.Translation
	if req.EpisodeID == 0 {
		list, err := a.Catalog.ReleaseSources(ctx, req.TitleID)
		if err != nil {
			return nil, err
		}
		translations = list
	} else {
		list, err := a.Catalog.EpisodeTranslations(ctx, req.TitleID, req.Season, req.Episode, req.EpisodeID)
		if err != nil {
			return nil, err
		}
		translations = list
	}
	if len(translations) == 0 {
		return nil, errors.New("нет доступных переводов")
	}
	sort.SliceStable(translations, func(i, j int) bool {
		return len(translations[i].Sources) > len(translations[j].Sources)
	})
	// The chosen translation goes first, but a dead source there (VK removes
	// videos often) must not block the download: fall back to the other
	// translations and sources instead of failing the episode.
	if req.TranslationID != 0 {
		sort.SliceStable(translations, func(i, j int) bool {
			return translations[i].ID == req.TranslationID
		})
	}
	var attempts []string
	for _, tr := range translations {
		sources := append([]models.TranslationSource(nil), tr.Sources...)
		sources = usableSources(sources)
		if len(sources) == 0 {
			continue
		}
		if req.SourceID != 0 {
			sort.SliceStable(sources, func(i, j int) bool {
				return sources[i].SourceID == req.SourceID
			})
		}
		for _, src := range sources {
			media, proxy, err := a.resolveSource(ctx, resolve.Request{
				SourceID: src.SourceID, URL: src.URL, LinkID: src.LinkID,
				EpisodeID: src.EpisodeID, ReleaseID: releaseID(req.TitleID),
				TranslationID: tr.ID, Action: "download",
				MaxQuality: req.MaxQuality, MaxQualitySet: true,
				Referer: src.Referer, Season: req.Season, Episode: req.Episode,
			})
			if err != nil || len(media) == 0 {
				msg := "источник недоступен"
				if err != nil {
					msg = err.Error()
				}
				attempts = append(attempts, src.SourceName+": "+msg)
				continue
			}
			best := bestMedia(media, req.MaxQuality)
			// Sources whose CDN refuses the token (Rezka/VX/VSD sometimes)
			// resolve into links that 404 on fetch. Verify before queueing so
			// the next source gets a chance instead of a failed job.
			if err := a.verifyMedia(ctx, best); err != nil {
				attempts = append(attempts, fmt.Sprintf("%s: %v", src.SourceName, err))
				continue
			}
			label := req.Label
			if label == "" {
				label = episodeLabel(req.Season, req.Episode, tr, src)
			}
			job, err := a.Downloads.Add(models.AddDownload{
				URL: best.URL, Kind: best.Kind, Headers: best.Headers, Proxy: proxy,
				TitleID: req.TitleID, Season: req.Season, Episode: req.Episode, Label: label,
				Translation: tr.Title, Conflict: req.Conflict,
				Variant: models.Variant{ID: "auto", Kind: best.Kind, URL: best.URL,
					Label: fmt.Sprintf("%dp", best.Quality), Height: best.Quality},
				SourceID: 0,
			})
			if err != nil {
				return nil, err
			}
			if err := a.Store.SetJobEpisode(job.ID, req.EpisodeID); err == nil {
				job.EpisodeID = req.EpisodeID
			}
			return job, nil
		}
	}
	if len(attempts) > 0 {
		return nil, errors.New(strings.Join(attempts, "; "))
	}
	return nil, errors.New("источники не найдены")
}

func usableSources(list []models.TranslationSource) []models.TranslationSource {
	out := make([]models.TranslationSource, 0, len(list))
	for _, s := range list {
		if s.URL == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

// verifyMedia checks the resolved manifest/file actually responds (200 or a
// byte-range 206) before the job is queued. Some CDNs (VK/OK) reject Range
// probes with HTTP 400, so a plain GET is tried as a fallback.
func (a *App) verifyMedia(ctx context.Context, m resolve.Media) error {
	if m.Kind == "browser" || m.Kind == "alloha" {
		// Маркер источника: ссылка появится только при старте загрузки.
		return nil
	}
	vctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	client := a.httpWithProxy(m.Proxy)
	check := func(withRange bool) (int, error) {
		req, err := http.NewRequestWithContext(vctx, http.MethodGet, m.URL, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", resolve.DefaultUA)
		if withRange {
			req.Header.Set("Range", "bytes=0-0")
		}
		for k, v := range m.Headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, io.LimitReader(resp.Body, 256<<10))
		return resp.StatusCode, nil
	}
	status, err := check(true)
	if err != nil {
		return err
	}
	if status == http.StatusBadRequest {
		if status, err = check(false); err != nil {
			return err
		}
	}
	if status == http.StatusOK || status == http.StatusPartialContent {
		return nil
	}
	return fmt.Errorf("ссылка недоступна (HTTP %d)", status)
}

// httpWithProxy returns a shared client for the proxy URL.
func (a *App) httpWithProxy(proxy string) *http.Client {
	a.proxyMu.Lock()
	defer a.proxyMu.Unlock()
	if c, ok := a.httpByProxy[proxy]; ok {
		return c
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxy != "" {
		if pu, err := url.Parse(proxy); err == nil && pu.Host != "" {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	c := &http.Client{Transport: transport, Timeout: 30 * time.Second}
	a.httpByProxy[proxy] = c
	return c
}

func bestMedia(list []resolve.Media, maxQuality int) resolve.Media {
	best := list[0]
	found := false
	for _, m := range list {
		if maxQuality > 0 && m.Quality > maxQuality {
			continue
		}
		if !found || m.Quality > best.Quality {
			best = m
			found = true
		}
	}
	return best
}

func episodeLabel(season, episode int, tr models.Translation, src models.TranslationSource) string {
	name := tr.Title
	if name == "" {
		name = src.SourceName
	}
	return fmt.Sprintf("S%02dE%02d · %s", season, episode, name)
}

func atoiSafe(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func releaseID(titleID string) int {
	if i := strings.LastIndexByte(titleID, ':'); i >= 0 {
		titleID = titleID[i+1:]
	}
	n, _ := strconv.Atoi(titleID)
	return n
}

// Subscription returns the watcher row for one title, if any.
func (e *EpisodeService) Subscription(titleID string) (*models.Subscription, error) {
	return e.app.Store.Subscription(titleID)
}

// Subscriptions
func (e *EpisodeService) Subscriptions() ([]models.Subscription, error) {
	return e.app.Store.Subscriptions()
}

func (e *EpisodeService) Subscribe(in models.SubscriptionInput) (*models.Subscription, error) {
	if in.TitleID == "" {
		return nil, errors.New("не указан тайтл")
	}
	if in.Season <= 0 {
		in.Season = 1
	}
	if in.FromEpisode <= 0 {
		in.FromEpisode = 1
	}
	name, poster := in.TitleID, ""
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if details, err := e.app.Catalog.TitleCached(ctx, in.TitleID); err == nil && details != nil {
		name = details.Name
		poster = details.PosterPath
	}
	sub := models.Subscription{
		TitleID: in.TitleID, TitleName: name, PosterPath: poster,
		TranslationID: in.TranslationID, SourceID: in.SourceID, Season: in.Season,
		FromEpisode: in.FromEpisode, MaxQuality: in.MaxQuality, Enabled: true,
	}
	if err := e.app.Store.SaveSubscription(sub); err != nil {
		return nil, err
	}
	saved, err := e.app.Store.Subscription(in.TitleID)
	if err != nil {
		return nil, err
	}
	return saved, nil
}

func (e *EpisodeService) Unsubscribe(titleID string) error {
	return e.app.Store.DeleteSubscription(titleID)
}

func (e *EpisodeService) SetEnabled(titleID string, enabled bool) (*models.Subscription, error) {
	sub, err := e.app.Store.Subscription(titleID)
	if err != nil || sub == nil {
		return nil, errors.New("подписка не найдена")
	}
	sub.Enabled = enabled
	if err := e.app.Store.SaveSubscription(*sub); err != nil {
		return nil, err
	}
	return e.app.Store.Subscription(titleID)
}

// CheckNow starts one subscription poll in the background and returns at
// once: polling can take minutes, the result lands in the subscriptions'
// lastCheckAt/lastError and the subscription:queued event. A second call
// while a check is running returns an error.
func (e *EpisodeService) CheckNow() error {
	a := e.app
	if !a.subMu.TryLock() {
		return errCheckRunning
	}
	// Counted in subWg so App.Close waits for the poll instead of closing
	// the store under it.
	a.subWg.Add(1)
	go func() {
		defer a.subWg.Done()
		defer a.subMu.Unlock()
		if err := a.pollSubscriptions(a.pollContext()); err != nil {
			logfile.Errorf("subscriptions: %v", err)
		}
	}()
	return nil
}
