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
	"doramaw/internal/logfile"
	"doramaw/internal/models"
	"doramaw/internal/serialy"
	"doramaw/internal/store"
)

// CacheSchema marks the format of the cached metadata. It changes whenever
// the parsing of server responses changes: the cached payloads of the old
// schema are dropped instead of being served until they expire.
const CacheSchema = "5"

// CachePrefix is the key prefix of one cache generation. The app version and
// the payload schema are part of it, so after an update the previous cache is
// simply never found instead of being invalidated by a separate marker.
func CachePrefix(version string) string { return version + "/" + CacheSchema + ":" }

// purgeLogLimit caps how many deleted keys are written to the log.
const purgeLogLimit = 10

// Provider is the metadata source. Providers return raw provider ids in Title.ID;
// the service normalises them to "<provider>:<id>".
type Provider interface {
	ID() string
	Name() string
	Home(ctx context.Context) ([]models.HomeSection, error)
	Search(ctx context.Context, query string, page int, includeAdult bool) (models.Page, error)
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
	prefix      string

	mu        sync.RWMutex
	providers map[string]Provider
	defaultID string

	// memo keeps volatile answers (episodes, tracks) in memory for a short
	// while: they must be polled to see new episodes and new dubs, but bursts
	// of identical requests should not hammer the API. Expired entries are
	// dropped on every insert and the size is capped, so browsing a large
	// catalog does not grow it without bound.
	memoMu sync.Mutex
	memo   map[string]memoEntry
}

type memoEntry struct {
	expires time.Time
	body    json.RawMessage
}

// memoLimit caps how many answers the in-memory memo holds.
const memoLimit = 512

func NewService(st *store.Store, getSettings func() models.Settings, hc *http.Client, dataDir, imagesDir, version string) *Service {
	s := &Service{
		store:       st,
		getSettings: getSettings,
		httpClient:  hc,
		client:      adrama.NewClient(hc, dataDir),
		prefix:      CachePrefix(version),
		memo:        map[string]memoEntry{},
	}
	s.images = NewImages(imagesDir, func() int { return getSettings().ImageCacheMB }, hc)
	_ = s.Reload()
	s.dropStaleGenerations()
	return s
}

func (s *Service) Images() *Images { return s.images }

// Client exposes the underlying ADrama API client.
func (s *Service) Client() *adrama.Client { return s.client }

// ClearCache drops cached API responses (not artwork).
func (s *Service) ClearCache() {
	s.purge("")
	s.memoMu.Lock()
	s.memo = map[string]memoEntry{}
	s.memoMu.Unlock()
}

// RefreshListings drops the cached catalog listings (home, search, discover)
// and the dubbed-episode counters, and the volatile in-memory memo, so the
// next request goes to the server and picks up titles added there since the
// cache was filled. Title pages and the filter lists stay cached.
func (s *Service) RefreshListings() {
	s.mu.RLock()
	providers := make([]Provider, 0, len(s.providers))
	for _, p := range s.providers {
		providers = append(providers, p)
	}
	s.mu.RUnlock()
	for _, p := range providers {
		for _, kind := range []string{"discover", "search", "home", "dub"} {
			s.purge(s.prefix + p.ID() + ":" + kind + ":")
		}
	}
	s.memoMu.Lock()
	s.memo = map[string]memoEntry{}
	s.memoMu.Unlock()
}

// dropStaleGenerations removes responses cached by another app version or
// another payload schema. They are unreachable through the current prefix, so
// without this they would stay in the table forever.
func (s *Service) dropStaleGenerations() {
	keys, err := s.store.CachePurgeExcept(s.prefix)
	if err != nil {
		logfile.Warnf("cache: очистка прошлых версий: %v", err)
		return
	}
	if len(keys) > 0 {
		logfile.Infof("cache: удалены записи прошлых версий (%d): %s", len(keys), keySample(keys))
	}
}

