package serialy

import (
	"reflect"
	"strings"
	"testing"
)

// titlePageFragment — реальные фрагменты страницы сериала serialy-novinki.vip.
const titlePageFragment = `<html><head>
<link rel="canonical" href="https://serialy-novinki.vip/3901-jelloustoun-marshaly-2026.html">
</head><body>
<h1>Йеллоустоун: Маршалы (2026)</h1>
<div class="pmovie__original-title">Marshals</div>
<div class="pmovie__poster img-fit-cover">
    <img src="/uploads/posts/2026-06/marshaly.jpg" loading="lazy" alt="Йеллоустоун: Маршалы (2026)"/>
</div>
<div class="pmovie__year">США, каждая серия по 45 мин</div>
<ul class="pmovie__header-list flex-grow-1">
    <li>
        <div>Жанр:</div>
        <a href="https://serialy-novinki.vip/boeviki-2026/">Боевики 2026</a> / <a href="https://serialy-novinki.vip/dramy-2026/">Драмы 2026</a> / <a href="https://serialy-novinki.vip/korejskie-serialy/">Корейские сериалы</a>
    </li>
    <li>
        <div>Актеры:</div>
        Люк Граймс, Логан Маршалл-Грин, Гил Бирмингем
    </li>
    <li class="pmovie__header-list--accent"><span>Возраст:</span> <span>18+</span></li>
</ul>
<div class="card__ratings flex-grow-1 d-flex">
    <div class="card__rating-ext site js-count-rating-all" data-text="">
        <div class="card__rating-ext-count centered-content">4.1</div>
        <span>Голосов: <span data-vote-num-id="3901">14</span></span>
    </div>
    <div class="card__rating-ext imdb" data-text="IM">6.10 <span>(4200)</span></div>
    <div class="card__rating-ext kp" data-text="КП">6.730 <span>(1754)</span></div>
</div>
<ul class="page__subcol-side2 pmovie__header-list">
    <li class="pmovie__header-list--accent"><span>Качество:</span> <span>4K UHD</span></li>
    <li><div>Дата выхода 1-й серии:</div> 1 марта 2026</li>
    <li><div>Все переводы:</div> HDrezka Studio, LE-Production, LostFilm, ТО Дубляжная</li>
</ul>
<div class="page__text full-text clearfix"><p>Описание &laquo;сериала&raquo;.</p></div>
<video-player id="myPlayer" data-title-id="8251367" data-publisher-id="1068" ident="player_1" data-aggregator="kp" is-show-banner="false"></video-player>
<iframe data-src="https://ollo-as.stloadi.live/?token_movie=128286e52d22d1d1dbd634250d1f86&amp;token=a661896e1e592c3592234ae510aa74" width="100%" height="100%"></iframe>
<iframe data-src="https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367" width="100%" height="100%"></iframe>
</body></html>`

func TestParseTitlePage(t *testing.T) {
	tp := ParseTitlePage([]byte(titlePageFragment))

	for _, c := range []struct {
		name string
		got  any
		want any
	}{
		{"ID", tp.ID, "3901"},
		{"Name", tp.Name, "Йеллоустоун: Маршалы (2026)"},
		{"Year", tp.Year, 2026},
		{"OriginalName", tp.OriginalName, "Marshals"},
		{"Poster", tp.Poster, "https://serialy-novinki.vip/uploads/posts/2026-06/marshaly.jpg"},
		{"Country", tp.Country, "США"},
		{"RuntimeMin", tp.RuntimeMin, 45},
		{"Age", tp.Age, "18+"},
		{"Quality", tp.Quality, "4K UHD"},
		{"Rating", tp.Rating, 4.1},
		{"Votes", tp.Votes, 14},
		{"IMDb", tp.IMDb, 6.1},
		{"KP", tp.KP, 6.73},
		{"Description", tp.Description, "Описание «сериала»."},
	} {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("страница сериала: %s = %v, нужно %v", c.name, c.got, c.want)
		}
	}
	if strings.Contains(tp.Description, "<") {
		t.Errorf("страница сериала: Description содержит теги: %q", tp.Description)
	}

	if got := tp.Genres; !reflect.DeepEqual(got, []string{"Боевики", "Драмы"}) {
		t.Errorf("страница сериала: Genres = %v, нужно [Боевики Драмы]", got)
	}
	if got := tp.Actors; !reflect.DeepEqual(got, []string{"Люк Граймс", "Логан Маршалл-Грин", "Гил Бирмингем"}) {
		t.Errorf("страница сериала: Actors = %v, нужно 3 актера", got)
	}
	if got := tp.Translators; !reflect.DeepEqual(got, []string{"HDrezka Studio", "LE-Production", "LostFilm", "ТО Дубляжная"}) {
		t.Errorf("страница сериала: Translators = %v, нужно 4 перевода", got)
	}

	if len(tp.Players) != 3 {
		t.Fatalf("страница сериала: получено %d плееров, нужно 3", len(tp.Players))
	}
	cvh := tp.Players[0]
	if cvh.Kind != "cvh" || cvh.URL != "" || cvh.Pub != "1068" || cvh.Aggr != "kp" || cvh.TitleID != "8251367" {
		t.Errorf("плеер 1 = %+v, нужно Kind=cvh Pub=1068 Aggr=kp TitleID=8251367 с пустым URL", cvh)
	}
	alloha := tp.Players[1]
	if alloha.Kind != "alloha" || !strings.Contains(alloha.URL, "token_movie=") || !strings.Contains(alloha.URL, "&token=") {
		t.Errorf("плеер 2 = %+v, нужен alloha с URL, содержащим token_movie= и раскодированный &", alloha)
	}
	obrut := tp.Players[2]
	if obrut.Kind != "obrut" || obrut.URL != "https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367" {
		t.Errorf("плеер 3 = %+v, нужен obrut с URL https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367", obrut)
	}
}

func TestParseTitlePageWithoutPlayersAndCanonical(t *testing.T) {
	page := `<html><body><h1>Тест (2020)</h1><p>Без плееров и canonical.</p></body></html>`
	tp := ParseTitlePage([]byte(page))
	if len(tp.Players) != 0 {
		t.Errorf("страница без плееров: Players = %v, нужно пусто", tp.Players)
	}
	if tp.ID != "" {
		t.Errorf("страница без canonical: ID = %q, нужно пусто", tp.ID)
	}
}

func TestParseTitlePagePlayersFilter(t *testing.T) {
	// Чужой iframe пропускается, дубликаты по Kind+URL убираются, работает src вместо data-src.
	page := `<html><body>
<iframe src="https://www.youtube.com/embed/abc123"></iframe>
<iframe src="https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367"></iframe>
<iframe data-src="https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367"></iframe>
<iframe src="https://other.example.com/player"></iframe>
</body></html>`
	tp := ParseTitlePage([]byte(page))
	if len(tp.Players) != 1 {
		t.Fatalf("фильтр iframe: получено %d плееров, нужно 1: %+v", len(tp.Players), tp.Players)
	}
	if tp.Players[0].Kind != "obrut" || tp.Players[0].URL != "https://bd66373a.obrut.show/embed/1IjM/kinopoisk/8251367" {
		t.Errorf("фильтр iframe: игнорируются чужие iframe и дубликаты = %+v", tp.Players[0])
	}
}
