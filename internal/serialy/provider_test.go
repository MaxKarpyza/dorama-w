package serialy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"doramaw/internal/models"
)

// Карточки-фикстуры листинга: «Первый» (2026, США, боевики), «Второй»
// (2015, Россия, драмы) и «Третий» (2020, Корея Южная, мелодрамы).
const providerCardFirst = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="https://serialy-novinki.vip/5001-pervyj-2026.html">
        <img src="/uploads/posts/2026-12/pervyj.jpg" alt="Первый (2026)"/>
    </a>
    <div class="card__desc flex-grow-1">
        <h2 class="card__title"><a href="https://serialy-novinki.vip/5001-pervyj-2026.html">Первый (2026)</a></h2>
        <ul class="card__list">
            <li><span>Страна:</span> США</li>
            <li><span>Сезоны:</span> 1 сезон</li>
            <li><span>Серии:</span> 8</li>
            <li class="ws-nowrap"><span>Жанр:</span> <a href="https://serialy-novinki.vip/boeviki-2026/">Боевики 2026</a> / <a href="https://serialy-novinki.vip/dramy-2026/">Драмы 2026</a></li>
            <li><span>Премьера сериала:</span> 1 января 2026</li>
            <li><span>Качество:</span> FHD (1080p)</li>
        </ul>
        <p class="card__text line-clamp">Описание первого.</p>
    </div>
    <div class="card__bottom d-flex ai-center">
        <div class="card__ratings flex-grow-1 d-flex">
            <div class="card__rating-ext site js-count-rating-all" data-text="">
                <div class="card__rating-ext-count centered-content">8.0</div>
                <span>Голосов: <span data-vote-num-id="5001">100</span></span>
            </div>
        </div>
    </div>
</article>`

const providerCardSecond = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="https://serialy-novinki.vip/5002-vtoroy-2015.html">
        <img src="/uploads/posts/2015-01/vtoroy.jpg" alt="Второй (2015)"/>
    </a>
    <div class="card__desc flex-grow-1">
        <h2 class="card__title"><a href="https://serialy-novinki.vip/5002-vtoroy-2015.html">Второй (2015)</a></h2>
        <ul class="card__list">
            <li><span>Страна:</span> Россия</li>
            <li><span>Сезоны:</span> 1 сезон</li>
            <li><span>Серии:</span> 4</li>
            <li class="ws-nowrap"><span>Жанр:</span> <a href="https://serialy-novinki.vip/dramy-2015/">Драмы 2015</a></li>
            <li><span>Качество:</span> HD (720p)</li>
        </ul>
        <p class="card__text line-clamp">Описание второго.</p>
    </div>
    <div class="card__bottom d-flex ai-center">
        <div class="card__ratings flex-grow-1 d-flex">
            <div class="card__rating-ext site js-count-rating-all" data-text="">
                <div class="card__rating-ext-count centered-content">6.5</div>
                <span>Голосов: <span data-vote-num-id="5002">20</span></span>
            </div>
        </div>
    </div>
</article>`

const providerCardThird = `<article class="card d-flex">
    <a class="card__img img-fit-cover" href="https://serialy-novinki.vip/5003-tretij-2020.html">
        <img src="/uploads/posts/2020-01/tretij.jpg" alt="Третий (2020)"/>
    </a>
    <div class="card__desc flex-grow-1">
        <h2 class="card__title"><a href="https://serialy-novinki.vip/5003-tretij-2020.html">Третий (2020)</a></h2>
        <ul class="card__list">
            <li><span>Страна:</span> Корея Южная</li>
            <li><span>Сезоны:</span> 1 сезон</li>
            <li><span>Серии:</span> 16</li>
            <li class="ws-nowrap"><span>Жанр:</span> <a href="https://serialy-novinki.vip/melodramy-2020/">Мелодрамы 2020</a></li>
            <li><span>Качество:</span> FHD (1080p)</li>
        </ul>
        <p class="card__text line-clamp">Описание третьего.</p>
    </div>
    <div class="card__bottom d-flex ai-center">
        <div class="card__ratings flex-grow-1 d-flex">
            <div class="card__rating-ext site js-count-rating-all" data-text="">
                <div class="card__rating-ext-count centered-content">7.5</div>
                <span>Голосов: <span data-vote-num-id="5003">50</span></span>
            </div>
        </div>
    </div>
</article>`