// purge deletes everything under prefix and logs exactly what was removed, so
// a manual "clear cache" can be checked against the log instead of guessed.
func (s *Service) purge(prefix string) {
	keys, err := s.store.CachePurge(prefix)
	label := prefix
	if label == "" {
		label = "<весь кэш>"
	}
	if err != nil {
		logfile.Warnf("cache: purge %s: %v", label, err)
		return
	}
	logfile.Infof("cache: purge %s: удалено %d: %s", label, len(keys), keySample(keys))
}

// keySample returns a short, log-sized list of keys.
func keySample(keys []string) string {
	if len(keys) == 0 {
		return "—"
	}
	shown := keys
	if len(shown) > purgeLogLimit {
		shown = shown[:purgeLogLimit]
	}
	out := strings.Join(shown, ", ")
	if rest := len(keys) - len(shown); rest > 0 {
		out += fmt.Sprintf(" и ещё %d", rest)
	}
	return out
}

// Reload rebuilds the provider registry.
func (s *Service) Reload() error {
	adr := adrama.NewProvider(s.client)
	ser := serialy.NewProvider(serialy.New(s.httpClient))
	s.mu.Lock()
	s.providers = map[string]Provider{adr.ID(): adr, ser.ID(): ser}
	if s.defaultID == "" {
		s.defaultID = adr.ID()
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) active() Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if p := s.providers[s.defaultID]; p != nil {
		return p
	}
	for _, p := range s.providers {
		return p
	}
	return nil
}

// providerByID возвращает провайдера по id; пустой id — активный.
func (s *Service) providerByID(id string) Provider {
	if id == "" {
		return s.active()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.providers[id]
}

// InfoFor returns display info of one provider; пустой id — активный каталог.
func (s *Service) InfoFor(providerID string) models.ProviderInfo {
	p := s.providerByID(providerID)
	if p == nil {
		return models.ProviderInfo{}
	}
	info := models.ProviderInfo{ID: p.ID(), Name: p.Name()}
	switch p.ID() {
	case "serialy":
		info.Notice = "Каталог serialy-novinki.vip: сериалы, поиск, страны и жанры."
		info.APIHost = "serialy-novinki.vip"
	default:
		info.Notice = "Каталог ADrama: метаданные, серии и источники видео приходят с сервера приложения."
		// Хост победившего сервера для подписи в интерфейсе. Поиск сервера может
		// занять несколько секунд на холодном старте — не держим вызов дольше 5 с.
		if s.client != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if base, err := s.client.Base(ctx); err == nil {
				info.APIHost = strings.TrimPrefix(strings.TrimPrefix(base, "https://"), "http://")
			}
		}
	}
	return info
}

// Providers returns display info of every connected catalog, ADrama first.
func (s *Service) Providers() []models.ProviderInfo {
	out := make([]models.ProviderInfo, 0, 2)
	for _, id := range []string{"adrama", "serialy"} {
		if s.providerByID(id) == nil {
			continue
		}
		out = append(out, s.InfoFor(id))
	}
	return out
}

func (s *Service) Info() models.ProviderInfo { return s.InfoFor("") }

// cacheKey hashes the arguments as JSON: %v glued string slices together with
// spaces, so ["a","b"] and ["a b"] produced the same key.
func (s *Service) cacheKey(provider, kind string, args ...any) string {
	h := sha1.New()
	for _, a := range args {
		raw, err := json.Marshal(a)
		if err != nil {
			raw = []byte(fmt.Sprintf("%q", fmt.Sprint(a)))
		}
		h.Write(raw)
		h.Write([]byte("\x1f"))
	}
	return s.prefix + provider + ":" + kind + ":" + hex.EncodeToString(h.Sum(nil))
}

// cached returns the stored answer for key or loads it with fn; the second
// result tells whether the answer came from the cache.
func cached[T any](st *store.Store, key string, ttl time.Duration, fn func() (T, error)) (T, bool, error) {
	if body, ok := st.CacheGet(key); ok {
		var v T
		if err := json.Unmarshal(body, &v); err == nil {
			return v, true, nil
		}
	}
	v, err := fn()
	if err != nil {
		var zero T
		return zero, false, err
	}
	if body, err := json.Marshal(v); err == nil {
		_ = st.CachePut(key, body, ttl)
	}
	return v, false, nil
}

