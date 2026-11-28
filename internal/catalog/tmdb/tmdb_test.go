package tmdb

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"doramaw/internal/models"
)

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewWithBaseURL("secret-token", func() models.Settings {
		return models.DefaultSettings()
	}, srv.Client(), srv.URL)
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestNewDefaults(t *testing.T) {
	c := New("tok", nil, nil)
	if c.ID() != "tmdb" || c.Name() != "TMDB" {
		t.Fatalf("unexpected identity: %s/%s", c.ID(), c.Name())
	}
	if c.baseURL != defaultBaseURL {
		t.Fatalf("unexpected base url: %s", c.baseURL)
	}
	if c.language() != "ru-RU" {
		t.Fatalf("unexpected language: %s", c.language())
	}
}

func TestSearchMappingAndAuth(t *testing.T) {
	var gotAuth, gotAccept, gotUA string
	var gotQuery map[string][]string

	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/tv" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotUA = r.Header.Get("User-Agent")
		gotQuery = r.URL.Query()
		writeJSON(w, `{
			"page": 2, "total_pages": 7, "total_results": 130,
			"results": [{
				"id": 42, "name": "После дождя", "original_name": "After the Rain",
				"overview": "Описание", "poster_path": "/p.jpg", "backdrop_path": "/b.jpg",
				"first_air_date": "2024-05-01", "last_air_date": "2024-07-01",
				"origin_country": ["KR"], "genres": [{"id": 18, "name": "Drama"}],
				"vote_average": 8.1, "vote_count": 900, "number_of_seasons": 2, "number_of_episodes": 16
			}]
		}`)
	})

	page, err := c.Search(context.Background(), "дождь", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotAuth != "Bearer secret-token" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Errorf("Accept = %q", gotAccept)
	}
	if gotUA != "DoramaW/0.1" {
		t.Errorf("User-Agent = %q", gotUA)
	}
	if got := gotQuery["query"]; len(got) != 1 || got[0] != "дождь" {
		t.Errorf("query = %v", got)
	}
	if got := gotQuery["page"]; len(got) != 1 || got[0] != "2" {
		t.Errorf("page = %v", got)
	}
	if got := gotQuery["language"]; len(got) != 1 || got[0] != "ru-RU" {
		t.Errorf("language = %v", got)
	}
	if got := gotQuery["include_adult"]; len(got) != 1 || got[0] != "true" {
		t.Errorf("include_adult = %v", got)
	}

	if page.Page != 2 || page.TotalPages != 7 || page.TotalResults != 130 {
		t.Fatalf("unexpected page: %+v", page)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d", len(page.Items))
	}
	it := page.Items[0]
	if it.ID != "42" || it.Provider != "tmdb" || it.Name != "После дождя" || it.OriginalName != "After the Rain" {
		t.Errorf("unexpected item: %+v", it)
	}
	if it.Seasons != 2 || it.Episodes != 16 || it.VoteCount != 900 {
		t.Errorf("counts not mapped: %+v", it)
	}
	if len(it.Countries) != 1 || it.Countries[0] != "KR" || len(it.Genres) != 1 || it.Genres[0].Name != "Drama" {
		t.Errorf("countries/genres not mapped: %+v", it)
	}
}

func TestDiscoverSingleCountry(t *testing.T) {
	var gotQuery map[string][]string

	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		writeJSON(w, `{"page":1,"total_pages":1,"total_results":1,"results":[{"id":9,"name":"Лунный чай"}]}`)
	})

	_, err := c.Discover(context.Background(), models.DiscoverQuery{
		Countries: []string{"KR"},
		Genres:    []int{18, 10749},
		YearFrom:  2020,
		YearTo:    2024,
		Sort:      "vote_average.desc",
		Page:      1,
	})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	want := map[string]string{
		"with_origin_country":          "KR",
		"with_genres":                  "18,10749",
		"without_genres":               "16,10762,10763,10764,10767,99",
		"first_air_date.gte":           "2020-01-01",
		"first_air_date.lte":           "2024-12-31",
		"sort_by":                      "vote_average.desc",
		"page":                         "1",
		"language":                     "ru-RU",
		"include_adult":                "true",
		"include_null_first_air_dates": "false",
	}
	for key, value := range want {
		got := gotQuery[key]
		if len(got) != 1 || got[0] != value {
			t.Errorf("%s = %v, want %q", key, got, value)
		}
	}
}

