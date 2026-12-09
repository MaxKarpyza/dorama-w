package resolve

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const nextEmbedPage = `<html><script>st: { seasons: [
{"season":1,"blocked":false,"episodes":[
 {"episode":"1","hls":"https://a/s1e1.m3u8","dash":""},
 {"episode":"2","hls":"","dash":"https://a/s1e2.mpd"},
 {"episode":"3","hls":"","dash":""}]},
{"season":2,"blocked":false,"episodes":[
 {"episode":"1","hls":"https://a/s2e1.m3u8","dash":""},
 {"episode":"2","hls":"https://a/s2e2.m3u8","dash":""}]}]},</script></html>`

func nextEmbedResolver(t *testing.T) (*Resolver, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(nextEmbedPage))
	}))
	t.Cleanup(srv.Close)
	r := New(nil, &http.Client{Timeout: 10 * time.Second})
	// Сервер теста живёт на 127.0.0.1 — для него запрет локальных адресов снят.
	r.allowPrivate = true
	return r, srv.URL + "/embed/123"
}

func TestNextEmbedExactEpisode(t *testing.T) {
	r, base := nextEmbedResolver(t)
	ctx := context.Background()
	for _, tc := range []struct{ query, want string }{
		{"?season=2&episode=1", "https://a/s2e1.m3u8"},
		{"?season=1&episode=2", "https://a/s1e2.mpd"},
	} {
		media, err := r.resolveNextEmbed(ctx, base+tc.query, "")
		if err != nil || len(media) != 1 || media[0].URL != tc.want {
			t.Fatalf("%s: %v %+v", tc.query, err, media)
		}
	}
}

// A missing episode must not fall back to episode 1.
func TestNextEmbedMissingEpisode(t *testing.T) {
	r, base := nextEmbedResolver(t)
	for _, query := range []string{"?season=1&episode=9", "?episode=3", "?season=3&episode=1"} {
		media, err := r.resolveNextEmbed(context.Background(), base+query, "")
		if !errors.Is(err, ErrNoSources) || len(media) != 0 {
			t.Fatalf("%s: err=%v media=%+v", query, err, media)
		}
	}
}

// Without an episode in the URL the whole page is returned, seasons included.
func TestNextEmbedNoEpisodeRequested(t *testing.T) {
	r, base := nextEmbedResolver(t)
	media, err := r.resolveNextEmbed(context.Background(), base+"?season=2", "")
	if err != nil || len(media) != 2 || media[0].URL != "https://a/s2e1.m3u8" {
		t.Fatalf("err=%v media=%+v", err, media)
	}
	media, err = r.resolveNextEmbed(context.Background(), base, "")
	if err != nil || len(media) != 4 {
		t.Fatalf("все сезоны: err=%v media=%+v", err, media)
	}
}

func TestSolvePoW(t *testing.T) {
	nonce, hash, err := solvePoW(context.Background(), "challenge", "0000")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("challenge" + strconv.Itoa(nonce)))
	if hex.EncodeToString(sum[:]) != hash || !strings.HasPrefix(hash, "0000") {
		t.Fatalf("nonce %d: %s", nonce, hash)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := solvePoW(ctx, "challenge", "ffffffff"); !errors.Is(err, context.Canceled) {
		t.Fatalf("отменённый контекст: %v", err)
	}
}

// A difficulty above the cap is refused before any hashing starts.
func TestAnubisDifficultyRefused(t *testing.T) {
	page := []byte(`<script id="anubis_challenge">{"challenge":{"id":"x","randomData":"r"},"rules":{"difficulty":7}}</script>`)
	err := (&Resolver{}).solveAnubis(context.Background(), nil, "https://rezka.ag", nil, page, "ua")
	if err == nil || !strings.Contains(err.Error(), "сложность") {
		t.Fatalf("err = %v", err)
	}
}