const providerListingPagination = `<div class="pagination"><a href="/page/2/">2</a></div>`

const providerListingPage1 = `<html><body>` + providerCardFirst + providerCardSecond + providerListingPagination + `</body></html>`
const providerListingPage2 = `<html><body>` + providerCardThird + `</body></html>`

const providerSearchPage = `<html><body>
<p>По Вашему запросу найдено 14 ответов</p>
` + providerCardFirst + `</body></html>`

// newTestProvider поднимает сервер листинга и возвращает провайдера на нём.
func newTestProvider(t *testing.T) (*Provider, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/main-hd/":
			io.WriteString(w, providerListingPage1)
		case "/main-hd/page/2/":
			io.WriteString(w, providerListingPage2)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(nil)
	c.base = srv.URL
	return NewProvider(c), srv
}

func TestProviderIDName(t *testing.T) {
	p := NewProvider(New(nil))
	if got := p.ID(); got != "serialy" {
		t.Errorf("ID = %q, нужно %q", got, "serialy")
	}
	if got := p.Name(); got != "Serialy-Novinki" {
		t.Errorf("Name = %q, нужно %q", got, "Serialy-Novinki")
	}
}

func TestProviderDiscoverPages(t *testing.T) {
	ctx := context.Background()
	p, _ := newTestProvider(t)

	page1, err := p.Discover(ctx, models.DiscoverQuery{})
	if err != nil {
		t.Fatalf("Discover стр.1: %v", err)
	}
	if len(page1.Items) != 2 {
		t.Fatalf("Discover стр.1: получено %d элементов, нужно 2", len(page1.Items))
	}
	if page1.TotalPages != 2 {
		t.Errorf("Discover стр.1: TotalPages = %d, нужно 2", page1.TotalPages)
	}
	if page1.Items[0].ID != "5001" || page1.Items[1].ID != "5002" {
		t.Errorf("Discover стр.1: порядок карточек [%s %s], нужно [5001 5002]", page1.Items[0].ID, page1.Items[1].ID)
	}
	first := page1.Items[0]
	for _, c := range []struct {
		name string
		got  any
		want any
	}{
		{"Name", first.Name, "Первый"},
		{"Provider", first.Provider, "serialy"},
		{"Year", first.Year, 2026},
		{"Kind", first.Kind, "series"},
		{"VoteAverage", first.VoteAverage, 8.0},
		{"VoteCount", first.VoteCount, 100},
		{"Seasons", first.Seasons, 0},
		{"Episodes", first.Episodes, 0},
		{"FirstAirDate", first.FirstAirDate, "2026-01-01"},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("карточка «Первый»: %s = %v, нужно %v", c.name, c.got, c.want)
		}
	}
	if len(first.Countries) != 1 || first.Countries[0] != "США" {
		t.Errorf("карточка «Первый»: Countries = %v, нужно [США]", first.Countries)
	}
	if len(first.Genres) != 2 || first.Genres[0].ID != 1 || first.Genres[0].Name != "Боевики" || first.Genres[1].ID != 2 {
		t.Errorf("карточка «Первый»: Genres = %+v, нужно [{1 Боевики} {2 Драмы}]", first.Genres)
	}

	page2, err := p.Discover(ctx, models.DiscoverQuery{Page: 2})
	if err != nil {
		t.Fatalf("Discover стр.2: %v", err)
	}
	if len(page2.Items) != 1 {
		t.Fatalf("Discover стр.2: получено %d элементов, нужно 1", len(page2.Items))
	}
	if page2.Items[0].ID != "5003" {
		t.Errorf("Discover стр.2: ID = %s, нужно 5003", page2.Items[0].ID)
	}
}

