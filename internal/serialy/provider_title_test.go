package serialy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Страница сериала с плеером cvh: два сезона, один перевод.
const titleDetailsPage = `<html><head>
<link rel="canonical" href="https://serialy-novinki.vip/101-test-2025.html">
</head><body>
<h1>Тестовый сериал (2025)</h1>
<div class="pmovie__original-title">Test Show</div>
<div class="pmovie__poster"><img src="/uploads/p.jpg"></div>
<div class="pmovie__year">США, каждая серия по 45 мин</div>
<ul class="pmovie__header-list flex-grow-1">
    <li><div>Жанр:</div> <a href="/boeviki-2026/">Боевики 2026</a> / <a href="/dramy-2026/">Драмы 2026</a></li>
    <li><div>Актеры:</div> Иван Тестов, Пётр Пример</li>
    <li class="pmovie__header-list--accent"><span>Возраст:</span> <span>18+</span></li>
    <li class="pmovie__header-list--accent"><span>Качество:</span> <span>4K UHD</span></li>
</ul>
<div class="card__ratings flex-grow-1 d-flex">
    <div class="card__rating-ext site js-count-rating-all" data-text="">
        <div class="card__rating-ext-count centered-content">4.5</div>
        <span>Голосов: <span data-vote-num-id="101">20</span></span>
    </div>
    <div class="card__rating-ext imdb" data-text="IM">7.1 <span>(300)</span></div>
    <div class="card__rating-ext kp" data-text="КП">6.9 <span>(100)</span></div>
</div>
<div class="page__text full-text clearfix"><p>Описание &laquo;теста&raquo;.</p></div>
<video-player data-title-id="77" data-publisher-id="9" data-aggregator="kp"></video-player>
</body></html>`

// Страница сериала без плееров.
const titleDetailsEmptyPage = `<html><body><h1>Тест без плееров (2025)</h1></body></html>`

// Плейлист CDNVideoHub: S1E1 и S2E1 в одной озвучке.
const titleDetailsCVHPlaylist = `{
"titleName": "Тестовый сериал (сериал 2025)",
"items": [
	{"vkId":"1","voiceStudio":"RuDub","name":"RuDub","voiceType":"voice","season":1,"episode":1},
	{"vkId":"2","voiceStudio":"RuDub","name":"RuDub","voiceType":"voice","season":2,"episode":1}
]
}`

// newTitleProvider поднимает сервер со страницей сериала и API плеера
// и возвращает провайдер на нём. Базу CVH переопределяем на сервер теста.
func newTitleProvider(t *testing.T) *Provider {
	t.Helper()
	oldBase := cvhAPIBase
	t.Cleanup(func() { cvhAPIBase = oldBase })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/101-.html":
			io.WriteString(w, titleDetailsPage)
		case "/202-.html":
			io.WriteString(w, titleDetailsEmptyPage)
		case "/api/playlist":
			io.WriteString(w, titleDetailsCVHPlaylist)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	cvhAPIBase = srv.URL + "/api"
	c := New(nil)
	c.base = srv.URL
	return NewProvider(c)
}

func TestProviderTitle(t *testing.T) {
	ctx := context.Background()
	p := newTitleProvider(t)

	details, err := p.Title(ctx, "101")
	if err != nil {
		t.Fatalf("Title: %v", err)
	}
	if details.ID != "101" || details.Provider != providerID {
		t.Errorf("Title: ID/Provider = %q/%q, нужно %q/%q", details.ID, details.Provider, "101", providerID)
	}
	if details.Name != "Тестовый сериал" {
		t.Errorf("Title: Name = %q, нужно «Тестовый сериал» без года", details.Name)
	}
	if details.OriginalName != "Test Show" {
		t.Errorf("Title: OriginalName = %q, нужно «Test Show»", details.OriginalName)
	}
	if details.Year != 2025 {
		t.Errorf("Title: Year = %d, нужно 2025", details.Year)
	}
	if len(details.Countries) != 1 || details.Countries[0] != "США" {
		t.Errorf("Title: Countries = %v, нужно [США]", details.Countries)
	}
	if len(details.Genres) != 2 ||
		details.Genres[0].ID != 1 || details.Genres[0].Name != "Боевики" ||
		details.Genres[1].ID != 2 || details.Genres[1].Name != "Драмы" {
		t.Errorf("Title: Genres = %+v, нужно [{1 Боевики} {2 Драмы}]", details.Genres)
	}
	if !strings.Contains(details.Overview, "«теста»") {
		t.Errorf("Title: Overview = %q, должно содержать «теста»", details.Overview)
	}
	if details.PosterPath != "https://serialy-novinki.vip/uploads/p.jpg" ||
		details.BackdropPath != details.PosterPath || details.PosterLarge != details.PosterPath {
		t.Errorf("Title: постеры = %q/%q/%q, нужен абсолютный URL во всех трёх",
			details.PosterPath, details.BackdropPath, details.PosterLarge)
	}
	if details.VoteAverage != 4.5 || details.VoteCount != 20 {
		t.Errorf("Title: рейтинг = %v при %d голосах, нужно 4.5 при 20", details.VoteAverage, details.VoteCount)
	}
	if !details.Adult {
		t.Error("Title: Adult = false, нужно true (возраст 18+)")
	}
	if details.Runtime != 45 {
		t.Errorf("Title: Runtime = %d, нужно 45", details.Runtime)
	}
	if details.Seasons != 2 || details.Episodes != 2 || details.AiredEpisodes != 2 {
		t.Errorf("Title: Seasons/Episodes/AiredEpisodes = %d/%d/%d, нужно 2/2/2",
			details.Seasons, details.Episodes, details.AiredEpisodes)
	}
	if len(details.SeasonList) != 2 {
		t.Errorf("Title: SeasonList = %+v, нужно 2 сезона", details.SeasonList)
	}
	if len(details.Cast) != 2 ||
		details.Cast[0].Name != "Иван Тестов" || details.Cast[0].Order != 0 ||
		details.Cast[1].Name != "Пётр Пример" || details.Cast[1].Order != 1 {
		t.Errorf("Title: Cast = %+v, нужно 2 актера с порядком 0 и 1", details.Cast)
	}
	if len(details.Translations) != 1 || details.Translations[0].Title != "RuDub" {
		t.Errorf("Title: Translations = %+v, нужен 1 перевод RuDub", details.Translations)
	}
	if details.Similar == nil || details.Recommendations == nil || details.WatchProviders == nil {
		t.Errorf("Title: Similar/Recommendations/WatchProviders = %v/%v/%v, нужны пустые не-nil срезы",
			details.Similar, details.Recommendations, details.WatchProviders)
	}
}

func TestProviderTitleNoPlayers(t *testing.T) {
	ctx := context.Background()
	p := newTitleProvider(t)

	if _, err := p.Title(ctx, "202"); err == nil {
		t.Fatal("Title без плееров: err = nil, нужна ошибка")
	}
}
