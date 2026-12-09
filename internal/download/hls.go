package download

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

type hlsKey struct {
	Method string
	URI    string
	IV     []byte
}

type hlsMap struct {
	URL        string
	RangeStart int64
	RangeEnd   int64
}

type hlsRendition struct {
	Type    string
	GroupID string
	Name    string
	Lang    string
	URI     string
	Default bool
}

type hlsVariant struct {
	Bandwidth   int
	Width       int
	Height      int
	Codecs      string
	URL         string
	AudioGroup  string
	SubGroup    string
	AudioURL    string
	SubtitleURL string
}

type hlsSegment struct {
	URL        string
	Seq        int64
	Duration   float64
	RangeStart int64
	RangeEnd   int64
	Key        *hlsKey
	Map        *hlsMap
}

type hlsPlaylist struct {
	Master     bool
	Variants   []hlsVariant
	Renditions []hlsRendition
	Segments   []hlsSegment
	EndList    bool
	Duration   float64
}

func parseHLS(body, baseURL string) (*hlsPlaylist, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	pl := &hlsPlaylist{}
	lines := strings.Split(strings.ReplaceAll(strings.TrimPrefix(body, "\ufeff"), "\r\n", "\n"), "\n")
	var pendingVariant *hlsVariant
	var pendingDuration float64
	var haveDuration bool
	var pendingRange *[2]int64
	var pendingMap *hlsMap
	var currentKey *hlsKey
	var seq int64
	var lastRangeEnd int64 = -1
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "#EXT-X-MEDIA:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-MEDIA:"))
			r := hlsRendition{
				Type:    attrs["TYPE"],
				GroupID: attrs["GROUP-ID"],
				Name:    attrs["NAME"],
				Lang:    attrs["LANGUAGE"],
				URI:     resolveRef(base, attrs["URI"]),
				Default: attrs["DEFAULT"] == "YES",
			}
			pl.Renditions = append(pl.Renditions, r)
		case strings.HasPrefix(line, "#EXT-X-STREAM-INF:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-STREAM-INF:"))
			v := &hlsVariant{Bandwidth: atoi(attrs["BANDWIDTH"]), Codecs: attrs["CODECS"],
				AudioGroup: attrs["AUDIO"], SubGroup: attrs["SUBTITLES"]}
			if res := attrs["RESOLUTION"]; res != "" {
				if x := strings.IndexByte(res, 'x'); x > 0 {
					v.Width = atoi(res[:x])
					v.Height = atoi(res[x+1:])
				}
			}
			pendingVariant = v
		case strings.HasPrefix(line, "#EXT-X-KEY:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-KEY:"))
			if strings.EqualFold(attrs["METHOD"], "NONE") || attrs["METHOD"] == "" {
				currentKey = nil
				continue
			}
			key := &hlsKey{Method: attrs["METHOD"], URI: resolveRef(base, attrs["URI"])}
			if iv := attrs["IV"]; strings.HasPrefix(strings.ToLower(iv), "0x") {
				if b, err := hex.DecodeString(iv[2:]); err == nil && len(b) == 16 {
					key.IV = b
				}
			}
			currentKey = key
		case strings.HasPrefix(line, "#EXT-X-MAP:"):
			attrs := parseAttrs(strings.TrimPrefix(line, "#EXT-X-MAP:"))
			m := &hlsMap{URL: resolveRef(base, attrs["URI"]), RangeStart: -1, RangeEnd: -1}
			if br := attrs["BYTERANGE"]; br != "" {
				m.RangeStart, m.RangeEnd = parseByteRange(br, 0)
			}
			pendingMap = m
		case strings.HasPrefix(line, "#EXT-X-BYTERANGE:"):
			start, end := parseByteRange(strings.TrimPrefix(line, "#EXT-X-BYTERANGE:"), lastRangeEnd+1)
			pendingRange = &[2]int64{start, end}
			lastRangeEnd = end
		case strings.HasPrefix(line, "#EXTINF:"):
			dur := strings.TrimPrefix(line, "#EXTINF:")
			if i := strings.IndexByte(dur, ','); i >= 0 {
				dur = dur[:i]
			}
			pendingDuration, _ = strconv.ParseFloat(strings.TrimSpace(dur), 64)
			haveDuration = true
		case strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"):
			seq, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:")), 10, 64)
		case line == "#EXT-X-ENDLIST":
			pl.EndList = true
		case strings.HasPrefix(line, "#"):
			continue
		default:
			uri := resolveRef(base, line)
			if pendingVariant != nil {
				pendingVariant.URL = uri
				pl.Variants = append(pl.Variants, *pendingVariant)
				pendingVariant = nil
				continue
			}
			seg := hlsSegment{URL: uri, Seq: seq + int64(len(pl.Segments)), Duration: pendingDuration,
				RangeStart: -1, RangeEnd: -1}
			if haveDuration {
				pl.Duration += pendingDuration
			}
			if pendingRange != nil {
				seg.RangeStart, seg.RangeEnd = pendingRange[0], pendingRange[1]
			}
			if currentKey != nil {
				k := *currentKey
				seg.Key = &k
			}
			if pendingMap != nil {
				m := *pendingMap
				seg.Map = &m
			}
			pl.Segments = append(pl.Segments, seg)
			pendingDuration = 0
			haveDuration = false
			pendingRange = nil
		}
	}
	pl.Master = len(pl.Variants) > 0
	if !pl.Master && len(pl.Segments) == 0 {
		return nil, errors.New("пустой HLS-плейлист")
	}
	return pl, nil
}

