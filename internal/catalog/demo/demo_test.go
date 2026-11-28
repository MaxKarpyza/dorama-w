package demo

import (
	"context"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"doramaw/internal/models"
)

func TestIdentity(t *testing.T) {
	p := New()
	if p.ID() != "demo" || p.Name() != "Демо-каталог" {
		t.Fatalf("unexpected identity: %s / %s", p.ID(), p.Name())
	}
}

func TestFixturesInvariants(t *testing.T) {
	if len(fixtures) != 12 {
		t.Fatalf("fixtures = %d", len(fixtures))
	}
	countries := map[string]bool{}
	bl, adult := 0, 0
	for _, f := range fixtures {
		countries[f.country] = true
		if f.year < 2020 || f.year > 2026 {
			t.Errorf("%s: year %d out of range", f.name, f.year)
		}
		if f.voteAverage < 6.5 || f.voteAverage > 9.2 {
			t.Errorf("%s: rating %.1f out of range", f.name, f.voteAverage)
		}
		if f.seasons < 1 || f.seasons > 3 {
			t.Errorf("%s: seasons %d", f.name, f.seasons)
		}
		for s := 1; s <= f.seasons; s++ {
			if n := f.episodesIn(s); n < 8 || n > 16 {
				t.Errorf("%s: season %d has %d episodes", f.name, s, n)
			}
		}
		if !strings.HasPrefix(f.poster(), "demo:"+strconv.Itoa(f.id)+":") {
			t.Errorf("%s: bad poster %q", f.name, f.poster())
		}
		if f.adult {
			adult++
		}
		if hasAllGenres(f, map[int]bool{genreBL.ID: true}) {
			bl++
		}
	}
	for _, cc := range []string{"KR", "CN", "JP", "TH", "TW"} {
		if !countries[cc] {
			t.Errorf("no title for country %s", cc)
		}
	}
	if bl < 3 {
		t.Errorf("BL titles = %d", bl)
	}
	if adult != 2 {
		t.Errorf("adult titles = %d", adult)
	}
}

func TestHome(t *testing.T) {
	sections, err := New().Home(context.Background())
	if err != nil {
		t.Fatalf("Home: %v", err)
	}
	want := []string{"trending", "new", "bl", "kr", "th"}
	if len(sections) != len(want) {
		t.Fatalf("sections = %d", len(sections))
	}
	for i, id := range want {
		if sections[i].ID != id {
			t.Errorf("section %d = %s, want %s", i, sections[i].ID, id)
		}
		if sections[i].Title == "" || len(sections[i].Items) == 0 {
			t.Errorf("section %s is empty", id)
		}
		for _, it := range sections[i].Items {
			if it.Provider != "demo" || it.Adult {
				t.Errorf("section %s: unexpected item %+v", id, it)
			}
		}
	}
	for _, it := range sections[2].Items {
		f, ok := findFixture(it.ID)
		if !ok || !hasAllGenres(f, map[int]bool{genreBL.ID: true}) {
			t.Errorf("BL section contains non-BL title %s", it.Name)
		}
	}
}

