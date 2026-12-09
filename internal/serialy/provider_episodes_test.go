package serialy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Страница тайтла с двумя плеерами: cvh и alloha.
const episodesPage = `<html><body>
<h1>Тестовый сериал (2026)</h1>
<video-player data-title-id="77" data-publisher-id="9" data-aggregator="kp"></video-player>
<iframe data-src="/alloha/?token_movie=aa&amp;token=bb"></iframe>
</body></html>`

// Страница тайтла без плееров.
const episodesEmptyPage = `<html><body><h1>Тест без плееров</h1></body></html>`

// Плейлист CDNVideoHub: S1E1 в двух озвучках, S1E2 и S2E1 в одной.
const episodesCVHPlaylist = `{
"titleName": "Тестовый сериал (сериал 2026)",
"items": [
	{"vkId":"1","voiceStudio":"RuDub","name":"RuDub","voiceType":"voice","season":1,"episode":1},
	{"vkId":"2","voiceStudio":"Субтитры","name":"Субтитры","voiceType":"voice","season":1,"episode":1},
	{"vkId":"3","voiceStudio":"RuDub","name":"RuDub","voiceType":"voice","season":1,"episode":2},
	{"vkId":"4","voiceStudio":"RuDub","name":"RuDub","voiceType":"voice","season":2,"episode":1}
]
}`

// Страница плеера Alloha: каталог двух версий S1E1 — LostFilm и RuDub
// (RuDub нужен, чтобы у перевода были источники обоих плееров).
const episodesAllohaPage = `<html><body><script>
const fileList = JSON.parse('{"all":{"1":{"1":{"t5":{"id":500,"id_translation":5,"translation":"LostFilm","quality":"WEB-DL","seasons":1,"episode":1},"t6":{"id":600,"id_translation":6,"translation":"RuDub","quality":"WEB-DL","seasons":1,"episode":1}}}}}');
</script></body></html>`

