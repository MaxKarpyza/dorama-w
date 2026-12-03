package catalog

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"doramaw/internal/adrama"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// CacheSchema marks the format of the cached metadata. It changes whenever
// the parsing of server responses changes: the cached payloads of the old
// schema are dropped instead of being served until they expire.
const CacheSchema = "5"

// Provider is the metadata source. Providers return raw provider ids in Title.ID;
// the service normalises them to "<provider>:<id>".
type Provider interface {
	ID() string
	Name() string
	Home(ctx context.Context) ([]models.HomeSection, error)
	Search(ctx context.Context, query string, page int) (models.Page, error)
	Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error)
	Title(ctx context.Context, providerID string) (*models.TitleDetails, error)
	Tracks(ctx context.Context, providerID string) ([]models.Translation, error)
	Seasons(ctx context.Context, providerID string) ([]models.SeasonSummary, error)
	Season(ctx context.Context, providerID string, season int) (*models.Season, error)
	Person(ctx context.Context, providerID string) (*models.Person, error)
	Genres(ctx context.Context) ([]models.Genre, error)
}

type Service struct {
	store       *store.Store
	getSettings func() models.Settings
	httpClient  *http.Client
	images      *Images
	client      *adrama.Client

	mu       sync.RWMutex
	provider Provider

	// memo keeps volatile answers (episodes, tracks) in memory for a short
	// while: they must be polled to see new episodes and new dubs, but bursts
	// of identical requests should not hammer the API.
	memoMu sync.Mutex
	memo   map[string]memoEntry
}

type memoEntry struct {
	at   time.Time
	body json.RawMessage
}

func NewService(st *store.Store, getSettings func() models.Settings, hc *http.Client, dataDir, imagesDir string) *Service {
	s := &Service{
		store:       st,
		getSettings: getSettings,
		httpClient:  hc,
		client:      adrama.NewClient(hc, dataDir),
		memo:        map[string]memoEntry{},
	}
	s.images = NewImages(imagesDir, func() int { return getSettings().ImageCacheMB }, hc)
	_ = s.Reload()
	return s
}

func (s *Service) Images() *Images { return s.images }

// Client exposes the underlying ADrama API client.
func (s *Service) Client() *adrama.Client { return s.client }

// ClearCache drops cached API responses (not artwork).
func (s *Service) ClearCache() {
	s.store.CachePurge("")
	s.memoMu.Lock()
	s.memo = map[string]memoEntry{}
	s.memoMu.Unlock()
}

// Reload rebuilds the active provider.
func (s *Service) Reload() error {
	p := adrama.NewProvider(s.client)
	s.mu.Lock()
	s.provider = p
	s.mu.Unlock()
	return nil
}

func (s *Service) active() Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.provider
}

func (s *Service) Info() models.ProviderInfo {
	p := s.active()
	info := models.ProviderInfo{ID: p.ID(), Name: p.Name()}
	info.Notice = "Каталог ADrama: метаданные, серии и источники видео приходят с сервера приложения."
	return info
}

func cacheKey(provider, kind string, args ...any) string {
	h := sha1.New()
	for _, a := range args {
		fmt.Fprintf(h, "%v\x1f", a)
	}
	return provider + ":" + kind + ":" + hex.EncodeToString(h.Sum(nil))
}

func cached[T any](st *store.Store, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	if body, ok := st.CacheGet(key); ok {
		var v T
		if err := json.Unmarshal(body, &v); err == nil {
			return v, nil
		}
	}
	v, err := fn()
	if err != nil {
		var zero T
		return zero, err
	}
	if body, err := json.Marshal(v); err == nil {
		_ = st.CachePut(key, body, ttl)
	}
	return v, nil
}

// memoCached is cached() for the volatile parts of a title. The answer stays
// in memory for ttl only, so the next call goes to the API and picks up new
// episodes, dubs and subtitles.
func memoCached[T any](s *Service, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	s.memoMu.Lock()
	e, ok := s.memo[key]
	s.memoMu.Unlock()
	if ok && time.Since(e.at) < ttl {
		var v T
		if err := json.Unmarshal(e.body, &v); err == nil {
			return v, nil
		}
	}
	v, err := fn()
	if err != nil {
		var zero T
		return zero, err
	}
	if body, err := json.Marshal(v); err == nil {
		s.memoMu.Lock()
		s.memo[key] = memoEntry{at: time.Now(), body: body}
		s.memoMu.Unlock()
	}
	return v, nil
}

func splitID(id string) (provider, raw string) {
	if i := strings.IndexByte(id, ':'); i > 0 {
		return id[:i], id[i+1:]
	}
	return "", id
}

func (s *Service) normalizeTitle(t *models.Title, provider string) {
	if t == nil {
		return
	}
	if p, raw := splitID(t.ID); p == "" {
		t.ID = provider + ":" + raw
	}
	t.Provider = provider
}

