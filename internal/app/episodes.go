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
	"doramaw/internal/models"
	"doramaw/internal/resolve"
	"doramaw/internal/store"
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

// Translations lists dubs and subtitle tracks that can be downloaded for one
// episode of a release.
func (e *EpisodeService) Translations(titleID string, season int) ([]models.Translation, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if e.isMovie(ctx, titleID) {
		return sortTranslations(e.releaseSources(ctx, titleID)), nil
	}
	eps, err := e.app.episodeRefs(ctx, titleID, season)
	if err != nil {
		return nil, err
	}
	out := make([]models.Translation, 0)
	seen := map[int]bool{}
	tries := 0
	for _, ep := range eps {
		if tries >= 3 || len(out) > 0 && tries >= 1 {
			break
		}
		tries++
		list, err := e.app.Catalog.EpisodeTranslations(ctx, atoiSafe(ep.ID))
		if err != nil {
			continue
		}
		for _, tr := range list {
			sources := usableSources(tr.Sources)
			if seen[tr.ID] || len(sources) == 0 {
				continue
			}
			seen[tr.ID] = true
			tr.Sources = sources
			out = append(out, tr)
		}
	}
	return out, nil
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
		list, err := e.app.Catalog.EpisodeTranslations(ctx, atoiSafe(ep.ID))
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
	if c, ok := e.ovCache[key]; ok && time.Since(c.at) < time.Minute {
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
		return overview, nil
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
			list, err := e.app.Catalog.EpisodeTranslations(ctx, atoiSafe(ep.ID))
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(500 * time.Millisecond):
				}
				list, err = e.app.Catalog.EpisodeTranslations(ctx, atoiSafe(ep.ID))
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

	e.ovMu.Lock()
	e.ovCache[key] = overviewEntry{at: time.Now(), data: overview}
	e.ovMu.Unlock()
	return overview, nil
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

// DownloadEpisodes resolves the chosen episodes and queues them.
func (e *EpisodeService) DownloadEpisodes(req models.BatchDownload) (*models.BatchResult, error) {
	if req.TitleID == "" {
		return nil, errors.New("не указан тайтл")
	}
	if len(req.Episodes) == 0 {
		return nil, errors.New("не выбраны серии")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	eps, err := e.app.episodeRefs(ctx, req.TitleID, req.Season)
	if err != nil {
		return nil, err
	}
	byNumber := map[int]int{}
	seasonOf := map[int]int{}
	for _, ep := range eps {
		byNumber[ep.Number] = atoiSafe(ep.ID)
		seasonOf[ep.Number] = ep.Season
	}
	result := &models.BatchResult{Queued: []string{}, Failed: []struct {
		Episode int    `json:"episode"`
		Error   string `json:"error"`
	}{}}

	for _, number := range req.Episodes {
		episodeID, ok := byNumber[number]
		if !ok {
			result.Failed = append(result.Failed, struct {
				Episode int    `json:"episode"`
				Error   string `json:"error"`
			}{number, "серия не найдена"})
			continue
		}
		job, err := e.app.queueEpisode(ctx, queueRequest{
			TitleID: req.TitleID, EpisodeID: episodeID, Season: req.Season,
			Episode: number, TranslationID: req.TranslationID, SourceID: req.SourceID,
			MaxQuality: req.MaxQuality, Label: req.Label, Conflict: req.Conflict,
		})
		if err != nil {
			result.Failed = append(result.Failed, struct {
				Episode int    `json:"episode"`
				Error   string `json:"error"`
			}{number, err.Error()})
			continue
		}
		result.Queued = append(result.Queued, job.ID)
	}
	return result, nil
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
	if already, err := a.Store.JobForEpisode(req.TitleID, req.EpisodeID); err == nil && already {
		return nil, errors.New("уже в очереди")
	}
	var translations []models.Translation
	if req.EpisodeID == 0 {
		list, err := a.Catalog.ReleaseSources(ctx, req.TitleID)
		if err != nil {
			return nil, err
		}
		translations = list
	} else {
		list, err := a.Catalog.EpisodeTranslations(ctx, req.EpisodeID)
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
	var attempts []string
	for _, tr := range translations {
		if req.TranslationID != 0 && tr.ID != req.TranslationID {
			continue
		}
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
			if req.SourceID != 0 && src.SourceID != req.SourceID {
				continue
			}
			media, proxy, err := a.resolveSource(ctx, resolve.Request{
				SourceID: src.SourceID, URL: src.URL, LinkID: src.LinkID,
				EpisodeID: src.EpisodeID, ReleaseID: releaseID(req.TitleID),
				TranslationID: tr.ID, Action: "download",
				MaxQuality: req.MaxQuality, MaxQualitySet: true,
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
			if err := a.verifyLink(ctx, best); err != nil {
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

// verifyLink checks the resolved manifest/file actually responds (200 or a
// byte-range 206) before the job is queued.
func (a *App) verifyMedia(ctx context.Context, m resolve.Media) error {
	vctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(vctx, http.MethodGet, m.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", resolve.DefaultUA)
	req.Header.Set("Range", "bytes=0-0")
	for k, v := range m.Headers {
		req.Header.Set(k, v)
	}
	resp, err := a.httpWithProxy(m.Proxy).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
		return nil
	}
	return fmt.Errorf("ссылка недоступна (HTTP %d)", resp.StatusCode)
}

// verifyLink is verifyMedia for the chosen best variant.
func (a *App) verifyLink(ctx context.Context, m resolve.Media) error {
	return a.verifyMedia(ctx, m)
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

func storeStamp() string { return store.NowStamp() }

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

// CheckNow runs one subscription poll immediately.
func (e *EpisodeService) CheckNow() error {
	return e.app.checkSubscriptions(true)
}