// A request built from a player page must not reach the machine's own network.
func TestRequestRefusesLocalTargets(t *testing.T) {
	r := New(nil, &http.Client{Timeout: 5 * time.Second})
	e := &executor{r: r, ctx: context.Background(), vars: map[string]any{"iframe": "https://player.example/"}}
	for _, target := range []string{
		"http://127.0.0.1:8080/admin", "http://localhost/x", "http://127.0.0.1.nip.io/x",
		"http://192.168.1.1/", "http://10.0.0.5/", "http://169.254.169.254/latest/meta-data",
		"http://[::1]/", "http://0.0.0.0/", "ftp://8.8.8.8/x", "http://localhost./x",
	} {
		if adramaAllowed := e.request(instruction{URL: target, SaveAs: "out"}); adramaAllowed == nil {
			t.Errorf("запрос на %s выполнен", target)
		}
	}
	// Относительный адрес от базовой страницы плеера — как обычно в сценариях:
	// проверку проходит, доходит до сети (хост в .invalid не существует).
	e.base = "http://player.invalid/step1"
	if err := e.request(instruction{URL: "/step2", SaveAs: "out"}); err == nil || strings.Contains(err.Error(), "локальный адрес") {
		t.Fatalf("публичный адрес не дошёл до сети: %v", err)
	}
}

// Page URLs of known sources come from untrusted data too: every resolver
// refuses a local address before any request is made.
func TestSourcePagesRefuseLocalTargets(t *testing.T) {
	r := New(nil, &http.Client{Timeout: 5 * time.Second})
	ctx := context.Background()
	targets := []string{"http://127.0.0.1/x", "http://localhost/x", "http://10.0.0.5/x"}
	check := func(name string, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "локальный адрес") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, target := range targets {
		_, err := r.resolveKodik(ctx, target, "", "")
		check("kodik", err)
		_, err = r.resolveVK(ctx, target, "", "")
		check("vk", err)
		_, err = r.resolveNextEmbed(ctx, target, "")
		check("nextembed", err)
		_, err = r.resolveRezka(ctx, target, "")
		check("rezka", err)
	}
}

// A page body is not re-sent to the API unless the server instruction reads it.
func TestStepVarsSkipsUnreferencedBodies(t *testing.T) {
	body := strings.Repeat("x", serverVarLimit+1)
	e := &executor{vars: map[string]any{"iframe": "https://player.example/", "html": body, "small": "ok", "hls_url": "https://cdn/x.m3u8"}}
	vars := e.stepVars(instruction{ID: 1, Action: "regex", From: "html"})
	if _, ok := vars["html"]; !ok {
		t.Fatal("тело страницы не отправлено инструкции, которая его читает")
	}
	if vars["small"] != "ok" || vars["hls_url"] != "https://cdn/x.m3u8" {
		t.Fatalf("маленькие переменные потеряны: %v", vars)
	}
	vars = e.stepVars(instruction{ID: 2, Action: "request", URL: "${hls_url}"})
	if _, ok := vars["html"]; ok {
		t.Fatal("тело страницы отправлено инструкции, которая его не читает")
	}
	if vars["hls_url"] != "https://cdn/x.m3u8" {
		t.Fatalf("переменная из URL потеряна: %v", vars)
	}
	if _, ok := vars["iframe"]; !ok {
		t.Fatal("iframe не отправлен")
	}
}

func TestUnescapeSurrogatePairs(t *testing.T) {
	if got := unescapeJSONString(`\ud83d\ude00`); got != "\U0001F600" {
		t.Fatalf("пара: %q", got)
	}
	// Одиночная половина не склеивается с чем попало.
	if got := unescapeJSONString(`a\ud83db`); got != "a\uFFFDb" {
		t.Fatalf("старшая половина: %q", got)
	}
	if got := unescapeJSONString(`\ude00`); got != "\uFFFD" {
		t.Fatalf("младшая половина: %q", got)
	}
	if got := unescapeJSONString(`x\u0041y`); got != "xAy" {
		t.Fatalf("bmp: %q", got)
	}
}
