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

	"doramaw/internal/catalog/demo"
	"doramaw/internal/catalog/tmdb"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// Provider is the metadata source. Providers return raw provider ids in Title.ID;
// the service normalises them to "<provider>:<id>".
type Provider interface {
	ID() string
	Name() string
	Home(ctx context.Context) ([]models.HomeSection, error)
	Search(ctx context.Context, query string, page int) (models.Page, error)
	Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error)
	Title(ctx context.Context, providerID string) (*models.TitleDetails, error)
	Season(ctx context.Context, providerID string, season int) (*models.Season, error)
	Person(ctx context.Context, providerID string) (*models.Person, error)
	Genres(ctx context.Context) ([]models.Genre, error)
}

type Service struct {
	store       *store.Store
	getSettings func() models.Settings
	httpClient  *http.Client
	images      *Images

	mu       sync.RWMutex
	provider Provider
	token    string
}

func NewService(st *store.Store, getSettings func() models.Settings, hc *http.Client, imagesDir string) *Service {
	s := &Service{
		store:       st,
		getSettings: getSettings,
		httpClient:  hc,
	}
	s.images = NewImages(imagesDir, func() int { return getSettings().ImageCacheMB }, hc)
	_ = s.Reload()
	return s
}

func (s *Service) Images() *Images { return s.images }

// ClearCache drops cached API responses (not artwork).
func (s *Service) ClearCache() { s.store.CachePurge("") }

// Reload rebuilds the active provider from the stored token.
func (s *Service) Reload() error {
	token := strings.TrimSpace(s.store.GetToken())
	var p Provider
	if token == "" {
		p = demo.New()
	} else {
		p = tmdb.New(token, s.getSettings, s.httpClient)
	}
	s.mu.Lock()
	s.provider = p
	s.token = token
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
	s.mu.RLock()
	hasToken := s.token != ""
	s.mu.RUnlock()
	info := models.ProviderInfo{ID: p.ID(), Name: p.Name(), HasToken: hasToken}
	if p.ID() == "demo" {
		info.Notice = "Демо-каталог. Добавьте токен TMDB в настройках, чтобы видеть реальные дорамы."
	} else {
		info.Notice = "This product uses the TMDB API but is not endorsed or certified by TMDB."
	}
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

func (s *Service) Title(ctx context.Context, id string) (*models.TitleDetails, error) {
	provider, raw := splitID(id)
	p := s.active()
	if provider == "" {
		provider = p.ID()
	}
	if provider != p.ID() {
		// A title from a previously active provider (e.g. demo) can still be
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
	s.upsertTitles(details.Title)
	s.upsertTitles(details.Similar...)
	s.upsertTitles(details.Recommendations...)
	return details, nil
}

func (s *Service) Season(ctx context.Context, id string, season int) (*models.Season, error) {
	provider, raw := splitID(id)
	p := s.active()
	if provider != "" && provider != p.ID() {
		return nil, errors.New("сезон недоступен для неактивного каталога")
	}
	result, err := cached(s.store, cacheKey(p.ID(), "season", raw, season, s.getSettings().Language), 12*time.Hour,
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
	return cached(s.store, cacheKey(p.ID(), "genres", s.getSettings().Language), 7*24*time.Hour,
		func() ([]models.Genre, error) { return p.Genres(ctx) })
}
