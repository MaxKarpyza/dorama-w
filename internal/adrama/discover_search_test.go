package adrama

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"doramaw/internal/models"
)

// searchFixture imitates /releases/search: 25 items per page, total=60.
// Attributes follow the id: even ids are South Korea, odd ones China; every
// third release is a comedy, the rest romance (listing names are lowercase);
// every fourth is a movie, the rest series; every seventh is 18+.
func searchFixture(ctx context.Context, query string, page int) (PageData, error) {
	out := PageData{Page: page, Total: 60}
	for id := (page-1)*25 + 1; id <= min(page*25, 60); id++ {
		it := ReleaseBrief{
			ID:          id,
			Titles:      Titles{Ru: query + " тайтл " + strconv.Itoa(id)},
			Kind:        1,
			Year:        2020 + id%5,
			ReleaseDate: "2020-01-01",
		}
		if id%2 == 0 {
			it.Countries = []string{"Корея Южная"}
		} else {
			it.Countries = []string{"Китай"}
		}
		if id%3 == 0 {
			it.Genres = []string{"комедия"}
		} else {
			it.Genres = []string{"романтика"}
		}
		if id%4 == 0 {
			it.Kind = 0
		}
		if id%7 == 0 {
			it.Restrict = 18
		}
		out.Items = append(out.Items, it)
	}
	return out, nil
}

// newSearchProvider wires the fixture into a provider whose filter cache is
// pre-filled (the config genre names differ in case from the listing ones).
// /releases is trapped: a search listing must never call it.
func newSearchProvider(t *testing.T) *Provider {
	t.Helper()
	p := NewProvider(nil)
	p.filters = &filters{Genres: []filterEntry{
		{ID: 20, Name: "Романтика"},
		{ID: 12, Name: "Комедия"},
	}}
	p.at = time.Now()
	p.searchPage = searchFixture
	p.releases = func(ctx context.Context, lp ListParams) (PageData, error) {
		return PageData{}, errors.New("releases не должен вызываться при поиске")
	}
	return p
}

func discoverIDs(t *testing.T, p *Provider, q models.DiscoverQuery, page int) []string {
	t.Helper()
	q.Page = page
	res, err := p.Discover(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return pageIDs(res)
}

// A non-empty query must go to /releases/search, never to /releases: the
// server ignores the key parameter there.
func TestDiscoverSearchRoute(t *testing.T) {
	p := newSearchProvider(t)
	ids := discoverIDs(t, p, models.DiscoverQuery{Query: "луна", IncludeAdult: true}, 1)
	if len(ids) != 25 || ids[0] != "1" || ids[24] != "25" {
		t.Fatalf("страница 1: %d тайтлов %v…", len(ids), ids[:3])
	}
}

// The remaining filters are applied locally to the search stream.
func TestDiscoverSearchLocalFilters(t *testing.T) {
	p := newSearchProvider(t)

	// Страна: только чётные id (Корея Южная).
	ids := discoverIDs(t, p, models.DiscoverQuery{Query: "луна", IncludeAdult: true,
		Countries: []string{"Корея Южная"}}, 1)
	if len(ids) != 25 || ids[0] != "2" {
		t.Fatalf("страна: %d тайтлов, первый %s", len(ids), ids[0])
	}
	for _, id := range ids {
		n, _ := strconv.Atoi(id)
		if n%2 != 0 {
			t.Fatalf("страна: id %s — не Корея Южная", id)
		}
	}

	// Жанр: id из конфига «Романтика» против строчного «романтика» в выдаче.
	ids = discoverIDs(t, p, models.DiscoverQuery{Query: "луна", IncludeAdult: true,
		Genres: []int{20}}, 1)
	if len(ids) == 0 {
		t.Fatal("жанр: пусто")
	}
	for _, id := range ids {
		n, _ := strconv.Atoi(id)
		if n%3 == 0 {
			t.Fatalf("жанр: комедия %s прошла фильтр «Романтика»", id)
		}
	}

	// Тип: только фильмы (id, кратные четырём).
	ids = discoverIDs(t, p, models.DiscoverQuery{Query: "луна", IncludeAdult: true,
		Kind: "movie"}, 1)
	if len(ids) == 0 {
		t.Fatal("тип: пусто")
	}
	for _, id := range ids {
		n, _ := strconv.Atoi(id)
		if n%4 != 0 {
			t.Fatalf("тип: сериал %s прошёл фильтр «Фильмы»", id)
		}
	}

	// Год: Year = 2020 + id%5, фильтр с 2023 оставляет id%5 >= 3.
	ids = discoverIDs(t, p, models.DiscoverQuery{Query: "луна", IncludeAdult: true,
		YearFrom: 2023}, 1)
	if len(ids) == 0 {
		t.Fatal("год: пусто")
	}
	for _, id := range ids {
		n, _ := strconv.Atoi(id)
		if n%5 < 3 {
			t.Fatalf("год: id %s (год %d) при YearFrom=2023", id, 2020+n%5)
		}
	}

	// 18+ скрываются локально.
	page, err := p.Discover(context.Background(), models.DiscoverQuery{Query: "луна", Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	expectAdult(t, page)
}

// Pages of a filtered search stream are dense: every kept release is shown
// exactly once, the last page is shorter only when the results run out.
// 60 тайтлов минус 8 кратных семи (18+) = 52: страницы 25/25/2.
func TestDiscoverSearchDensePages(t *testing.T) {
	p := newSearchProvider(t)
	q := models.DiscoverQuery{Query: "луна"}
	first := discoverIDs(t, p, q, 1)
	second := discoverIDs(t, p, q, 2)
	third := discoverIDs(t, p, q, 3)
	if len(first) != 25 || len(second) != 25 || len(third) != 2 {
		t.Fatalf("размеры страниц: %d/%d/%d", len(first), len(second), len(third))
	}
	var want []string
	for id := 1; id <= 60; id++ {
		if id%7 != 0 {
			want = append(want, strconv.Itoa(id))
		}
	}
	all := append(append(append([]string{}, first...), second...), third...)
	if len(all) != len(want) {
		t.Fatalf("всего %d тайтлов, ожидалось %d", len(all), len(want))
	}
	for i := range want {
		if all[i] != want[i] {
			t.Fatalf("позиция %d: %s, ожидался %s", i, all[i], want[i])
		}
	}
}

// A whitespace-only query is not a search: the listing goes to /releases.
func TestDiscoverBlankQueryUsesReleases(t *testing.T) {
	p := newSearchProvider(t)
	p.searchPage = func(ctx context.Context, query string, page int) (PageData, error) {
		return PageData{}, errors.New("поиск не должен вызываться при пустом запросе")
	}
	p.releases = fixtureReleases
	res, err := p.Discover(context.Background(), models.DiscoverQuery{
		Query: "   ", Page: 1, IncludeAdult: true, Sort: "date_updated",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Items) != 30 || res.Items[0].ID != "1" {
		t.Fatalf("выдача: %d тайтлов, первый %s", len(res.Items), res.Items[0].ID)
	}
}
