package resolve

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func ins(id int, action string, extra map[string]any) instruction {
	i := instruction{ID: id, Action: action, Executor: "client"}
	if extra == nil {
		return i
	}
	switch action {
	case "request":
		i.URL = extra["url"].(string)
		if h, ok := extra["headers"].(map[string]any); ok {
			i.Headers = h
		}
		i.SaveAs = extra["save_as"].(string)
	case "regex":
		i.From = extra["from"].(string)
		i.Pattern = extra["pattern"].(string)
		i.SaveAs = extra["save_as"].(string)
		i.Mode = "all"
		if v, ok := extra["mode"].(string); ok {
			i.Mode = v
		}
	case "transform":
		i.Type = extra["type"].(string)
		i.Input = extra["input"].(string)
		i.Output = extra["output"].(string)
		if m, ok := extra["map"].(map[string]any); ok {
			i.Map = m
		}
		if q, ok := extra["max_quality"].(int); ok {
			i.MaxQuality = q
		}
	case "headers":
		i.Headers = extra["headers"].(map[string]any)
	case "return":
		i.Vars = []string{"result"}
	}
	return i
}

func TestExecuteScenario(t *testing.T) {
	var pageURL, playURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page":
			if r.Header.Get("Referer") != "https://site.example/" {
				t.Errorf("нет Referer у запроса страницы")
			}
			w.Write([]byte(`<script>var cfg={"hls":"` + playURL + `"};</script>`))
		default:
			if r.URL.Path == "/master.m3u8" {
				w.Write([]byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=1920x1080\n/1080/index.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=1,RESOLUTION=1280x720\n/720/index.m3u8\n"))
				return
			}
			w.Write([]byte("x"))
		}
	}))
	defer srv.Close()
	pageURL = srv.URL + "/page"
	playURL = srv.URL + "/master.m3u8"

	scenario := []instruction{
		ins(1, "request", map[string]any{"url": pageURL, "save_as": "html", "headers": map[string]any{"Referer": "https://site.example/"}}),
		ins(2, "regex", map[string]any{"from": "html", "mode": "first", "pattern": `"hls":"([^"]+)"`, "save_as": "hls_url"}),
		ins(3, "request", map[string]any{"url": "$hls_url", "save_as": "master"}),
		ins(4, "regex", map[string]any{"from": "master", "pattern": `#EXT-X-STREAM-INF[^\n]*\n(\/(\d{3,4})\/index\.m3u8)`, "save_as": "raw"}),
		ins(5, "transform", map[string]any{"type": "videos", "input": "raw", "output": "videos", "map": map[string]any{"quality": float64(2), "url": float64(1)}}),
		ins(6, "transform", map[string]any{"type": "flat_media", "input": "videos", "output": "result"}),
		ins(7, "headers", map[string]any{"headers": map[string]any{"Referer": "${iframe}", "User-Agent": "test"}}),
		ins(8, "return", nil),
	}

	r := New(nil, &http.Client{Timeout: 10 * time.Second})
	media, err := r.Execute(context.Background(), Request{URL: srv.URL + "/page"}, "", scenario)
	if err != nil {
		t.Fatal(err)
	}
	if len(media) != 2 {
		t.Fatalf("ссылок %d, ожидалось 2", len(media))
	}
	if media[0].Quality != 1080 || media[1].Quality != 720 {
		t.Fatalf("качества %d/%d", media[0].Quality, media[1].Quality)
	}
	if media[0].URL != srv.URL+"/1080/index.m3u8" {
		t.Fatalf("относительная ссылка не разрешена: %s", media[0].URL)
	}
	if media[0].Kind != "hls" {
		t.Fatalf("тип %s", media[0].Kind)
	}
	if media[0].Headers["User-Agent"] != "test" {
		t.Fatalf("заголовки не перенесены")
	}
}

func TestUnescapeJSON(t *testing.T) {
	in := `https://vd1.okcdn.ru/?expires=1\u0026srcIp=2\u0026sig=x-y_z`
	want := "https://vd1.okcdn.ru/?expires=1&srcIp=2&sig=x-y_z"
	if got := unescapeJSONString(in); got != want {
		t.Fatalf("got %q", got)
	}
	if got := unescapeJSONString(`\/playlist\/a.txt`); got != "/playlist/a.txt" {
		t.Fatalf("slashes: %q", got)
	}
}
