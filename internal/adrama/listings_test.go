package adrama

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"doramaw/internal/models"
)

const (
	cnA = "1"
	cnB = "2"
)

// fixtureReleases imitates /releases: country 1 holds ids 1..100, country 2
// holds ids 51..110, every 7th release is 18+. Country 2 repeats part of
// country 1, like real multi-country selections do. "rating" sorts by id
// descending, "popular" has no local ranking.
func fixtureReleases(ctx context.Context, lp ListParams) (PageData, error) {
	cn := ""
	if len(lp.Countries) > 0 {
		cn = lp.Countries[0]
	}
	ids := make([]int, 0, 110)
	if cn == "" || cn == cnA {
		for id := 1; id <= 100; id++ {
			ids = append(ids, id)
		}
	}
	if cn == "" || cn == cnB {
		for id := 51; id <= 110; id++ {
			ids = append(ids, id)
		}
	}
	if lp.Sort == "rating" {
		for i, j := 0, len(ids)-1; i < j; i, j = i+1, j-1 {
			ids[i], ids[j] = ids[j], ids[i]
		}
	}
	perPage := max(lp.PerPage, 1)
	start := min((max(lp.Page, 1)-1)*perPage, len(ids))
	end := min(start+perPage, len(ids))
	out := PageData{Page: lp.Page, Total: len(ids)}
	for _, id := range ids[start:end] {
		out.Items = append(out.Items, fixtureRelease(id))
	}
	return out, nil
}

func fixtureRelease(id int) ReleaseBrief {
	restrict := 0
	if id%7 == 0 {
		restrict = 18
	}
	return ReleaseBrief{ID: id, Titles: Titles{Ru: "Тайтл " + strconv.Itoa(id)}, Restrict: restrict, RatingScore: float64(id)}
}

func pageIDs(p models.Page) []string {
	out := make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		out = append(out, it.ID)
	}
	return out
}

func expectAdult(t *testing.T, p models.Page) {
	t.Helper()
	for _, it := range p.Items {
		if it.Adult {
			t.Fatalf("в выдаче 18+ тайтл %s", it.ID)
		}
	}
}

// With the 18+ filter on, consecutive pages are dense: every non-adult release
// is shown exactly once and no page has a gap left by a dropped one.
func TestDiscoverHideAdultDensePages(t *testing.T) {
	p := NewProvider(nil)
	calls := map[string]int{}
	var mu sync.Mutex
	p.releases = func(ctx context.Context, lp ListParams) (PageData, error) {
		mu.Lock()
		calls[strconv.Itoa(lp.Page)]++
		mu.Unlock()
		return fixtureReleases(ctx, lp)
	}
	var got []string
	var counts []int
	for pg := 1; pg <= 5; pg++ {
		page, err := p.discoverMerged(context.Background(), ListParams{Countries: []string{cnA}, PerPage: 30, Page: pg, Sort: "popular"}, true)
		if err != nil {
			t.Fatal(err)
		}
		expectAdult(t, page)
		if page.Page != pg {
			t.Fatalf("номер страницы %d вместо %d", page.Page, pg)
		}
		counts = append(counts, len(page.Items))
		got = append(got, pageIDs(page)...)
	}
	// 100 − 14 взрослых = 86 тайтлов: две полные страницы, 26 на третьей.
	if len(got) != 86 || counts[0] != 30 || counts[1] != 30 || counts[2] != 26 || counts[3] != 0 || counts[4] != 0 {
		t.Fatalf("получено %d тайтлов по страницам %v", len(got), counts)
	}
	var want []string
	for id := 1; id <= 100; id++ {
		if id%7 != 0 {
			want = append(want, strconv.Itoa(id))
		}
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("тайтл %d: %s, ожидался %s", i, got[i], want[i])
		}
	}
	if calls["3"] != 1 || calls["4"] != 1 {
		t.Fatalf("страницы перечитаны без memo: %v", calls)
	}
}