func (s *Service) normalizePage(p *models.Page, provider string) {
	for i := range p.Items {
		s.normalizeTitle(&p.Items[i], provider)
	}
	if p.Items == nil {
		p.Items = []models.Title{}
	}
}

func (s *Service) upsertTitles(titles ...models.Title) {
	for _, t := range titles {
		if t.ID == "" || t.Name == "" {
			continue
		}
		_ = s.store.UpsertTitle(t)
	}
}

func (s *Service) Home(ctx context.Context) (*models.Home, error) {
	p := s.active()
	sections, err := cached(s.store, cacheKey(p.ID(), "home"), 6*time.Hour, func() ([]models.HomeSection, error) {
		return p.Home(ctx)
	})
	if err != nil {
		return nil, err
	}
	for i := range sections {
		for j := range sections[i].Items {
			s.normalizeTitle(&sections[i].Items[j], p.ID())
		}
		s.upsertTitles(sections[i].Items...)
		if sections[i].Items == nil {
			sections[i].Items = []models.Title{}
		}
	}
	return &models.Home{Provider: s.Info(), Sections: sections}, nil
}

func (s *Service) Search(ctx context.Context, query string, page int) (models.Page, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return models.Page{Page: 1, Items: []models.Title{}}, nil
	}
	if page <= 0 {
		page = 1
	}
	p := s.active()
	settings := s.getSettings()
	result, err := cached(s.store, cacheKey(p.ID(), "search", query, page, settings.Language, settings.IncludeAdult), 6*time.Hour,
		func() (models.Page, error) { return p.Search(ctx, query, page) })
	if err != nil {
		return models.Page{}, err
	}
	s.normalizePage(&result, p.ID())
	s.upsertTitles(result.Items...)
	return result, nil
}

func (s *Service) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	p := s.active()
	settings := s.getSettings()
	if q.Page <= 0 {
		q.Page = 1
	}
	q.IncludeAdult = q.IncludeAdult || settings.IncludeAdult
	key := cacheKey(p.ID(), "discover", q, settings.Language)
	result, err := cached(s.store, key, 6*time.Hour, func() (models.Page, error) { return p.Discover(ctx, q) })
	if err != nil {
		return models.Page{}, err
	}
	s.normalizePage(&result, p.ID())
	s.upsertTitles(result.Items...)
	return result, nil
}

// Title returns the data of the title page. The stable part (description,
// cast, images, ratings) comes from the long-lived cache, while the volatile
// part — dubs, subtitles and the season list — is refreshed from the API on
// every call, so new tracks and new episodes show up right away.
func (s *Service) Title(ctx context.Context, id string) (*models.TitleDetails, error) {
	return s.title(ctx, id, true)
}

// TitleCached returns the cached snapshot of a title without refreshing the
// volatile parts. It is used where only the kind or the name is needed.
func (s *Service) TitleCached(ctx context.Context, id string) (*models.TitleDetails, error) {
	return s.title(ctx, id, false)
}

func (s *Service) title(ctx context.Context, id string, fresh bool) (*models.TitleDetails, error) {
	provider, raw := splitID(id)
	p := s.active()
	if provider == "" {
		provider = p.ID()
	}
	if provider != p.ID() {
		// A title from a previously active provider can still be
		// shown from the local snapshot, but no live refresh is possible.
		t, err := s.store.GetTitle(id)
		if err != nil {
			return nil, err
		}
		if t == nil {
			return nil, fmt.Errorf("тайтл %s недоступен: активен каталог %s", id, p.ID())
		}
		return &models.TitleDetails{Title: *t, SeasonList: []models.SeasonSummary{}, Cast: []models.CastMember{},
			Similar: []models.Title{}, Recommendations: []models.Title{}, WatchProviders: []models.WatchProvider{},
			ExternalIDs: map[string]string{}}, nil
	}
	details, err := cached(s.store, cacheKey(p.ID(), "title", raw, s.getSettings().Language), 24*time.Hour,
		func() (*models.TitleDetails, error) { return p.Title(ctx, raw) })
	if err != nil {
		return nil, err
	}
	s.normalizeTitle(&details.Title, p.ID())
	details.ID = p.ID() + ":" + raw
	for i := range details.Similar {
		s.normalizeTitle(&details.Similar[i], p.ID())
	}
	for i := range details.Recommendations {
		s.normalizeTitle(&details.Recommendations[i], p.ID())
	}
	if details.ExternalIDs == nil {
		details.ExternalIDs = map[string]string{}
	}
	if details.SeasonList == nil {
		details.SeasonList = []models.SeasonSummary{}
	}
	if details.Cast == nil {
		details.Cast = []models.CastMember{}
	}
	if details.WatchProviders == nil {
		details.WatchProviders = []models.WatchProvider{}
	}
	if fresh {
		// Озвучки и субтитры: список пополняется на стороне сайта.
		if tr, err := memoCached(s, cacheKey(p.ID(), "tracks", raw), 30*time.Second,
			func() ([]models.Translation, error) { return p.Tracks(ctx, raw) }); err == nil {
			details.Translations = tr
		}
		// Список сезонов с числом серий: меняется с выходом новых серий.
		if sl, err := memoCached(s, cacheKey(p.ID(), "seasons", raw), 30*time.Second,
			func() ([]models.SeasonSummary, error) { return p.Seasons(ctx, raw) }); err == nil && len(sl) > 0 {
			details.SeasonList = sl
		}
	}
	s.upsertTitles(details.Title)
	s.upsertTitles(details.Similar...)
	s.upsertTitles(details.Recommendations...)
	return details, nil
}

