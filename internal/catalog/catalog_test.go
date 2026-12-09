package catalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"doramaw/internal/adrama"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// fakeProvider serves a fixed catalog and counts the calls.
type fakeProvider struct {
	mu          sync.Mutex
	home, list  int
	searchAdult bool
	details     *models.TitleDetails
	person      *models.Person
	// seasons подменяет ответ Season по сырому id тайтла; seasonCalls
	// считает обращения к нему.
	seasons     map[string]*models.Season
	seasonCalls int
}

func title(id, name string, adult bool) models.Title {
	return models.Title{ID: id, Provider: "fake", Name: name, Adult: adult}
}

func (f *fakeProvider) ID() string   { return "fake" }
func (f *fakeProvider) Name() string { return "Fake" }

func (f *fakeProvider) Home(ctx context.Context) ([]models.HomeSection, error) {
	f.mu.Lock()
	f.home++
	f.mu.Unlock()
	return []models.HomeSection{
		{ID: "new", Title: "Новинки", Kind: "poster", Items: []models.Title{title("1", "Обычный", false), title("2", "18+", true)}},
		{ID: "hot", Title: "Популярное", Kind: "wide", Items: []models.Title{title("3", "Только 18+", true)}},
	}, nil
}

func (f *fakeProvider) Search(ctx context.Context, query string, page int, includeAdult bool) (models.Page, error) {
	f.mu.Lock()
	f.list++
	f.searchAdult = includeAdult
	f.mu.Unlock()
	items := []models.Title{title("11", "Найденный", false)}
	if includeAdult {
		items = append(items, title("12", "Найденный 18+", true))
	}
	return models.Page{Page: page, TotalPages: 1, TotalResults: len(items), Items: items}, nil
}

func (f *fakeProvider) Discover(ctx context.Context, q models.DiscoverQuery) (models.Page, error) {
	return f.Search(ctx, q.Query, q.Page, q.IncludeAdult)
}

func (f *fakeProvider) Title(ctx context.Context, providerID string) (*models.TitleDetails, error) {
	if f.details != nil {
		d := *f.details
		return &d, nil
	}
	return &models.TitleDetails{Title: title(providerID, "Тайтл "+providerID, false),
		Similar: []models.Title{title("21", "Похожий", false)}}, nil
}

func (f *fakeProvider) Tracks(ctx context.Context, providerID string) ([]models.Translation, error) {
	return []models.Translation{}, nil
}
func (f *fakeProvider) Seasons(ctx context.Context, providerID string) ([]models.SeasonSummary, error) {
	return []models.SeasonSummary{}, nil
}
func (f *fakeProvider) Season(ctx context.Context, providerID string, season int) (*models.Season, error) {
	f.mu.Lock()
	f.seasonCalls++
	s, ok := f.seasons[providerID]
	f.mu.Unlock()
	if !ok {
		return &models.Season{}, nil
	}
	return s, nil
}
func (f *fakeProvider) Person(ctx context.Context, providerID string) (*models.Person, error) {
	if f.person != nil {
		p := *f.person
		return &p, nil
	}
	return &models.Person{}, nil
}
func (f *fakeProvider) Genres(ctx context.Context) ([]models.Genre, error) {
	return []models.Genre{}, nil
}

func (f *fakeProvider) calls() (home, list int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.home, f.list
}

func newTestService(t *testing.T, p *fakeProvider, includeAdult *bool) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Service{
		store:       st,
		getSettings: func() models.Settings { return models.Settings{IncludeAdult: *includeAdult} },
		httpClient:  &http.Client{},
		prefix:      CachePrefix("test"),
		memo:        map[string]memoEntry{},
	}
	s.providers = map[string]Provider{p.ID(): p}
	s.defaultID = p.ID()
	s.images = NewImages(filepath.Join(t.TempDir(), "img"), func() int { return 0 }, s.httpClient)
	return s
}

// The home page is cached regardless of the filter, and the filter is applied
// to the answer: the section that consists of 18+ titles only disappears.
func TestHomeCachedAndFiltered(t *testing.T) {
	includeAdult := false
	p := &fakeProvider{}
	s := newTestService(t, p, &includeAdult)
	home, err := s.Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Sections) != 1 || len(home.Sections[0].Items) != 1 || home.Sections[0].Items[0].ID != "fake:1" {
		t.Fatalf("с фильтром: %+v", home.Sections)
	}
	includeAdult = true
	home, err = s.Home(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(home.Sections) != 2 || len(home.Sections[0].Items) != 2 {
		t.Fatalf("без фильтра: %+v", home.Sections)
	}
	if h, _ := p.calls(); h != 1 {
		t.Fatalf("провайдер вызван %d раз, ожидался один", h)
	}
}

