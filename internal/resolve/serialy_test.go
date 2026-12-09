package resolve

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestBorthHeaderGolden(t *testing.T) {
	cases := []struct{ seed, want string }{
		{"ABCD", "75dc871c68e3aec5d8ec32dc32908cd7ed19ce6b29a4f6a3c64c168be080a13c|CDBA"},
		{"b7f3a1c9e2d4", "633e57340a1f882a9673b13e848b5aa353149c38467a2bb238406fd6232c923d|1e3942cfda7b"},
		{"3f1a9c7e5b2d84a6c0e9f7b3d5a18c42", "e629bf97002dfa688f7b56f1102bd428f3c0e5e2255b43ff86a0afeab6e2c3bf|316a2c3940528efcc984df1757bdabae"},
	}
	for _, c := range cases {
		if got := borthHeader(c.seed); got != c.want {
			t.Errorf("borthHeader(%q) = %q, want %q", c.seed, got, c.want)
		}
	}
}

func TestSerialyPredicates(t *testing.T) {
	if !IsCdnVideoHub("https://plapi.cdnvideohub.com/api/v1/player/sv/video/1") {
		t.Errorf("IsCdnVideoHub(cvh) = false, want true")
	}
	if IsCdnVideoHub("https://cdnvideohub.com/api") {
		t.Errorf("IsCdnVideoHub(чужой хост) = true, want false")
	}
	if !IsAlloha("https://ollo-as.stloadi.live/?token_movie=a") {
		t.Errorf("IsAlloha(поддомен) = false, want true")
	}
	if !IsAlloha("https://stloadi.live/") {
		t.Errorf("IsAlloha(точный хост) = false, want true")
	}
	if IsAlloha("https://stloadi.live.evil.com/") {
		t.Errorf("IsAlloha(подмена хоста) = true, want false")
	}
	if !IsDirectMedia("https://cdn.example/a.m3u8?x=1") {
		t.Errorf("IsDirectMedia(m3u8) = false, want true")
	}
	if IsDirectMedia("https://cdn.example/page.html") {
		t.Errorf("IsDirectMedia(html) = true, want false")
	}
}

func TestAllohaSeed(t *testing.T) {
	if got := allohaSeed(`<meta name="viewporti" content="abc">`); got != "abc" {
		t.Errorf("seed = %q, want %q", got, "abc")
	}
	if got := allohaSeed(`<meta content='abc' name="viewporti">`); got != "abc" {
		t.Errorf("seed (другой порядок атрибутов) = %q, want %q", got, "abc")
	}
	if got := allohaSeed(`<html></html>`); got != "" {
		t.Errorf("seed без meta = %q, want empty", got)
	}
}

func TestResolveCdnVideoHub(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://serialy-novinki.vip/" {
			t.Errorf("Referer = %q", r.Header.Get("Referer"))
		}
		if r.Header.Get("Origin") != "https://serialy-novinki.vip" {
			t.Errorf("Origin = %q, want %q", r.Header.Get("Origin"), "https://serialy-novinki.vip")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"sources":{"hlsUrl":"https://cdn.example/a.m3u8"}}`)
	}))
	defer srv.Close()

	res := New(nil, &http.Client{Timeout: 10 * time.Second})
	res.allowPrivate = true
	media, err := res.resolveCdnVideoHub(context.Background(), Request{URL: srv.URL + "/api/v1/player/sv/video/1"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(media) != 1 {
		t.Fatalf("ссылок %d, ожидалась 1", len(media))
	}
	if media[0].URL != "https://cdn.example/a.m3u8" {
		t.Errorf("URL = %q", media[0].URL)
	}
	if media[0].Kind != "hls" {
		t.Errorf("kind = %q, want hls", media[0].Kind)
	}
	if _, ok := media[0].Headers["Origin"]; ok {
		t.Errorf("в заголовках сегмента есть Origin, CDN отвечает 400")
	}
}

func TestResolveCdnVideoHubRetries429(t *testing.T) {
	oldInterval, oldCooldown, oldAttempts := cvhInterval, cvhCooldown, cvhAttempts
	cvhInterval = time.Millisecond
	cvhCooldown = 5 * time.Millisecond
	cvhAttempts = 3
	t.Cleanup(func() { cvhInterval, cvhCooldown, cvhAttempts = oldInterval, oldCooldown, oldAttempts })

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("Origin") != "https://serialy-novinki.vip" {
			t.Errorf("Origin не передан")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"sources":{"hlsUrl":"https://cdn.example/a.m3u8"}}`)
	}))
	defer srv.Close()
	r := New(nil, srv.Client())
	r.allowPrivate = true
	media, err := r.resolveCdnVideoHub(context.Background(), Request{URL: srv.URL + "/video/1"}, "")
	if err != nil {
		t.Fatalf("ошибка: %v", err)
	}
	if len(media) != 1 || media[0].URL != "https://cdn.example/a.m3u8" {
		t.Fatalf("media=%v", media)
	}
	if calls != 2 {
		t.Fatalf("запросов %d, нужно 2", calls)
	}
}

func TestResolveAlloha(t *testing.T) {
	var method, borth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/player":
			io.WriteString(w, `<html><head><meta name="viewporti" content="seed123"></head><body></body></html>`)
		case "/bnsi/movies/500":
			method = r.Method
			borth = r.Header.Get("Borth")
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
			io.WriteString(w, `{"hlsSource":[{"quality":{"720":"https://cdn/720.m3u8 or https://cdn/alt.m3u8"}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	res := New(nil, &http.Client{Timeout: 10 * time.Second})
	res.allowPrivate = true
	media, err := res.resolveAlloha(context.Background(), Request{URL: srv.URL + "/player?token=abc", EpisodeID: 500}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(media) != 1 {
		t.Fatalf("ссылок %d, ожидалась 1", len(media))
	}
	if media[0].URL != "https://cdn/720.m3u8" {
		t.Errorf("URL = %q", media[0].URL)
	}
	if media[0].Quality != 720 {
		t.Errorf("quality = %d, want 720", media[0].Quality)
	}
	if media[0].Kind != "hls" {
		t.Errorf("kind = %q, want hls", media[0].Kind)
	}
	if method != http.MethodPost {
		t.Errorf("метод = %q, want POST", method)
	}
	if want := borthHeader("seed123"); borth != want {
		t.Errorf("Borth = %q, want %q", borth, want)
	}
	form, err := url.ParseQuery(body)
	if err != nil {
		t.Fatal(err)
	}
	if form.Get("token") != "abc" {
		t.Errorf("тело %q: token = %q, want abc", body, form.Get("token"))
	}
	if form.Get("av1") != "true" {
		t.Errorf("тело %q: av1 = %q, want true", body, form.Get("av1"))
	}
}