func TestProviderDiscoverYearFilter(t *testing.T) {
	ctx := context.Background()
	p, _ := newTestProvider(t)

	q := models.DiscoverQuery{}
	q.YearFrom = 2020
	page, err := p.Discover(ctx, q)
	if err != nil {
		t.Fatalf("Discover с YearFrom: %v", err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("Discover с YearFrom=2020: получено %d элементов, нужно 2 (старая карточка отсекается)", len(page.Items))
	}
	if page.Items[0].ID != "5001" || page.Items[1].ID != "5003" {
		t.Errorf("Discover с YearFrom=2020: IDs = [%s %s], нужно [5001 5003]", page.Items[0].ID, page.Items[1].ID)
	}
}

func TestProviderDiscoverGenreFilter(t *testing.T) {
	ctx := context.Background()
	p, _ := newTestProvider(t)

	q := models.DiscoverQuery{}
	q.Genres = []int{1} // Боевики
	page, err := p.Discover(ctx, q)
	if err != nil {
		t.Fatalf("Discover с жанрами: %v", err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("Discover с жанром 1: получено %d элементов, нужно 1", len(page.Items))
	}
	if page.Items[0].ID != "5001" {
		t.Errorf("Discover с жанром 1: ID = %s, нужно 5001", page.Items[0].ID)
	}
}

func TestDiscoverUsesSearchForQuery(t *testing.T) {
	ctx := context.Background()
	sawStory := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/index.php":
			sawStory = r.URL.Query().Has("story")
			io.WriteString(w, `<html><body><p>По Вашему запросу найдено 1 ответов</p>`+providerCardFirst+`</body></html>`)
		case "/main-hd/":
			io.WriteString(w, `<html><body>`+providerCardSecond+`</body></html>`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(nil)
	c.base = srv.URL
	p := NewProvider(c)

	page, err := p.Discover(ctx, models.DiscoverQuery{Provider: "serialy", Query: "дом", Page: 1})
	if err != nil {
		t.Fatalf("Discover с запросом: %v", err)
	}
	if !sawStory {
		t.Errorf("Discover с запросом: сервер не получил запрос со story=")
	}
	if len(page.Items) != 1 {
		t.Fatalf("Discover с запросом: получено %d элементов, нужно 1", len(page.Items))
	}
	if page.Items[0].Name != "Первый" {
		t.Errorf("Discover с запросом: Name = %q, нужно %q (карточка из поисковой выдачи)", page.Items[0].Name, "Первый")
	}
}

func TestProviderSearch(t *testing.T) {
	ctx := context.Background()
	var gotQuery, gotStart string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/index.php" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		q := r.URL.Query()
		gotQuery = q.Get("story")
		gotStart = q.Get("search_start")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, providerSearchPage)
	}))
	t.Cleanup(srv.Close)
	c := New(nil)
	c.base = srv.URL
	p := NewProvider(c)

	page, err := p.Search(ctx, "тест", 1, false)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery != "тест" {
		t.Errorf("story = %q, нужно %q", gotQuery, "тест")
	}
	if gotStart != "1" {
		t.Errorf("search_start = %q, нужно 1 (номер страницы, не смещение)", gotStart)
	}
	if page.TotalResults != 14 {
		t.Errorf("TotalResults = %d, нужно 14", page.TotalResults)
	}
	if page.TotalPages != 2 {
		t.Errorf("TotalPages = %d, нужно 2", page.TotalPages)
	}
	if len(page.Items) != 1 || page.Items[0].ID != "5001" {
		t.Errorf("Items = %+v, нужно 1 карточку 5001", page.Items)
	}

	// Страница 2 уходит как search_start=2: сайт трактует параметр как номер
	// страницы, смещение (page-1)*10 приводило к пустой выдаче после второй.
	if _, err := p.Search(ctx, "тест", 2, false); err != nil {
		t.Fatalf("Search page 2: %v", err)
	}
	if gotStart != "2" {
		t.Errorf("search_start для страницы 2 = %q, нужно 2", gotStart)
	}

	empty, err := p.Search(ctx, "   ", 1, false)
	if err != nil {
		t.Fatalf("Search с пустым запросом: %v", err)
	}
	if len(empty.Items) != 0 || empty.Items == nil {
		t.Errorf("пустой запрос: Items = %+v, нужен пустой срез", empty.Items)
	}
}