// The local titles table is written when the answer arrives from the provider
// and is left alone when it comes from the cache.
func TestListingsUpsertOnlyOnMiss(t *testing.T) {
	includeAdult := true
	p := &fakeProvider{}
	s := newTestService(t, p, &includeAdult)
	if _, err := s.Home(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertTitles([]models.Title{title("fake:1", "изменено", false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Home(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.store.GetTitle("fake:1"); got == nil || got.Name != "изменено" {
		t.Fatalf("из кэша запись перезаписана: %+v", got)
	}
	s.ClearCache()
	if _, err := s.Home(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.store.GetTitle("fake:1"); got == nil || got.Name != "Обычный" {
		t.Fatalf("после промаха запись не обновлена: %+v", got)
	}
	if got, _ := s.store.GetTitle("fake:2"); got == nil || !got.Adult {
		t.Fatalf("взрослый тайтл: %+v", got)
	}
}

// Search and discover pass the setting to the provider and cache the answers
// under separate keys.
func TestSearchAndDiscoverRespectAdultSetting(t *testing.T) {
	includeAdult := false
	p := &fakeProvider{}
	s := newTestService(t, p, &includeAdult)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		page, err := s.Search(ctx, "поиск", 1)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != "fake:11" {
			t.Fatalf("поиск с фильтром: %v %+v", err, page.Items)
		}
		page, err = s.Discover(ctx, models.DiscoverQuery{Page: 1, Query: "поиск"})
		if err != nil || len(page.Items) != 1 {
			t.Fatalf("подборка с фильтром: %v %+v", err, page.Items)
		}
	}
	if _, lists := p.calls(); lists != 2 {
		t.Fatalf("списочных вызовов %d, ожидалось 2", lists)
	}
	includeAdult = true
	page, err := s.Discover(ctx, models.DiscoverQuery{Page: 1, Query: "поиск"})
	if err != nil || len(page.Items) != 2 || !page.Items[1].Adult {
		t.Fatalf("подборка без фильтра: %v %+v", err, page.Items)
	}
	if !p.searchAdult {
		t.Fatal("флаг не передан провайдеру")
	}
}

func TestCachedHitAndExpiry(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "cache.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	calls := 0
	load := func() (int, error) { calls++; return calls, nil }
	v, hit, err := cached(st, "k", time.Hour, load)
	if err != nil || hit || v != 1 {
		t.Fatalf("первый вызов: %v %v %v", v, hit, err)
	}
	v, hit, err = cached(st, "k", time.Hour, load)
	if err != nil || !hit || v != 1 || calls != 1 {
		t.Fatalf("второй вызов: %v %v %v calls=%d", v, hit, err, calls)
	}
	// Истёкшая запись не выдаётся: загрузка идёт заново.
	v, hit, err = cached(st, "expired", -time.Second, load)
	if err != nil || hit || v != 2 {
		t.Fatalf("истёкший: %v %v %v", v, hit, err)
	}
	if _, ok := st.CacheGet("expired"); ok {
		t.Fatal("запись с отрицательным TTL выдана как свежая")
	}
	if _, _, err := cached(st, "err", time.Hour, func() (int, error) { return 0, errors.New("сбой") }); err == nil {
		t.Fatal("ошибка загрузки не возвращена")
	}
	if _, ok := st.CacheGet("err"); ok {
		t.Fatal("ошибка закэширована")
	}
}

func TestCacheKeyCollision(t *testing.T) {
	s := &Service{prefix: "t:"}
	pairs := []struct{ a, b []any }{
		{[]any{[]string{"a", "b"}}, []any{[]string{"a b"}}},
		{[]any{"ab", "c"}, []any{"a", "bc"}},
		{[]any{[]int{1, 2}}, []any{[]int{12}}},
		{[]any{[]string{"a"}, true}, []any{[]string{"a"}, false}},
	}
	for _, pr := range pairs {
		if a, b := s.cacheKey("p", "k", pr.a...), s.cacheKey("p", "k", pr.b...); a == b {
			t.Errorf("коллизия ключа: %v / %v", pr.a, pr.b)
		}
	}
	if a, b := s.cacheKey("p", "k", "x"), s.cacheKey("p", "k", "x"); a != b || !strings.HasPrefix(a, "t:p:k:") {
		t.Fatalf("ключ нестабилен: %q %q", a, b)
	}
	if a, b := s.cacheKey("p", "k", models.DiscoverQuery{Countries: []string{"Китай", "Япония"}}), s.cacheKey("p", "k", models.DiscoverQuery{Countries: []string{"Китай"}}); a == b {
		t.Fatal("фильтр стран не попал в ключ")
	}
}

func TestMemoLimitAndExpiry(t *testing.T) {
	s := &Service{memo: map[string]memoEntry{}}
	load := func() (int, error) { return 1, nil }
	for i := 0; i < memoLimit+5; i++ {
		if _, err := memoCached(s, "k"+strings.Repeat("x", i+1), time.Hour, load); err != nil {
			t.Fatal(err)
		}
	}
	s.memoMu.Lock()
	size := len(s.memo)
	s.memoMu.Unlock()
	if size != memoLimit {
		t.Fatalf("memo держит %d записей при пределе %d", size, memoLimit)
	}
	if _, err := memoCached(s, "x", time.Hour, load); err != nil {
		t.Fatal(err)
	}
	s.memoMu.Lock()
	_, kept := s.memo["x"]
	s.memoMu.Unlock()
	if !kept {
		t.Fatal("новая запись не сохранилась при полном memo")
	}
	memoCached(s, "old", -time.Second, load)
	memoCached(s, "fresh", time.Hour, load)
	s.memoMu.Lock()
	_, stale := s.memo["old"]
	s.memoMu.Unlock()
	if stale {
		t.Fatal("истёкшая запись осталась в memo после вставки")
	}
}

func TestImagesRefuseLocalAddresses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("запрос дошёл до локального сервера")
	}))
	defer srv.Close()
	img := NewImages(filepath.Join(t.TempDir(), "img"), func() int { return 0 }, &http.Client{Transport: &http.Transport{}})
	for _, raw := range []string{srv.URL + "/a.jpg", "http://localhost/a.jpg", "http://192.168.0.2/a.jpg", "http://[::1]/a.jpg", "file:///etc/passwd"} {
		w := httptest.NewRecorder()
		if img.ServeRemote(w, httptest.NewRequest(http.MethodGet, "/", nil), "w300", raw) {
			t.Errorf("%s принят", raw)
		}
	}
	// Итоговый IP проверяется при соединении: имя, разрешившееся в 127.0.0.1,
	// не проходит и через diалер.
	dial := img.direct.Transport.(*http.Transport).DialContext
	conn, err := dial(context.Background(), "tcp", "localhost:"+strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
	if err == nil {
		conn.Close()
		t.Fatal("соединение с localhost установлено")
	}
	if !errors.Is(err, adrama.ErrLocalHost) {
		t.Fatalf("err = %v", err)
	}
}

func TestImagesRemoteClientWithProxy(t *testing.T) {
	proxy := http.ProxyURL(&url.URL{Scheme: "http", Host: "127.0.0.1:3128"})
	plain := http.ProxyURL(nil)
	for _, tc := range []struct {
		proxy  func(*http.Request) (*url.URL, error)
		direct bool
	}{{proxy, false}, {plain, true}} {
		img := NewImages(filepath.Join(t.TempDir(), "img"), func() int { return 0 },
			&http.Client{Transport: &http.Transport{Proxy: tc.proxy}})
		got := img.remoteClient(httptest.NewRequest(http.MethodGet, "https://img.example/a.jpg", nil))
		if (got == img.direct) != tc.direct {
			t.Fatalf("через прокси=%v, выбран прямой клиент=%v", !tc.direct, got == img.direct)
		}
	}
}

// The 18+ filter reaches the title card too: an adult title does not open
// directly, and "Похожие"/filmography lose their adult entries.
func TestAdultFilterHidesCardSimilarAndFilmography(t *testing.T) {
	includeAdult := true
	p := &fakeProvider{
		details: &models.TitleDetails{
			Title:   title("7", "18+ тайтл", true),
			Similar: []models.Title{title("21", "Похожий", false), title("22", "Похожий 18+", true)},
		},
		person: &models.Person{KnownFor: []models.Title{
			title("31", "Обычный", false), title("32", "Фильм 18+", true),
		}},
	}
	s := newTestService(t, p, &includeAdult)
	ctx := context.Background()
	if d, err := s.Title(ctx, "fake:7"); err != nil || len(d.Similar) != 2 {
		t.Fatalf("без фильтра: %v %+v", err, d)
	}
	if person, err := s.Person(ctx, "fake:5"); err != nil || len(person.KnownFor) != 2 {
		t.Fatalf("без фильтра: %v %+v", err, person)
	}

	includeAdult = false
	if _, err := s.Title(ctx, "fake:7"); err == nil {
		t.Fatal("карточка 18+ открылась при выключенном фильтре")
	}
	if person, err := s.Person(ctx, "fake:5"); err != nil || len(person.KnownFor) != 1 || person.KnownFor[0].ID != "fake:31" {
		t.Fatalf("фильмография с фильтром: %v %+v", err, person)
	}

	p.details = &models.TitleDetails{
		Title:   title("8", "Обычный", false),
		Similar: []models.Title{title("21", "Похожий", false), title("22", "Похожий 18+", true)},
	}
	d, err := s.Title(ctx, "fake:8")
	if err != nil || len(d.Similar) != 1 || d.Similar[0].ID != "fake:21" {
		t.Fatalf("похожие с фильтром: %v %+v", err, d.Similar)
	}
}

// The dubbed-episode counter asks the provider once per title, caches the
// number, skips titles of another provider and is dropped by RefreshListings.
func TestDubbedEpisodesCountsAndCaches(t *testing.T) {
	includeAdult := true
	p := &fakeProvider{seasons: map[string]*models.Season{
		"1": {Episodes: []models.Episode{
			{ID: "1", Types: []string{"voice", "subtitles"}},
			{ID: "2", Types: []string{"subtitles"}},
			{ID: "3", Types: []string{"voice"}},
			{ID: "4"},
		}},
		"2": {Episodes: []models.Episode{
			{ID: "1", Types: []string{"auto_subtitles"}},
		}},
	}}
	s := newTestService(t, p, &includeAdult)
	ctx := context.Background()

	var evMu sync.Mutex
	events := map[string]int{}
	got, err := s.DubbedEpisodes(ctx, []string{"fake:1", "fake:2", "other:9", ""},
		func(id string, n int) {
			evMu.Lock()
			events[id] = n
			evMu.Unlock()
		})
	if err != nil {
		t.Fatal(err)
	}
	if got["fake:1"] != 2 || got["fake:2"] != 0 {
		t.Fatalf("счётчики: %v", got)
	}
	if len(events) != 2 || events["fake:1"] != 2 || events["fake:2"] != 0 {
		t.Fatalf("события по мере готовности: %v", events)
	}
	if _, ok := got["other:9"]; ok {
		t.Fatal("тайтл чужого провайдера попав в ответ")
	}
	if p.seasonCalls != 2 {
		t.Fatalf("запросов к провайдеру: %d, ожидалось 2", p.seasonCalls)
	}

	// Повторный вызов берёт числа из кэша, провайдер не дёргается.
	if _, err := s.DubbedEpisodes(ctx, []string{"fake:1", "fake:2"}, nil); err != nil {
		t.Fatal(err)
	}
	if p.seasonCalls != 2 {
		t.Fatalf("кэш счётчиков не сработал: %d запросов", p.seasonCalls)
	}

	// «Обновить» сбрасывает кэш счётчиков.
	s.RefreshListings()
	if _, err := s.DubbedEpisodes(ctx, []string{"fake:1"}, nil); err != nil {
		t.Fatal(err)
	}
	if p.seasonCalls != 3 {
		t.Fatalf("после RefreshListings счётчик не перечитан: %d запросов", p.seasonCalls)
	}
}

// The title page follows the same rule: the snapshot is saved once, when it
// is loaded from the provider.
func TestTitleUpsertOnlyOnMiss(t *testing.T) {
	includeAdult := true
	p := &fakeProvider{}
	s := newTestService(t, p, &includeAdult)
	ctx := context.Background()
	if _, err := s.TitleCached(ctx, "fake:7"); err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertTitles([]models.Title{title("fake:7", "изменено", false)}); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Title(ctx, "fake:7"); err != nil || d.Name != "Тайтл 7" {
		t.Fatalf("карточка: %v %+v", err, d)
	}
	if got, _ := s.store.GetTitle("fake:7"); got == nil || got.Name != "изменено" {
		t.Fatalf("из кэша запись перезаписана: %+v", got)
	}
}