// memoCached is cached() for the volatile parts of a title. The answer stays
// in memory for ttl only, so the next call goes to the API and picks up new
// episodes, dubs and subtitles.
func memoCached[T any](s *Service, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	s.memoMu.Lock()
	e, ok := s.memo[key]
	s.memoMu.Unlock()
	if ok && time.Now().Before(e.expires) {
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
		s.memoPut(key, body, ttl)
		s.memoMu.Unlock()
	}
	return v, nil
}

// memoPut stores one answer, dropping what has expired on the way; when the
// memo is full the entry that expires first makes room.
func (s *Service) memoPut(key string, body []byte, ttl time.Duration) {
	now := time.Now()
	for k, e := range s.memo {
		if !now.Before(e.expires) {
			delete(s.memo, k)
		}
	}
	if len(s.memo) >= memoLimit {
		oldest, first := "", time.Time{}
		for k, e := range s.memo {
			if oldest == "" || e.expires.Before(first) {
				oldest, first = k, e.expires
			}
		}
		delete(s.memo, oldest)
	}
	s.memo[key] = memoEntry{expires: now.Add(ttl), body: body}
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

// upsertTitles saves the titles seen in a listing in one transaction, so the
// local snapshot can match library files against them.
func (s *Service) upsertTitles(titles ...models.Title) {
	_ = s.store.UpsertTitles(titles)
}

// hideAdult removes the 18+ titles from a listing when the user hides them.
func hideAdult(titles []models.Title) []models.Title {
	out := titles[:0]
	for _, t := range titles {
		if !t.Adult {
			out = append(out, t)
		}
	}
	return out
}

// Listings are written to the local titles table only when the answer was
// loaded from the provider: a cached answer has been saved when it arrived.
func (s *Service) Home(ctx context.Context) (*models.Home, error) {
	p := s.active()
	sections, hit, err := cached(s.store, s.cacheKey(p.ID(), "home"), 6*time.Hour, func() ([]models.HomeSection, error) {
		return p.Home(ctx)
	})
	if err != nil {
		return nil, err
	}
	// Главная кэшируется без учета фильтра, 18+ убираются из готового ответа.
	if !s.getSettings().IncludeAdult {
		kept := sections[:0]
		for _, sec := range sections {
			if sec.Items = hideAdult(sec.Items); len(sec.Items) > 0 {
				kept = append(kept, sec)
			}
		}
		sections = kept
	}
	var seen []models.Title
	for i := range sections {
		for j := range sections[i].Items {
			s.normalizeTitle(&sections[i].Items[j], p.ID())
			seen = append(seen, sections[i].Items[j])
		}
		if sections[i].Items == nil {
			sections[i].Items = []models.Title{}
		}
	}
	if !hit {
		s.upsertTitles(seen...)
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
	result, hit, err := cached(s.store, s.cacheKey(p.ID(), "search", query, page, settings.Language, settings.IncludeAdult), 6*time.Hour,
		func() (models.Page, error) { return p.Search(ctx, query, page, settings.IncludeAdult) })
	if err != nil {
		return models.Page{}, err
	}
	s.normalizePage(&result, p.ID())
	if !hit {
		s.upsertTitles(result.Items...)
	}
	return result, nil
}

func (s *Service) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	p := s.providerByID(q.Provider)
	if p == nil {
		p = s.active()
	}
	settings := s.getSettings()
	if q.Page <= 0 {
		q.Page = 1
	}
	q.IncludeAdult = q.IncludeAdult || settings.IncludeAdult
	key := s.cacheKey(p.ID(), "discover", q, settings.Language)
	result, hit, err := cached(s.store, key, 6*time.Hour, func() (models.Page, error) { return p.Discover(ctx, q) })
	if err != nil {
		return models.Page{}, err
	}
	s.normalizePage(&result, p.ID())
	if !hit {
		s.upsertTitles(result.Items...)
	}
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
	p := s.providerByID(provider)
	if p == nil {
		// неизвестный каталог: только локальный снапшот
		t, err := s.store.GetTitle(id)
		if err != nil {
			return nil, err
		}
		if t == nil {
			return nil, fmt.Errorf("тайтл %s недоступен: каталог %s не подключён", id, provider)
		}
		return &models.TitleDetails{Title: *t, SeasonList: []models.SeasonSummary{}, Cast: []models.CastMember{},
			Similar: []models.Title{}, Recommendations: []models.Title{}, WatchProviders: []models.WatchProvider{},
			ExternalIDs: map[string]string{}}, nil
	}
	details, hit, err := cached(s.store, s.cacheKey(p.ID(), "title", raw, s.getSettings().Language), 24*time.Hour,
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
	// Фильтр 18+ скрывает тайтлы и из списков карточки; сама карточка 18+
	// при выключенном фильтре не открывается.
	if !s.getSettings().IncludeAdult {
		if details.Title.Adult {
			return nil, errors.New("18+ тайтл скрыт настройкой «Показывать 18+»")
		}
		details.Similar = hideAdult(details.Similar)
		details.Recommendations = hideAdult(details.Recommendations)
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
		if tr, err := memoCached(s, s.cacheKey(p.ID(), "tracks", raw), 30*time.Second,
			func() ([]models.Translation, error) { return p.Tracks(ctx, raw) }); err == nil {
			details.Translations = tr
		}
		// Список сезонов с числом серий: меняется с выходом новых серий.
		if sl, err := memoCached(s, s.cacheKey(p.ID(), "seasons", raw), 30*time.Second,
			func() ([]models.SeasonSummary, error) { return p.Seasons(ctx, raw) }); err == nil && len(sl) > 0 {
			details.SeasonList = sl
		}
	}
	if !hit {
		s.upsertTitles(details.Title)
		s.upsertTitles(details.Similar...)
		s.upsertTitles(details.Recommendations...)
	}
	return details, nil
}

// Season returns the episodes of a season. The list grows with every new
// episode, so it is fetched live instead of the long-lived cache.
func (s *Service) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	provider, raw := splitID(id)
	p := s.providerByID(provider)
	if p == nil {
		return nil, errors.New("сезон недоступен: каталог не подключён")
	}
	result, err := memoCached(s, s.cacheKey(p.ID(), "season", raw, season), 30*time.Second,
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
	p := s.providerByID(provider)
	if p == nil {
		return nil, errors.New("персона недоступна: каталог не подключён")
	}
	result, _, err := cached(s.store, s.cacheKey(p.ID(), "person", raw, s.getSettings().Language), 7*24*time.Hour,
		func() (*models.Person, error) { return p.Person(ctx, raw) })
	if err != nil {
		return nil, err
	}
	for i := range result.KnownFor {
		s.normalizeTitle(&result.KnownFor[i], p.ID())
	}
	if !s.getSettings().IncludeAdult {
		result.KnownFor = hideAdult(result.KnownFor)
	}
	if result.KnownFor == nil {
		result.KnownFor = []models.Title{}
	}
	return result, nil
}

// Genres returns the genre filter list of the given catalog.
func (s *Service) Genres(ctx context.Context, providerID string) ([]models.Genre, error) {
	p := s.providerByID(providerID)
	if p == nil {
		return []models.Genre{}, nil
	}
	v, _, err := cached(s.store, s.cacheKey(p.ID(), "genres", s.getSettings().Language), 30*24*time.Hour,
		func() ([]models.Genre, error) { return p.Genres(ctx) })
	return v, err
}

// Countries returns the country filter list of the given catalog; a catalog
// without countries simply gets an empty list.
func (s *Service) Countries(ctx context.Context, providerID string) ([]models.Genre, error) {
	p := s.providerByID(providerID)
	if p == nil {
		return []models.Genre{}, nil
	}
	cp, ok := p.(interface {
		Countries(context.Context) ([]models.Genre, error)
	})
	if !ok {
		return []models.Genre{}, nil
	}
	v, _, err := cached(s.store, s.cacheKey(p.ID(), "countries"), 30*24*time.Hour,
		func() ([]models.Genre, error) { return cp.Countries(ctx) })
	return v, err
}

// Tags returns tags of one group of the given catalog.
func (s *Service) Tags(ctx context.Context, group, providerID string) ([]models.Tag, error) {
	p := s.providerByID(providerID)
	if p == nil {
		return []models.Tag{}, nil
	}
	tp, ok := p.(interface {
		Tags(context.Context, string) ([]models.Tag, error)
	})
	if !ok {
		return []models.Tag{}, nil
	}
	v, _, err := cached(s.store, s.cacheKey(p.ID(), "tags", group), 30*24*time.Hour,
		func() ([]models.Tag, error) { return tp.Tags(ctx, group) })
	return v, err
}

// Sorts returns the sort options the given catalog accepts.
func (s *Service) Sorts(ctx context.Context, providerID string) ([]models.SortOption, error) {
	p := s.providerByID(providerID)
	if p == nil {
		return []models.SortOption{}, nil
	}
	sp, ok := p.(interface {
		Sorts(context.Context) ([]models.SortOption, error)
	})
	if !ok {
		return []models.SortOption{}, nil
	}
	v, _, err := cached(s.store, s.cacheKey(p.ID(), "sorts"), 30*24*time.Hour,
		func() ([]models.SortOption, error) { return sp.Sorts(ctx) })
	return v, err
}

// Years returns available release years of the given catalog.
func (s *Service) Years(ctx context.Context, providerID string) ([]int, error) {
	p := s.providerByID(providerID)
	if p == nil {
		return []int{}, nil
	}
	yp, ok := p.(interface {
		YearRange(context.Context) ([]int, error)
	})
	if !ok {
		return []int{}, nil
	}
	v, _, err := cached(s.store, s.cacheKey(p.ID(), "years"), 30*24*time.Hour,
		func() ([]int, error) { return yp.YearRange(ctx) })
	return v, err
}

// EpisodeTranslations returns dub/subtitles with downloadable sources for one
// episode of a title. The list of tracks changes when a new dub is added, so
// it is fetched live and only kept in memory for a minute.
func (s *Service) EpisodeTranslations(ctx context.Context, titleID string, season, episode, episodeID int) ([]models.Translation, error) {
	pid, raw := splitID(titleID)
	p := s.providerByID(pid)
	if p == nil {
		return []models.Translation{}, nil
	}
	if sp, ok := p.(interface {
		EpisodeTranslationsAt(context.Context, string, int, int) ([]models.Translation, error)
	}); ok {
		return memoCached(s, s.cacheKey(p.ID(), "eptrans", raw, season, episode), time.Minute,
			func() ([]models.Translation, error) { return sp.EpisodeTranslationsAt(ctx, raw, season, episode) })
	}
	ap, ok := p.(*adrama.Provider)
	if !ok {
		return []models.Translation{}, nil
	}
	return memoCached(s, s.cacheKey(p.ID(), "eptrans", episodeID), time.Minute,
		func() ([]models.Translation, error) { return ap.EpisodeTranslations(ctx, episodeID) })
}

// ReleaseSources returns release-level translations with usable sources —
// movies keep their video links in release translations instead of episodes.
func (s *Service) ReleaseSources(ctx context.Context, providerID string) ([]models.Translation, error) {
	pid, raw := splitID(providerID)
	p := s.providerByID(pid)
	if p == nil {
		return []models.Translation{}, nil
	}
	if sp, ok := p.(interface {
		ReleaseSources(context.Context, string) ([]models.Translation, error)
	}); ok {
		return memoCached(s, s.cacheKey(p.ID(), "relsrc", raw), time.Minute,
			func() ([]models.Translation, error) { return sp.ReleaseSources(ctx, raw) })
	}
	ap, ok := p.(*adrama.Provider)
	if !ok {
		return []models.Translation{}, nil
	}
	return memoCached(s, s.cacheKey(p.ID(), "relsrc", raw), time.Minute,
		func() ([]models.Translation, error) { return ap.ReleaseSources(ctx, raw) })
}