// newEpisodesProvider поднимает сервер со страницей тайтла и API плееров
// и возвращает провайдер на нём. Базу CVH переопределяем на сервер теста.
func newEpisodesProvider(t *testing.T) *Provider {
	t.Helper()
	oldBase := cvhAPIBase
	t.Cleanup(func() { cvhAPIBase = oldBase })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/101-.html":
			io.WriteString(w, episodesPage)
		case "/202-.html":
			io.WriteString(w, episodesEmptyPage)
		case "/api/playlist":
			io.WriteString(w, episodesCVHPlaylist)
		case "/alloha/":
			io.WriteString(w, episodesAllohaPage)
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

func TestProviderEpisodes(t *testing.T) {
	ctx := context.Background()
	p := newEpisodesProvider(t)

	seasons, err := p.Seasons(ctx, "101")
	if err != nil {
		t.Fatalf("Seasons: %v", err)
	}
	if len(seasons) != 2 {
		t.Fatalf("Seasons: получено %d сезонов, нужно 2", len(seasons))
	}
	if seasons[0].Season != 1 || seasons[0].Name != "Сезон 1" || seasons[0].EpisodeCount != 2 {
		t.Errorf("Seasons[0] = %+v, нужно {1 «Сезон 1» 2}", seasons[0])
	}
	if seasons[1].Season != 2 || seasons[1].Name != "Сезон 2" || seasons[1].EpisodeCount != 1 {
		t.Errorf("Seasons[1] = %+v, нужно {2 «Сезон 2» 1}", seasons[1])
	}

	season, err := p.Season(ctx, "101", 1)
	if err != nil {
		t.Fatalf("Season(1): %v", err)
	}
	if len(season.Episodes) != 2 {
		t.Fatalf("Season(1): получено %d серий, нужно 2", len(season.Episodes))
	}
	e1, e2 := season.Episodes[0], season.Episodes[1]
	if e1.ID != "10001" || e1.Season != 1 || e1.Number != 1 || e1.Name != "Серия 1" {
		t.Errorf("Серия 1 = %+v, нужно {ID 10001, сезон 1, номер 1, «Серия 1»}", e1)
	}
	if len(e1.Types) != 2 || e1.Types[0] != "voice" || e1.Types[1] != "subtitles" {
		t.Errorf("Серия 1: Types = %v, нужно [voice subtitles]", e1.Types)
	}
	if e2.ID != "10002" || e2.Number != 2 || len(e2.Types) != 1 || e2.Types[0] != "voice" {
		t.Errorf("Серия 2 = %+v, нужно {ID 10002, номер 2, Types [voice]}", e2)
	}

	all, err := p.Season(ctx, "101", 0)
	if err != nil {
		t.Fatalf("Season(0): %v", err)
	}
	if all.Season != 1 || len(all.Episodes) != 3 {
		t.Errorf("Season(0) = %+v, нужно все 3 серии от сезона 1", all)
	}
	empty, err := p.Season(ctx, "101", 5)
	if err != nil {
		t.Fatalf("Season(5): %v", err)
	}
	if empty.Episodes == nil || len(empty.Episodes) != 0 {
		t.Errorf("Season(5): Episodes = %+v, нужен пустой не-nil срез", empty.Episodes)
	}

	tr, err := p.EpisodeTranslationsAt(ctx, "101", 1, 1)
	if err != nil {
		t.Fatalf("EpisodeTranslationsAt: %v", err)
	}
	if len(tr) != 3 {
		t.Fatalf("EpisodeTranslationsAt: получено %d переводов, нужно 3 (RuDub, Субтитры, LostFilm)", len(tr))
	}
	byTitle := make(map[string]int, len(tr))
	for i, x := range tr {
		byTitle[x.Title] = i
	}
	lost, ok := byTitle["LostFilm"]
	if !ok {
		t.Fatalf("EpisodeTranslationsAt: LostFilm отсутствует в %+v", tr)
	}
	if len(tr[lost].Sources) != 1 {
		t.Errorf("LostFilm: источников %d, нужно 1", len(tr[lost].Sources))
	} else {
		s := tr[lost].Sources[0]
		if s.SourceID != 2 || s.SourceName != "Alloha" || s.EpisodeID != 500 || s.LinkID != 5 || !s.Downloadable {
			t.Errorf("LostFilm: источник = %+v, нужно {SourceID 2, Alloha, EpisodeID 500, LinkID 5}", s)
		}
	}
	rudub, ok := byTitle["RuDub"]
	if !ok {
		t.Fatalf("EpisodeTranslationsAt: RuDub отсутствует в %+v", tr)
	}
	if len(tr[rudub].Sources) != 2 || tr[rudub].Sources[0].SourceID != 1 || tr[rudub].Sources[1].SourceID != 2 {
		t.Errorf("RuDub: источники = %+v, нужно SourceID 1 (cvh) и 2 (alloha)", tr[rudub].Sources)
	}
	if tr[rudub].Type != "voice" {
		t.Errorf("RuDub: Type = %q, нужно %q", tr[rudub].Type, "voice")
	}
	subs, ok := byTitle["Субтитры"]
	if !ok {
		t.Fatalf("EpisodeTranslationsAt: Субтитры отсутствуют в %+v", tr)
	}
	if tr[subs].Type != "subtitles" || len(tr[subs].Sources) != 1 || tr[subs].Sources[0].SourceID != 1 {
		t.Errorf("Субтитры = %+v, нужно тип subtitles и один источник cvh", tr[subs])
	}

	tracks, err := p.Tracks(ctx, "101")
	if err != nil {
		t.Fatalf("Tracks: %v", err)
	}
	if len(tracks) != 3 {
		t.Fatalf("Tracks: получено %d переводов, нужно 3", len(tracks))
	}
	trackByID := make(map[int]struct {
		title string
		kind  string
	}, len(tracks))
	for _, x := range tracks {
		trackByID[x.ID] = struct {
			title string
			kind  string
		}{x.Title, x.Type}
	}
	for id, want := range map[int]struct {
		title string
		kind  string
	}{
		1: {"LostFilm", "voice"},
		2: {"RuDub", "voice"},
		3: {"Субтитры", "subtitles"},
	} {
		got, ok := trackByID[id]
		if !ok || got.title != want.title || got.kind != want.kind {
			t.Errorf("Tracks: перевод %d = %+v, нужно %q %q", id, got, want.title, want.kind)
		}
	}

	release, err := p.ReleaseSources(ctx, "101")
	if err != nil || len(release) != 0 {
		t.Errorf("ReleaseSources = (%+v, %v), нужны пустой срез и nil", release, err)
	}
}

func TestProviderSeasonsNoPlayers(t *testing.T) {
	ctx := context.Background()
	p := newEpisodesProvider(t)

	_, err := p.Seasons(ctx, "202")
	if err == nil {
		t.Fatal("Seasons без плееров: err = nil, нужна ошибка")
	}
}