func TestProviderReferences(t *testing.T) {
	ctx := context.Background()
	p := NewProvider(New(nil))

	countries, err := p.Countries(ctx)
	if err != nil {
		t.Fatalf("Countries: %v", err)
	}
	if len(countries) != 13 {
		t.Errorf("Countries: получено %d, нужно 13", len(countries))
	}
	if countries[0].ID != 1 || countries[0].Name != "США" {
		t.Errorf("Countries[0] = %+v, нужно {1 США}", countries[0])
	}
	if last := countries[len(countries)-1]; last.ID != 13 || last.Name != "Россия" {
		t.Errorf("Countries[12] = %+v, нужно {13 Россия}", last)
	}

	genres, err := p.Genres(ctx)
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 22 {
		t.Errorf("Genres: получено %d, нужно 22", len(genres))
	}
	if genres[0].ID != 1 || genres[0].Name != "Боевики" {
		t.Errorf("Genres[0] = %+v, нужно {1 Боевики}", genres[0])
	}
	if last := genres[len(genres)-1]; last.ID != 22 || last.Name != "Мультсериалы" {
		t.Errorf("Genres[21] = %+v, нужно {22 Мультсериалы}", last)
	}

	sorts, err := p.Sorts(ctx)
	if err != nil {
		t.Fatalf("Sorts: %v", err)
	}
	if len(sorts) != 1 || sorts[0].Name != "По дате обновления" || !sorts[0].Default || sorts[0].ID != "" {
		t.Errorf("Sorts = %+v, нужно одну сортировку по дате обновления", sorts)
	}

	years, err := p.YearRange(ctx)
	if err != nil {
		t.Fatalf("YearRange: %v", err)
	}
	thisYear := time.Now().Year()
	if len(years) == 0 || years[0] != thisYear+1 || years[len(years)-1] != 2018 {
		t.Errorf("YearRange: границы = [%d..%d], нужно [%d..2018]", years[0], years[len(years)-1], thisYear+1)
	}
	for i := 1; i < len(years); i++ {
		if years[i] >= years[i-1] {
			t.Fatalf("YearRange: годы не убывают на позиции %d (%d >= %d)", i, years[i], years[i-1])
		}
	}
	found := false
	for _, y := range years {
		if y == thisYear {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("YearRange: текущий год %d отсутствует", thisYear)
	}
}

func TestProviderStubs(t *testing.T) {
	ctx := context.Background()
	p := NewProvider(New(nil))

	person, err := p.Person(ctx, "1")
	if err != nil || person == nil {
		t.Errorf("Person = (%+v, %v), нужны непустой объект и nil", person, err)
	}
	home, err := p.Home(ctx)
	if err != nil || home != nil {
		t.Errorf("Home = (%+v, %v), нужны nil и nil", home, err)
	}
}

func TestParseSiteDate(t *testing.T) {
	cases := map[string]string{
		"3 сентября 2003": "2003-09-03",
		"5 декабря 2026":  "2026-12-05",
		"1 января 2020":   "2020-01-01",
		"31 мая 1999":     "1999-05-31",
		"":                "",
		"2026":            "",
		"5 декабря":       "",
		"5 зимы 2026":     "",
	}
	for in, want := range cases {
		if got := parseSiteDate(in); got != want {
			t.Errorf("parseSiteDate(%q) = %q, нужно %q", in, got, want)
		}
	}
}

func TestCardToTitleDropsListingCounters(t *testing.T) {
	tt := cardToTitle(Card{Name: "Тест (2024)", Premiere: "3 сентября 2003", Seasons: 1, Episodes: 0})
	if tt.FirstAirDate != "2003-09-03" {
		t.Errorf("FirstAirDate = %q, нужно «2003-09-03»", tt.FirstAirDate)
	}
	if tt.Seasons != 0 || tt.Episodes != 0 {
		t.Errorf("Seasons/Episodes = %d/%d, нужно 0/0 (счётчики приходят из плееров)", tt.Seasons, tt.Episodes)
	}
}