// Season returns the episodes of a season. The list grows with every new
// episode, so it is fetched live instead of the long-lived cache.
func (s *Service) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	provider, raw := splitID(id)
	p := s.active()
	if provider != "" && provider != p.ID() {
		return nil, errors.New("сезон недоступен для неактивного каталога")
	}
	result, err := memoCached(s, cacheKey(p.ID(), "season", raw, season), 30*time.Second,
		func() (*models.Season, error) { return p.Season(ctx, raw, season) })
	if err != nil {
		return nil, err
	}
	if result.Episodes == nil {
		result.Episodes = []models.Episode{}
	}
	return result, nil
}

func (s *Service) Person(ctx context.Context, id string) (*models.Person, error) {
	provider, raw := splitID(id)
	p := s.active()
	if provider != "" && provider != p.ID() {
		return nil, errors.New("персона недоступна для неактивного каталога")
	}
	result, err := cached(s.store, cacheKey(p.ID(), "person", raw, s.getSettings().Language), 7*24*time.Hour,
		func() (*models.Person, error) { return p.Person(ctx, raw) })
	if err != nil {
		return nil, err
	}
	for i := range result.KnownFor {
		s.normalizeTitle(&result.KnownFor[i], p.ID())
	}
	if result.KnownFor == nil {
		result.KnownFor = []models.Title{}
	}
	return result, nil
}

func (s *Service) Genres(ctx context.Context) ([]models.Genre, error) {
	p := s.active()
	return cached(s.store, cacheKey(p.ID(), "genres", s.getSettings().Language), 30*24*time.Hour,
		func() ([]models.Genre, error) { return p.Genres(ctx) })
}

// Countries returns the country filter list of the active catalog.
func (s *Service) Countries(ctx context.Context) ([]models.Genre, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []models.Genre{}, nil
	}
	return cached(s.store, cacheKey("adrama", "countries"), 30*24*time.Hour,
		func() ([]models.Genre, error) { return lp.Countries(ctx) })
}

// Tags returns tags of one group.
func (s *Service) Tags(ctx context.Context, group string) ([]models.Tag, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []models.Tag{}, nil
	}
	return cached(s.store, cacheKey("adrama", "tags", group), 30*24*time.Hour,
		func() ([]models.Tag, error) { return lp.Tags(ctx, group) })
}

// Sorts returns the sort options the active catalog accepts.
func (s *Service) Sorts(ctx context.Context) ([]models.SortOption, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []models.SortOption{}, nil
	}
	return cached(s.store, cacheKey("adrama", "sorts"), 30*24*time.Hour,
		func() ([]models.SortOption, error) { return lp.Sorts(ctx) })
}

// Years returns available release years of the active catalog.
func (s *Service) Years(ctx context.Context) ([]int, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []int{}, nil
	}
	return cached(s.store, cacheKey("adrama", "years"), 30*24*time.Hour,
		func() ([]int, error) { return lp.YearRange(ctx) })
}

// EpisodeTranslations returns dub/subtitles with downloadable sources for an
// episode provider id. The list of tracks changes when a new dub is added, so
// it is fetched live and only kept in memory for a minute.
func (s *Service) EpisodeTranslations(ctx context.Context, episodeID int) ([]models.Translation, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []models.Translation{}, nil
	}
	return memoCached(s, cacheKey("adrama", "eptrans", episodeID), time.Minute,
		func() ([]models.Translation, error) { return lp.EpisodeTranslations(ctx, episodeID) })
}

// ReleaseSources returns release-level translations with usable sources —
// movies keep their video links in release translations instead of episodes.
func (s *Service) ReleaseSources(ctx context.Context, providerID string) ([]models.Translation, error) {
	lp, ok := s.active().(*adrama.Provider)
	if !ok {
		return []models.Translation{}, nil
	}
	_, raw := splitID(providerID)
	return memoCached(s, cacheKey("adrama", "relsrc", providerID), time.Minute,
		func() ([]models.Translation, error) { return lp.ReleaseSources(ctx, raw) })
}