func (pl *hlsPlaylist) renditionURLs(group string) (audio, subs string) {
	for _, r := range pl.Renditions {
		if r.GroupID != group {
			continue
		}
		switch strings.ToUpper(r.Type) {
		case "AUDIO":
			if audio == "" || r.Default {
				audio = r.URI
			}
		case "SUBTITLES":
			if subs == "" || r.Default {
				subs = r.URI
			}
		}
	}
	return audio, subs
}

func hlsVariants(pl *hlsPlaylist) []models.Variant {
	out := make([]models.Variant, 0, len(pl.Variants))
	for i, v := range pl.Variants {
		audio, _ := pl.renditionURLs(v.AudioGroup)
		subs := firstSubtitle(pl, v.SubGroup)
		label := "Видео"
		if v.Height > 0 {
			label = fmt.Sprintf("%dp", v.Height)
		}
		if v.Bandwidth > 0 {
			label = fmt.Sprintf("%s · %s", label, bitrateLabel(v.Bandwidth))
		}
		out = append(out, models.Variant{
			ID:          "hls-" + strconv.Itoa(i),
			Kind:        "hls",
			URL:         v.URL,
			Label:       label,
			Codecs:      v.Codecs,
			AudioURL:    audio,
			SubtitleURL: subs,
			Height:      v.Height,
			Width:       v.Width,
			Bandwidth:   v.Bandwidth,
		})
	}
	return out
}

func bitrateLabel(bps int) string {
	if bps >= 1_000_000 {
		return fmt.Sprintf("%.1f Мбит/с", float64(bps)/1_000_000)
	}
	return fmt.Sprintf("%d кбит/с", bps/1000)
}

func chooseHLSVariant(pl *hlsPlaylist, chosen models.Variant, maxHeight int) (hlsVariant, error) {
	if chosen.ID != "" {
		suffix := strings.TrimPrefix(chosen.ID, "hls-")
		if n, err := strconv.Atoi(suffix); err == nil && n >= 0 && n < len(pl.Variants) {
			return pl.Variants[n], nil
		}
	}
	if len(pl.Variants) == 0 {
		return hlsVariant{}, errors.New("в плейлисте нет вариантов")
	}
	best := hlsVariant{}
	found := false
	for _, v := range pl.Variants {
		if maxHeight > 0 && v.Height > maxHeight {
			continue
		}
		if !found || v.Bandwidth > best.Bandwidth {
			best = v
			found = true
		}
	}
	if found {
		return best, nil
	}
	// All variants exceed the limit: keep the smallest one.
	for _, v := range pl.Variants {
		if best.Height == 0 || (v.Height > 0 && v.Height < best.Height) {
			best = v
		}
	}
	return best, nil
}