func TestDiscoverMergedRanked(t *testing.T) {
	p := NewProvider(nil)
	p.releases = fixtureReleases
	lp := ListParams{Countries: []string{cnA, cnB}, PerPage: 30, Sort: "rating"}

	first, err := p.discoverMerged(context.Background(), func() ListParams { l := lp; l.Page = 1; return l }(), false)
	if err != nil {
		t.Fatal(err)
	}
	at := func(n int) models.Page {
		l := lp
		l.Page = n
		page, err := p.discoverMerged(context.Background(), l, false)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	second := at(2)
	// Дубли стран не попадают в окно: страница N читает сырые страницы
	// 1..N обеих стран и режет общий ряд окнами по 60. Страница 1 — 110..51
	// (60 уникальных, для этого хватило двух сырых страниц), страница 2 — 50..1.
	if ids := pageIDs(first); len(ids) != 60 || ids[0] != "110" || ids[59] != "51" {
		t.Fatalf("страница 1: %d тайтлов", len(ids))
	}
	if ids := pageIDs(second); len(ids) != 50 || ids[0] != "50" || ids[49] != "1" {
		t.Fatalf("страница 2: %d тайтлов", len(ids))
	}
	seen := map[string]bool{}
	for _, id := range append(pageIDs(first), pageIDs(second)...) {
		if seen[id] {
			t.Fatalf("дубликат %s", id)
		}
		seen[id] = true
	}
}

// Without a comparable sort the merged page keeps the selection order: the
// first country's block, then the second one's, without duplicates.
func TestDiscoverMergedKeepsCountryOrder(t *testing.T) {
	p := NewProvider(nil)
	p.releases = fixtureReleases
	page, err := p.discoverMerged(context.Background(), ListParams{Countries: []string{cnA, cnB}, PerPage: 30, Page: 1, Sort: "popular"}, false)
	if err != nil {
		t.Fatal(err)
	}
	ids := pageIDs(page)
	if len(ids) != 60 || ids[0] != "1" || ids[29] != "30" || ids[30] != "51" || ids[59] != "80" {
		t.Fatalf("страница 1 должна держать 30 тайтлов страны 1: %v", ids)
	}
	if page.TotalResults != 160 {
		t.Fatalf("total = %d", page.TotalResults)
	}
}

func TestDiscoverMergedHideAdultMulti(t *testing.T) {
	p := NewProvider(nil)
	p.releases = fixtureReleases
	var got []string
	for pg := 1; pg <= 3; pg++ {
		page, err := p.discoverMerged(context.Background(), ListParams{Countries: []string{cnA, cnB}, PerPage: 30, Page: pg, Sort: "popular"}, true)
		if err != nil {
			t.Fatal(err)
		}
		expectAdult(t, page)
		got = append(got, pageIDs(page)...)
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("дубликат %s", id)
		}
		seen[id] = true
	}
	// 110 − 15 взрослых = 95 тайтлов; страница 1 заполнена целиком: 26
	// тайтлов первой страны, затем вторая страна с той же страницы.
	if len(got) != 95 || got[0] != "1" || got[26] != "51" {
		t.Fatalf("слияние: %d тайтлов, %v…", len(got), got[:3])
	}
}

func TestDiscoverHideAdultRoute(t *testing.T) {
	p := NewProvider(nil)
	p.releases = fixtureReleases
	// Сравнимая сортировка при выключенном фильтре: страница 2 — окно 70..41
	// сырых страниц 1..2.
	page, err := p.discoverMerged(context.Background(), ListParams{Countries: []string{cnA}, PerPage: 30, Page: 2, Sort: "rating"}, false)
	if err != nil || len(page.Items) != 30 || pageIDs(page)[0] != "70" {
		t.Fatalf("страница 2 по рейтингу: %v %v", err, pageIDs(page))
	}
}

func TestSearchHideAdultDensePages(t *testing.T) {
	p := NewProvider(nil)
	p.searchPage = func(ctx context.Context, query string, page int) (PageData, error) {
		out := PageData{Page: page, Total: 50}
		for id := (page-1)*20 + 1; id <= min(page*20, 50); id++ {
			restrict := 0
			if id%5 == 0 {
				restrict = 18
			}
			out.Items = append(out.Items, ReleaseBrief{ID: id, Titles: Titles{Ru: query}, Restrict: restrict})
		}
		return out, nil
	}
	first, err := p.Search(context.Background(), "тест", 1, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := p.Search(context.Background(), "тест", 2, false)
	if err != nil {
		t.Fatal(err)
	}
	// Без 18+ остаются 40 тайтлов: по 20 на страницу, вторая — 26..50 без кратных пяти.
	if ids := pageIDs(second); len(ids) != 20 || ids[0] != "26" || ids[19] != "49" {
		t.Fatalf("страница 2: %v", ids)
	}
	// TotalPages считается по отфильтрованному потоку: 40 тайтлов — две страницы.
	if len(first.Items) != 20 || second.TotalPages != 2 || first.TotalResults != 50 {
		t.Fatalf("страницы: %d/%d total=%d", len(first.Items), second.TotalPages, first.TotalResults)
	}
	all, err := p.Search(context.Background(), "тест", 1, true)
	if err != nil || len(all.Items) != 20 {
		t.Fatalf("без фильтра: %v %d", err, len(all.Items))
	}
}

func TestFetchManyKeepsOrderAndFails(t *testing.T) {
	out, err := fetchMany(context.Background(), 12, func(ctx context.Context, i int) (PageData, error) {
		time.Sleep(time.Duration(12-i) * time.Millisecond)
		return PageData{Page: i}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, d := range out {
		if d.Page != i {
			t.Fatalf("порядок потерян: %v", out)
		}
	}
	sentinel := errors.New("сбой")
	_, err = fetchMany(context.Background(), 8, func(ctx context.Context, i int) (PageData, error) {
		if i == 1 {
			return PageData{}, sentinel
		}
		<-ctx.Done()
		if ctx.Err() == nil {
			t.Error("остальные запросы не отменены после ошибки")
		}
		return PageData{}, ctx.Err()
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v", err)
	}
}