func TestSearch(t *testing.T) {
	p := New()

	page, err := p.Search(context.Background(), "ЛУННЫЙ", 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.TotalResults != 1 || len(page.Items) != 1 || page.Items[0].Name != "Лунный чай" {
		t.Fatalf("unexpected search result: %+v", page)
	}
	if page.Page != 1 || page.TotalPages != 1 {
		t.Errorf("page meta: %+v", page)
	}

	page, err = p.Search(context.Background(), "snow", 1)
	if err != nil {
		t.Fatalf("Search by original: %v", err)
	}
	if page.TotalResults != 1 || page.Items[0].OriginalName != "April Snow" {
		t.Errorf("original name search: %+v", page)
	}

	page, err = p.Search(context.Background(), "нет такого", 1)
	if err != nil {
		t.Fatalf("Search empty: %v", err)
	}
	if page.TotalResults != 0 || len(page.Items) != 0 || page.Items == nil {
		t.Errorf("empty search: %+v", page)
	}

	page, err = p.Search(context.Background(), "", 2)
	if err != nil {
		t.Fatalf("Search page 2: %v", err)
	}
	if page.Page != 2 || len(page.Items) != 0 {
		t.Errorf("page 2: %+v", page)
	}
}

func TestDiscoverFilters(t *testing.T) {
	p := New()

	page, err := p.Discover(context.Background(), models.DiscoverQuery{
		Countries: []string{"kr"},
		Genres:    []int{genreDrama.ID},
		YearFrom:  2022,
		YearTo:    2024,
	})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(page.Items) == 0 {
		t.Fatal("no items")
	}
	for _, it := range page.Items {
		f, _ := findFixture(it.ID)
		if f.country != "KR" || f.year < 2022 || f.year > 2024 {
			t.Errorf("unexpected item %s (%s, %d)", f.name, f.country, f.year)
		}
		if !hasAllGenres(f, map[int]bool{genreDrama.ID: true}) {
			t.Errorf("%s misses Drama", f.name)
		}
	}

	page, err = p.Discover(context.Background(), models.DiscoverQuery{
		Countries: []string{"TH"},
		Genres:    []int{genreBL.ID, genreDrama.ID},
	})
	if err != nil {
		t.Fatalf("Discover AND genres: %v", err)
	}
	if page.TotalResults != 1 || page.Items[0].Name != "Сердце на двоих" {
		t.Errorf("AND genres: %+v", page)
	}

	page, err = p.Discover(context.Background(), models.DiscoverQuery{IncludeAdult: true})
	if err != nil {
		t.Fatalf("Discover adult: %v", err)
	}
	if page.TotalResults != len(fixtures) {
		t.Errorf("adult results = %d", page.TotalResults)
	}
	page, err = p.Discover(context.Background(), models.DiscoverQuery{})
	if err != nil {
		t.Fatalf("Discover default: %v", err)
	}
	if page.TotalResults != len(fixtures)-2 {
		t.Errorf("default results = %d", page.TotalResults)
	}
}

func TestDiscoverSort(t *testing.T) {
	p := New()

	key := func(f fixture) float64 {
		digits := strings.ReplaceAll(f.firstAir, "-", "")
		n, _ := strconv.Atoi(digits)
		return float64(n)
	}
	cases := []struct {
		name string
		sort string
		key  func(f fixture) float64
	}{
		{"popularity", "popularity.desc", func(f fixture) float64 { return f.popularity }},
		{"vote_average", "vote_average.desc", func(f fixture) float64 { return f.voteAverage }},
		{"first_air_date", "first_air_date.desc", key},
	}
	for _, tc := range cases {
		page, err := p.Discover(context.Background(), models.DiscoverQuery{Sort: tc.sort, IncludeAdult: true})
		if err != nil {
			t.Fatalf("%s: %v", tc.sort, err)
		}
		if len(page.Items) != len(fixtures) {
			t.Fatalf("%s: items = %d", tc.sort, len(page.Items))
		}
		for i := 1; i < len(page.Items); i++ {
			prev, _ := findFixture(page.Items[i-1].ID)
			cur, _ := findFixture(page.Items[i].ID)
			if tc.key(cur) > tc.key(prev) {
				t.Errorf("%s: %s (%.2f) before %s (%.2f)", tc.sort, cur.name, tc.key(cur), prev.name, tc.key(prev))
			}
		}
	}
}

func TestTitleDetails(t *testing.T) {
	p := New()
	d, err := p.Title(context.Background(), "3")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if d.ID != "3" || d.Provider != "demo" || d.Name != "Сердце на двоих" {
		t.Fatalf("details: %+v", d.Title)
	}
	if d.PosterPath != "demo:3:С" || d.BackdropPath != d.PosterPath {
		t.Errorf("poster = %q, backdrop = %q", d.PosterPath, d.BackdropPath)
	}
	if d.Runtime <= 0 || len(d.Networks) == 0 || d.Homepage == "" {
		t.Errorf("runtime/networks/homepage: %+v", d)
	}
	if len(d.SeasonList) != 2 {
		t.Fatalf("season list = %+v", d.SeasonList)
	}
	total := 0
	for i, s := range d.SeasonList {
		if s.Season != i+1 || s.EpisodeCount < 8 || s.EpisodeCount > 16 || s.AirDate == "" {
			t.Errorf("season summary: %+v", s)
		}
		total += s.EpisodeCount
	}
	if d.Episodes != total {
		t.Errorf("episodes = %d, summaries total = %d", d.Episodes, total)
	}
	if len(d.Cast) < 3 || len(d.Cast) > 5 {
		t.Errorf("cast = %+v", d.Cast)
	}
	for i, m := range d.Cast {
		if m.Order != i || m.Name == "" || m.ProfilePath == "" {
			t.Errorf("cast member: %+v", m)
		}
	}
	if len(d.Similar) != 3 || len(d.Recommendations) != 3 {
		t.Fatalf("similar = %d, recommendations = %d", len(d.Similar), len(d.Recommendations))
	}
	for _, it := range append(d.Similar, d.Recommendations...) {
		if it.ID == d.ID {
			t.Errorf("self reference in similar/recommendations")
		}
	}
	if len(d.WatchProviders) < 1 || len(d.WatchProviders) > 2 {
		t.Errorf("providers = %+v", d.WatchProviders)
	}
	if d.WatchProviders[0].URL == "" || d.WatchProviders[0].Type == "" {
		t.Errorf("provider fields: %+v", d.WatchProviders[0])
	}

	adult, err := p.Title(context.Background(), "9")
	if err != nil {
		t.Fatalf("adult title: %v", err)
	}
	if !adult.Adult || adult.ContentRating != "18+" {
		t.Errorf("adult flags: adult=%v rating=%q", adult.Adult, adult.ContentRating)
	}
}

func TestTitleAndSeasonErrors(t *testing.T) {
	p := New()
	if _, err := p.Title(context.Background(), "999"); err == nil {
		t.Fatal("expected error for unknown title")
	}
	if _, err := p.Title(context.Background(), "abc"); err == nil {
		t.Fatal("expected error for non numeric id")
	}
	if _, err := p.Season(context.Background(), "1", 0); err == nil {
		t.Fatal("expected error for season 0")
	}
	if _, err := p.Season(context.Background(), "1", 9); err == nil {
		t.Fatal("expected error for missing season")
	}
	if _, err := p.Person(context.Background(), "9999"); err == nil {
		t.Fatal("expected error for unknown person")
	}
}

func TestSeasonDeterministic(t *testing.T) {
	p := New()
	d, err := p.Title(context.Background(), "4")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	for _, summary := range d.SeasonList {
		s, err := p.Season(context.Background(), "4", summary.Season)
		if err != nil {
			t.Fatalf("Season %d: %v", summary.Season, err)
		}
		if len(s.Episodes) != summary.EpisodeCount {
			t.Errorf("season %d episodes = %d, want %d", summary.Season, len(s.Episodes), summary.EpisodeCount)
		}
		if s.AirDate != summary.AirDate {
			t.Errorf("season %d air date = %s, want %s", summary.Season, s.AirDate, summary.AirDate)
		}
		for i, e := range s.Episodes {
			if e.Season != summary.Season || e.Number != i+1 || e.AirDate == "" || e.Runtime < 40 {
				t.Errorf("episode %d: %+v", i, e)
			}
			if i > 0 && e.AirDate <= s.Episodes[i-1].AirDate {
				t.Errorf("episode dates not increasing at %d", i)
			}
		}
		again, err := p.Season(context.Background(), "4", summary.Season)
		if err != nil {
			t.Fatalf("Season again: %v", err)
		}
		if !reflect.DeepEqual(s, again) {
			t.Errorf("season %d is not deterministic", summary.Season)
		}
	}
}

func TestPerson(t *testing.T) {
	p := New()
	d, err := p.Title(context.Background(), "1")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	castID := d.Cast[0].ID

	person, err := p.Person(context.Background(), castID)
	if err != nil {
		t.Fatalf("Person: %v", err)
	}
	if person.ID != castID || person.Name != d.Cast[0].Name || person.ProfilePath == "" {
		t.Errorf("person: %+v", person)
	}
	found := false
	for _, it := range person.KnownFor {
		if it.ID == "1" {
			found = true
		}
	}
	if !found {
		t.Errorf("known for does not include title: %+v", person.KnownFor)
	}
}

func TestGenres(t *testing.T) {
	genres, err := New().Genres(context.Background())
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	names := map[string]bool{}
	for _, g := range genres {
		names[g.Name] = true
	}
	for _, want := range []string{"Drama", "Romance", "Comedy", "BL", "Thriller"} {
		if !names[want] {
			t.Errorf("genre %q missing", want)
		}
	}
}

func TestContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := New()
	if _, err := p.Home(ctx); err == nil {
		t.Error("Home should honour cancelled context")
	}
	if _, err := p.Search(ctx, "x", 1); err == nil {
		t.Error("Search should honour cancelled context")
	}
	if _, err := p.Discover(ctx, models.DiscoverQuery{}); err == nil {
		t.Error("Discover should honour cancelled context")
	}
}