func TestDiscoverUnknownSortFallsBack(t *testing.T) {
	var gotQuery map[string][]string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		writeJSON(w, `{"page":1,"total_pages":1,"total_results":1,"results":[{"id":1,"name":"x"}]}`)
	})

	if _, err := c.Discover(context.Background(), models.DiscoverQuery{Sort: "nonsense"}); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if got := gotQuery["sort_by"]; len(got) != 1 || got[0] != "popularity.desc" {
		t.Errorf("sort_by = %v", got)
	}
	if got := gotQuery["with_origin_country"]; len(got) != 1 || got[0] != strings.Join(defaultCountries, "|") {
		t.Errorf("with_origin_country = %v", got)
	}
}

func TestDiscoverCountriesORFallback(t *testing.T) {
	var orRequests, singleRequests int32

	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		origin := q.Get("with_origin_country")
		if strings.Contains(origin, "|") {
			atomic.AddInt32(&orRequests, 1)
			writeJSON(w, `{"page":1,"total_pages":0,"total_results":0,"results":[]}`)
			return
		}
		atomic.AddInt32(&singleRequests, 1)
		switch origin {
		case "KR":
			writeJSON(w, `{"page":1,"total_pages":1,"total_results":2,"results":[
				{"id":1,"name":"Корейский 1","popularity":50},
				{"id":2,"name":"Корейский 2","popularity":10}
			]}`)
		case "CN":
			writeJSON(w, `{"page":1,"total_pages":1,"total_results":2,"results":[
				{"id":3,"name":"Китайский","popularity":70},
				{"id":2,"name":"Дубль","popularity":10}
			]}`)
		default:
			t.Errorf("unexpected country %q", origin)
			writeJSON(w, `{"results":[]}`)
		}
	})

	page, err := c.Discover(context.Background(), models.DiscoverQuery{Countries: []string{"KR", "CN"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if atomic.LoadInt32(&orRequests) != 1 {
		t.Errorf("OR requests = %d", orRequests)
	}
	if atomic.LoadInt32(&singleRequests) != 2 {
		t.Errorf("single requests = %d", singleRequests)
	}
	if len(page.Items) != 3 {
		t.Fatalf("items = %d: %+v", len(page.Items), page.Items)
	}
	wantOrder := []string{"3", "1", "2"}
	for i, want := range wantOrder {
		if page.Items[i].ID != want {
			t.Errorf("item %d = %s, want %s (order by popularity)", i, page.Items[i].ID, want)
		}
	}
	if page.TotalResults != 4 || page.TotalPages != 1 || page.Page != 1 {
		t.Errorf("unexpected page meta: %+v", page)
	}
}

func TestTitleDetails(t *testing.T) {
	var gotQuery map[string][]string

	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/123" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		writeJSON(w, `{
			"id": 123, "name": "Лунный свет", "original_name": "Moonlight",
			"overview": "Описание сериала", "tagline": "Тише, чем кажется",
			"poster_path": "/p.jpg", "backdrop_path": "/b.jpg",
			"first_air_date": "2024-03-01", "last_air_date": "2024-05-01", "status": "Ended",
			"origin_country": ["KR"], "genres": [{"id": 18, "name": "Drama"}], "adult": false,
			"vote_average": 8.4, "vote_count": 1200, "number_of_seasons": 2, "number_of_episodes": 24,
			"episode_run_time": [62],
			"networks": [{"id": 1, "name": "tvN"}],
			"homepage": "https://example.com",
			"external_ids": {"imdb_id": "tt123", "tvdb_id": 456, "facebook_id": "fb", "instagram_id": "", "twitter_id": "tw"},
			"seasons": [{"season_number": 1, "name": "Сезон 1", "episode_count": 12, "air_date": "2024-03-01", "poster_path": "/s1.jpg", "overview": "первый"}],
			"credits": {"cast": [{"id": 7, "name": "Ким Со А", "character": "Ханна", "profile_path": "/a.jpg", "order": 3}]},
			"similar": {"results": [{"id": 11, "name": "Похожий"}]},
			"recommendations": {"results": [{"id": 12, "name": "Рекомендация"}]},
			"videos": {"results": [
				{"key": "teaser", "site": "YouTube", "type": "Teaser"},
				{"key": "trailer", "site": "YouTube", "type": "Trailer"},
				{"key": "other", "site": "Vimeo", "type": "Trailer"}
			]},
			"watch/providers": {"results": {
				"RU": {"link": "https://watch.example/ru",
					"flatrate": [{"provider_name": "Kinopoisk", "logo_path": "/k.png"}],
					"rent": [{"provider_name": "Rent", "logo_path": "/r.png"}]},
				"US": {"link": "https://watch.example/us", "buy": [{"provider_name": "US Buy", "logo_path": "/u.png"}]}
			}},
			"content_ratings": {"results": [{"iso_3166_1": "US", "rating": "TV-MA"}, {"iso_3166_1": "RU", "rating": "18+"}]}
		}`)
	})

	d, err := c.Title(context.Background(), "123")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if got := gotQuery["append_to_response"]; len(got) != 1 || !strings.Contains(got[0], "watch/providers") {
		t.Errorf("append_to_response = %v", got)
	}
	if d.ID != "123" || d.Provider != "tmdb" || d.Name != "Лунный свет" || d.Tagline != "Тише, чем кажется" {
		t.Errorf("unexpected details: %+v", d.Title)
	}
	if d.Runtime != 62 || d.Status != "Ended" || d.Seasons != 2 || d.Episodes != 24 {
		t.Errorf("runtime/status/counts: %+v", d)
	}
	if len(d.Networks) != 1 || d.Networks[0] != "tvN" || d.Homepage != "https://example.com" {
		t.Errorf("networks/homepage: %+v", d)
	}
	if len(d.ExternalIDs) != 4 || d.ExternalIDs["imdb_id"] != "tt123" || d.ExternalIDs["tvdb_id"] != "456" || d.ExternalIDs["twitter_id"] != "tw" {
		t.Errorf("external ids: %+v", d.ExternalIDs)
	}
	if len(d.SeasonList) != 1 || d.SeasonList[0].Season != 1 || d.SeasonList[0].EpisodeCount != 12 {
		t.Errorf("season list: %+v", d.SeasonList)
	}
	if len(d.Cast) != 1 || d.Cast[0].ID != "7" || d.Cast[0].Character != "Ханна" {
		t.Errorf("cast: %+v", d.Cast)
	}
	if len(d.Similar) != 1 || d.Similar[0].ID != "11" || len(d.Recommendations) != 1 || d.Recommendations[0].ID != "12" {
		t.Errorf("similar/recommendations: %+v / %+v", d.Similar, d.Recommendations)
	}
	if d.TrailerURL != "https://www.youtube.com/watch?v=trailer" {
		t.Errorf("trailer = %q", d.TrailerURL)
	}
	if len(d.WatchProviders) != 2 {
		t.Fatalf("providers = %+v", d.WatchProviders)
	}
	if d.WatchProviders[0].Type != "flatrate" || d.WatchProviders[0].Name != "Kinopoisk" || d.WatchProviders[0].URL != "https://watch.example/ru" {
		t.Errorf("flatrate = %+v", d.WatchProviders[0])
	}
	if d.WatchProviders[1].Type != "rent" {
		t.Errorf("rent = %+v", d.WatchProviders[1])
	}
	if d.ContentRating != "18+" {
		t.Errorf("content rating = %q", d.ContentRating)
	}
}

func TestTitleMultilanguageFallback(t *testing.T) {
	var requests int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		switch r.URL.Query().Get("language") {
		case "ru-RU":
			writeJSON(w, `{"id": 5, "name": "", "overview": "", "episode_run_time": [50]}`)
		case "en-US":
			writeJSON(w, `{"id": 5, "name": "English Name", "overview": "English overview"}`)
		default:
			t.Errorf("unexpected language %q", r.URL.Query().Get("language"))
		}
	})

	d, err := c.Title(context.Background(), "5")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if atomic.LoadInt32(&requests) != 2 {
		t.Errorf("requests = %d", requests)
	}
	if d.Name != "English Name" || d.Overview != "English overview" {
		t.Errorf("fallback not applied: %q / %q", d.Name, d.Overview)
	}
}

func TestTitleWatchProviderRegionFallbackUS(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, `{
			"id": 77, "name": "X",
			"watch/providers": {"results": {"US": {"link": "https://us", "flatrate": [{"provider_name": "Hulu"}]}}},
			"content_ratings": {"results": [{"iso_3166_1": "DE", "rating": "16"}]}
		}`)
	})
	d, err := c.Title(context.Background(), "77")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if len(d.WatchProviders) != 1 || d.WatchProviders[0].URL != "https://us" || d.WatchProviders[0].Name != "Hulu" {
		t.Errorf("providers = %+v", d.WatchProviders)
	}
	if d.ContentRating != "16" {
		t.Errorf("rating = %q", d.ContentRating)
	}
}

func TestSeason(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/tv/123/season/2" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		writeJSON(w, `{
			"season_number": 2, "name": "Сезон 2", "overview": "описание", "air_date": "2025-01-10",
			"poster_path": "/s2.jpg",
			"episodes": [{"season_number": 2, "episode_number": 1, "name": "Начало", "overview": "эп", "air_date": "2025-01-10", "runtime": 61, "still_path": "/e1.jpg"}]
		}`)
	})

	s, err := c.Season(context.Background(), "123", 2)
	if err != nil {
		t.Fatalf("Season: %v", err)
	}
	if s.Season != 2 || s.Name != "Сезон 2" || len(s.Episodes) != 1 {
		t.Fatalf("unexpected season: %+v", s)
	}
	e := s.Episodes[0]
	if e.Season != 2 || e.Number != 1 || e.Runtime != 61 || e.StillPath != "/e1.jpg" {
		t.Errorf("episode: %+v", e)
	}
}

func TestGenresCached(t *testing.T) {
	var requests int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&requests, 1)
		writeJSON(w, `{"genres": [{"id": 18, "name": "Drama"}, {"id": 35, "name": "Comedy"}]}`)
	})

	for i := 0; i < 2; i++ {
		genres, err := c.Genres(context.Background())
		if err != nil {
			t.Fatalf("Genres: %v", err)
		}
		if len(genres) != 2 || genres[0].Name != "Drama" {
			t.Fatalf("genres = %+v", genres)
		}
	}
	if atomic.LoadInt32(&requests) != 1 {
		t.Errorf("requests = %d, want cached single request", requests)
	}
}

func TestPerson(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/person/55" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		writeJSON(w, `{
			"id": 55, "name": "Ким Со А", "biography": "био", "birthday": "1990-02-03",
			"deathday": "", "place_of_birth": "Сеул", "profile_path": "/pr.jpg",
			"combined_credits": {"cast": [
				{"id": 1, "name": "Сериал 1", "media_type": "tv", "first_air_date": "2021-01-01"},
				{"id": 2, "name": "Фильм", "media_type": "movie"},
				{"id": 1, "name": "Сериал 1 дубль", "media_type": "tv"},
				{"id": 3, "name": "Сериал 3", "media_type": "tv"}
			]}
		}`)
	})

	p, err := c.Person(context.Background(), "55")
	if err != nil {
		t.Fatalf("Person: %v", err)
	}
	if p.ID != "55" || p.Name != "Ким Со А" || p.PlaceOfBirth != "Сеул" || p.Birthday != "1990-02-03" {
		t.Errorf("person: %+v", p)
	}
	if len(p.KnownFor) != 2 {
		t.Fatalf("known for = %+v", p.KnownFor)
	}
	if p.KnownFor[0].ID != "1" || p.KnownFor[1].ID != "3" || p.KnownFor[0].Provider != "tmdb" {
		t.Errorf("known for order: %+v", p.KnownFor)
	}
}

func TestHomeBestEffort(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/discover/tv":
			writeJSON(w, `{"page":1,"total_pages":1,"total_results":1,"results":[{"id":1,"name":"Дорама","origin_country":["KR"]}]}`)
		case "/tv/on_the_air":
			http.Error(w, `{"status_message":"boom"}`, http.StatusInternalServerError)
		case "/search/keyword":
			writeJSON(w, `{"results":[]}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	sections, err := c.Home(context.Background())
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	if len(sections) != 7 {
		t.Fatalf("sections = %d: %+v", len(sections), sections)
	}
	seen := map[string]bool{}
	for _, s := range sections {
		seen[s.ID] = true
		if len(s.Items) == 0 || len(s.Items) > maxSectionItems {
			t.Errorf("section %s has %d items", s.ID, len(s.Items))
		}
	}
	if seen["on-air"] {
		t.Errorf("failing section must be dropped")
	}
	if seen["bl"] {
		t.Errorf("BL section must be skipped without keyword")
	}
}

func TestHomeAllSectionsFail(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"status_message":"boom"}`, http.StatusBadGateway)
	})
	if _, err := c.Home(context.Background()); err == nil {
		t.Fatal("expected error when every section fails")
	}
}

func TestErrorsAreWrapped(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"status_message":"Invalid API key"}`, http.StatusUnauthorized)
	})
	_, err := c.Search(context.Background(), "x", 1)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "/search/tv") || !strings.Contains(err.Error(), "Invalid API key") {
		t.Errorf("error = %v", err)
	}
}

func TestRateLimitError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "12")
		http.Error(w, `{}`, http.StatusTooManyRequests)
	})
	_, err := c.Search(context.Background(), "x", 1)
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "429") || !strings.Contains(err.Error(), "retry after 12") {
		t.Errorf("error = %v", err)
	}
}