func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	var cur strings.Builder
	inQuotes := false
	flush := func() {
		part := strings.TrimSpace(cur.String())
		cur.Reset()
		if part == "" {
			return
		}
		if i := strings.IndexByte(part, '='); i > 0 {
			key := strings.ToUpper(strings.TrimSpace(part[:i]))
			val := strings.Trim(strings.TrimSpace(part[i+1:]), `"`)
			out[key] = val
		}
	}
	for _, r := range s {
		switch r {
		case '"':
			inQuotes = !inQuotes
			cur.WriteRune(r)
		case ',':
			if inQuotes {
				cur.WriteRune(r)
			} else {
				flush()
			}
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func parseByteRange(s string, defaultStart int64) (int64, int64) {
	s = strings.TrimSpace(s)
	start := defaultStart
	if i := strings.IndexByte(s, '@'); i >= 0 {
		start, _ = strconv.ParseInt(strings.TrimSpace(s[i+1:]), 10, 64)
		s = strings.TrimSpace(s[:i])
	}
	length, _ := strconv.ParseInt(s, 10, 64)
	if length <= 0 {
		return -1, -1
	}
	return start, start + length - 1
}

func resolveRef(base *url.URL, ref string) string {
	if ref == "" {
		return ""
	}
	ref = strings.ReplaceAll(ref, "\\", "/")
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return base.ResolveReference(r).String()
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// fetchHLSBody читает плейлист с повторами: CDN иногда отвечает 504/5xx,
// а без повтора вся серия падает с «Gateway Timeout».
func fetchHLSBody(ctx context.Context, doer *httpDoer, rawURL string) (string, error) {
	var body string
	err := withRetry(ctx, 4, func() error {
		var e error
		body, e = doer.fetchString(ctx, rawURL, nil, 16<<20)
		return e
	})
	return body, err
}

// runHLS downloads an HLS VOD playlist into workDir.
func (m *Manager) runHLS(ctx context.Context, job *models.Job, c *counters, workDir string) (*produced, error) {
	settings := m.settings()
	doer := m.doerFor(job.RequestHeaders(), job.Proxy)
	playlistURL := job.Variant.URL
	if playlistURL == "" {
		playlistURL = job.URL
	}
	body, err := fetchHLSBody(ctx, doer, playlistURL)
	if err != nil {
		return nil, fmt.Errorf("плейлист: %w", err)
	}
	pl, err := parseHLS(body, playlistURL)
	if err != nil {
		return nil, err
	}
	audioURL := job.Variant.AudioURL
	subURL := job.Variant.SubtitleURL
	if pl.Master {
		pick, err := chooseHLSVariant(pl, job.Variant, settings.MaxHeight)
		if err != nil {
			return nil, err
		}
		if a, _ := pl.renditionURLs(pick.AudioGroup); a != "" {
			audioURL = a
		}
		if s := firstSubtitle(pl, pick.SubGroup); s != "" {
			subURL = s
		}
		body, err = fetchHLSBody(ctx, doer, pick.URL)
		if err != nil {
			return nil, fmt.Errorf("медиаплейлист: %w", err)
		}
		pl, err = parseHLS(body, pick.URL)
		if err != nil {
			return nil, err
		}
	}
	if pl.Master {
		return nil, errors.New("не удалось выбрать вариант потока")
	}
	if !pl.EndList {
		return nil, errors.New("live-потоки не поддерживаются")
	}
	if len(pl.Segments) == 0 {
		return nil, errors.New("в плейлисте нет сегментов")
	}

	videoSegs := pl.Segments
	var audioSegs []hlsSegment
	if audioURL != "" {
		abody, err := fetchHLSBody(ctx, doer, audioURL)
		if err != nil {
			return nil, fmt.Errorf("аудиоплейлист: %w", err)
		}
		apl, err := parseHLS(abody, audioURL)
		if err != nil {
			return nil, err
		}
		if apl.Master {
			return nil, errors.New("аудиоплейлист неожиданно оказался master")
		}
		audioSegs = apl.Segments
	}

	total := len(videoSegs) + len(audioSegs)
	c.segTotal.Store(int32(total))

	videoFiles, err := m.downloadHLSSegments(ctx, job, videoSegs, filepath.Join(workDir, "v"), c)
	if err != nil {
		return nil, err
	}
	videoPath := filepath.Join(workDir, "video.part")
	if err := concatFiles(videoPath, videoFiles); err != nil {
		return nil, err
	}
	res := &produced{VideoPath: videoPath, FMP4: hasMap(videoSegs), SubtitlePath: ""}

	if len(audioSegs) > 0 {
		audioFiles, err := m.downloadHLSSegments(ctx, job, audioSegs, filepath.Join(workDir, "a"), c)
		if err != nil {
			return nil, err
		}
		audioPath := filepath.Join(workDir, "audio.part")
		if err := concatFiles(audioPath, audioFiles); err != nil {
			return nil, err
		}
		res.AudioPath = audioPath
	}

	if subURL != "" {
		subPath, err := m.downloadSubtitles(ctx, job.RequestHeaders(), job.Proxy, subURL, filepath.Join(workDir, "subtitles.vtt"))
		if err == nil && subPath != "" {
			res.SubtitlePath = subPath
		}
	}
	return res, nil
}

func firstSubtitle(pl *hlsPlaylist, group string) string {
	for _, r := range pl.Renditions {
		if strings.EqualFold(r.Type, "SUBTITLES") && (group == "" || r.GroupID == group) && r.URI != "" {
			return r.URI
		}
	}
	return ""
}

func hasMap(segs []hlsSegment) bool {
	for _, s := range segs {
		if s.Map != nil && s.Map.URL != "" {
			return true
		}
	}
	return false
}

// downloadHLSSegments downloads segments into dir and returns ordered file paths.
func (m *Manager) downloadHLSSegments(ctx context.Context, job *models.Job, segs []hlsSegment, dir string, c *counters) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files := make([]string, 0, len(segs)+1)
	initialized := false
	if segs[0].Map != nil && segs[0].Map.URL != "" {
		initPath := filepath.Join(dir, "000000-init")
		if err := withRetry(ctx, 3, func() error {
			_, err := m.fetchSegment(ctx, job.RequestHeaders(), job.Proxy, segs[0].Map.URL, segs[0].Map.RangeStart, segs[0].Map.RangeEnd, nil, initPath)
			return err
		}); err != nil {
			return nil, fmt.Errorf("init-сегмент: %w", err)
		}
		files = append(files, initPath)
		initialized = true
	}
	for i := range segs {
		files = append(files, filepath.Join(dir, fmt.Sprintf("%06d", i)))
	}
	offset := 0
	if initialized {
		offset = 1
	}

	// Resume: reuse already completed segments when the playlist is unchanged.
	// Для источников со сменой сессии сравниваем только число сегментов:
	// ссылки в каждой сессии свои, содержимое по индексу совпадает.
	dbSegs, _ := m.store.Segments(job.ID)
	reuse := len(dbSegs) == len(segs)
	if reuse && job.SegmentRefresh == nil {
		for i := range dbSegs {
			if dbSegs[i].URL != segs[i].URL {
				reuse = false
				break
			}
		}
	}
	if !reuse {
		rows := make([]store.Segment, len(segs))
		for i, s := range segs {
			rows[i] = store.Segment{Index: i, URL: s.URL, RangeStart: s.RangeStart, RangeEnd: s.RangeEnd}
		}
		_ = m.store.ReplaceSegments(job.ID, rows)
		dbSegs, _ = m.store.Segments(job.ID)
	}
	done := make([]bool, len(segs))
	for i := range segs {
		if reuse && i < len(dbSegs) && dbSegs[i].Status == "done" {
			if info, err := os.Stat(files[i+offset]); err == nil && info.Size() > 0 {
				done[i] = true
				c.segDone.Add(1)
				c.bytesDone.Add(info.Size())
			}
		}
	}

	workers := m.settings().SegmentsPerJob
	if workers < 1 {
		workers = 4
	}
	if workers > 16 {
		workers = 16
	}
	workCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Квота: Alloha отдаёт примерно 20% плейлиста на клиента, поэтому качаем
	// порциями, а между ними открываем новую сессию источника.
	quota := len(segs)
	if job.SegmentRefresh != nil {
		quota = len(segs)/5 - 2
		if quota < 8 {
			quota = len(segs)
		}
	}

	for start := 0; start < len(segs); start += quota {
		end := start + quota
		if end > len(segs) {
			end = len(segs)
		}

		if start > 0 && job.SegmentRefresh != nil {
			masterURL, headers, err := job.SegmentRefresh(workCtx)
			if err != nil {
				return nil, fmt.Errorf("новая сессия источника: %w", err)
			}
			refreshDoer := m.doerFor(headers, job.Proxy)
			body, err := fetchHLSBody(workCtx, refreshDoer, masterURL)
			if err != nil {
				return nil, fmt.Errorf("манифест новой сессии: %w", err)
			}
			pl, err := parseHLS(body, masterURL)
			if err != nil {
				return nil, err
			}
			playlistURL := masterURL
			if pl.Master {
				variant, err := chooseHLSVariant(pl, job.Variant, m.settings().MaxHeight)
				if err != nil {
					return nil, err
				}
				playlistURL = variant.URL
				body, err = fetchHLSBody(workCtx, refreshDoer, playlistURL)
				if err != nil {
					return nil, err
				}
				pl, err = parseHLS(body, playlistURL)
				if err != nil {
					return nil, err
				}
			}
			if len(pl.Segments) != len(segs) {
				return nil, fmt.Errorf("плейлист изменился: %d сегментов вместо %d", len(pl.Segments), len(segs))
			}
			for i := range segs {
				segs[i].URL = pl.Segments[i].URL
				segs[i].Key = pl.Segments[i].Key
			}
			job.Headers = headers
			job.HeadersFn = nil
		}

		doer := m.doerFor(job.RequestHeaders(), job.Proxy)
		var wg sync.WaitGroup
		var mu sync.Mutex
		var firstErr error
		jobsCh := make(chan int)
		worker := func() {
			defer wg.Done()
			for i := range jobsCh {
				if done[i] {
					continue
				}
				seg := segs[i]
				var keyData []byte
				if seg.Key != nil && strings.EqualFold(seg.Key.Method, "AES-128") {
					var err error
					keyData, err = m.fetchKey(workCtx, doer, seg.Key)
					if err != nil {
						mu.Lock()
						if firstErr == nil {
							firstErr = fmt.Errorf("ключ сегмента %d: %w", i, err)
						}
						mu.Unlock()
						cancel()
						return
					}
				}
				n, err := m.fetchSegment(workCtx, job.RequestHeaders(), job.Proxy, seg.URL, seg.RangeStart, seg.RangeEnd, func(data []byte) ([]byte, error) {
					if keyData == nil {
						return data, nil
					}
					return decryptAES128(data, keyData, segmentIV(seg))
				}, files[i+offset])
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("сегмент %d: %w", i, err)
					}
					mu.Unlock()
					cancel()
					return
				}
				c.bytesDone.Add(n)
				c.segDone.Add(1)
				_ = m.store.MarkSegment(job.ID, i, "done", n)
			}
		}
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go worker()
		}
		for i := start; i < end; i++ {
			select {
			case <-workCtx.Done():
			case jobsCh <- i:
				continue
			}
			break
		}
		close(jobsCh)
		wg.Wait()
		if firstErr != nil {
			return nil, firstErr
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func segmentIV(seg hlsSegment) []byte {
	if seg.Key != nil && len(seg.Key.IV) == 16 {
		return seg.Key.IV
	}
	iv := make([]byte, 16)
	binary.BigEndian.PutUint64(iv[8:], uint64(seg.Seq))
	return iv
}

func (m *Manager) fetchKey(ctx context.Context, doer *httpDoer, key *hlsKey) ([]byte, error) {
	if key.URI == "" {
		return nil, errors.New("нет URI ключа")
	}
	return m.keyCache.get(key.URI, func() ([]byte, error) {
		var data []byte
		err := withRetry(ctx, 3, func() error {
			body, err := doer.fetchBytes(ctx, key.URI, nil, 1024)
			if err != nil {
				return err
			}
			data = body
			return nil
		})
		if err != nil {
			return nil, err
		}
		if len(data) != 16 {
			return nil, fmt.Errorf("неверная длина ключа AES: %d", len(data))
		}
		return data, nil
	})
}

func decryptAES128(data, key, iv []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 {
		return nil, fmt.Errorf("AES: размер %d не кратен 16", len(data))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	out := make([]byte, len(data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, data)
	if n := int(out[len(out)-1]); n > 0 && n <= aes.BlockSize && n <= len(out) {
		valid := true
		for _, b := range out[len(out)-n:] {
			if int(b) != n {
				valid = false
				break
			}
		}
		if valid {
			out = out[:len(out)-n]
		}
	}
	return out, nil
}

// fetchSegment downloads one segment (optionally a byte range), applies transform
// and writes the result atomically to dst.
func (m *Manager) fetchSegment(ctx context.Context, headers map[string]string, proxy string, segURL string, rangeStart, rangeEnd int64, transform func([]byte) ([]byte, error), dst string) (int64, error) {
	doer := m.doerFor(headers, proxy)
	var size int64
	err := withRetry(ctx, 3, func() error {
		resp, err := doer.getRange(ctx, segURL, rangeStart, rangeEnd)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		data, err := readAllLimited(doer.throttled(resp.Body, ctx), 128<<20)
		if err != nil {
			return err
		}
		if transform != nil {
			data, err = transform(data)
			if err != nil {
				return err
			}
		}
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			return err
		}
		size = int64(len(data))
		return nil
	})
	return size, err
}

// downloadSubtitles saves a WebVTT subtitle track (plain file or HLS playlist).
func (m *Manager) downloadSubtitles(ctx context.Context, headers map[string]string, proxy string, subURL, dst string) (string, error) {
	doer := m.doerFor(headers, proxy)
	body, err := fetchHLSBody(ctx, doer, subURL)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(strings.TrimSpace(body), "#EXTM3U") {
		pl, err := parseHLS(body, subURL)
		if err != nil {
			return "", err
		}
		if pl.Master {
			if len(pl.Variants) == 0 {
				return "", errors.New("нет субтитров")
			}
			body, err = fetchHLSBody(ctx, doer, pl.Variants[0].URL)
			if err != nil {
				return "", err
			}
			pl, err = parseHLS(body, pl.Variants[0].URL)
			if err != nil {
				return "", err
			}
		}
		var parts []string
		for i, seg := range pl.Segments {
			p := filepath.Join(filepath.Dir(dst), fmt.Sprintf("sub-%06d", i))
			if _, err := m.fetchSegment(ctx, headers, proxy, seg.URL, seg.RangeStart, seg.RangeEnd, nil, p); err != nil {
				return "", err
			}
			parts = append(parts, p)
		}
		if err := concatFiles(dst, parts); err != nil {
			return "", err
		}
		return dst, nil
	}
	if err := os.WriteFile(dst, []byte(body), 0o644); err != nil {
		return "", err
	}
	return dst, nil
}

type keyCache struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (k *keyCache) get(uri string, load func() ([]byte, error)) ([]byte, error) {
	k.mu.Lock()
	if k.data == nil {
		k.data = map[string][]byte{}
	}
	if b, ok := k.data[uri]; ok {
		k.mu.Unlock()
		return b, nil
	}
	k.mu.Unlock()
	b, err := load()
	if err != nil {
		return nil, err
	}
	k.mu.Lock()
	k.data[uri] = b
	k.mu.Unlock()
	return b, nil
}
