package serialy

import (
	"encoding/base64"
	"strings"
	"testing"
)

// obrutPageExample — фрагмент страницы плеера Obrut: конфиг с мусором «//…=».
const obrutPageExample = `<html>
<script>
  new Player("JeyJsYW5nIjogInJ1IiwgInRpdGxlIj//oB1=ogItCd0LXQstC40LTQuNC80YvQuSDQs9C10YDQvtC5IiwgImZp//zZ9=bGUiOiBbeyJ0aXRsZSI6ICLQodC10LfQvtC9IDEiLCAiZm9sZGVyIjogW3sidGl0bGUiOiAiMSDRgdC10YDQuNGPIiwgImZvbGRlciI6IFt7InRpdGxlIjogIihSVSkgQW5pRHViIiwgImZpbGUiOiAiWzEwODBwXWh0dHBzOi8vb2JydXQuZXhhbXBsZS9obHMvYWExMS8xMDgwLm0zdTgsWzcyMHBdaHR0cHM6Ly9vYnJ1dC5leGFtcGxlL2hscy9hYTExLzcyMC5tM3U4In0sIHsidGl0bGUiOiAiKEVOKSBTdHVkaW8gWCB8INCU0YPQsdC70Y/QtiIsICJmaWxlIjogIls3MjBwXWh0dHBzOi8vb2JydXQuZXhhbXBsZS9obHMvYmIyMi83MjAubTN1OCJ9XX0sIHsidGl0bGUiOiAiMiDRgdC10YDQuNGPIiwgImZvbGRlciI6IFt7InRpdGxlIjogIihSVSkgQW5pRHViIiwgImZpbGUiOiAiW0F1dG9daHR0cHM6Ly9vYnJ1dC5leGFtcGxlL2hscy9jYzMzL2F1dG8ubTN1OCJ9XX1dfV19");
</script>
</html>`

func TestParseObrutPage(t *testing.T) {
	items, err := ParseObrutPage([]byte(obrutPageExample))
	if err != nil {
		t.Fatalf("ParseObrutPage: %v", err)
	}
	want := []ObrutItem{
		{Season: 1, Episode: 1, Voice: "AniDub", URL: "https://obrut.example/hls/aa11/1080.m3u8"},
		{Season: 1, Episode: 1, Voice: "Дубляж", URL: "https://obrut.example/hls/bb22/720.m3u8"},
		{Season: 1, Episode: 2, Voice: "AniDub", URL: "https://obrut.example/hls/cc33/auto.m3u8"},
	}
	if len(items) != len(want) {
		t.Fatalf("len(items) = %d, want %d:\n%+v", len(items), len(want), items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("items[%d] = %+v, want %+v", i, items[i], want[i])
		}
	}
}

func TestParseObrutPageNoPlayer(t *testing.T) {
	items, err := ParseObrutPage([]byte(`<html><body>страница без плеера</body></html>`))
	if err == nil {
		t.Fatal("err = nil, want ошибку")
	}
	if err.Error() != "obrut: конфиг не найден" {
		t.Errorf("err = %q, want %q", err.Error(), "obrut: конфиг не найден")
	}
	if items != nil {
		t.Errorf("items = %+v, want nil", items)
	}
}

func TestParseObrutPageBrokenBase64(t *testing.T) {
	items, err := ParseObrutPage([]byte(`<script>new Player("AAAA!!!!");</script>`))
	if err == nil {
		t.Fatal("err = nil, want ошибку")
	}
	if !strings.HasPrefix(err.Error(), "obrut: ") {
		t.Errorf("err = %q, want ошибку с префиксом %q", err.Error(), "obrut: ")
	}
	if items != nil {
		t.Errorf("items = %+v, want nil", items)
	}
}

// obrutSyntheticPage — страница с плеером и конфигом из JSON (base64 без мусора,
// первый символ «X» отбрасывается парсером).
func obrutSyntheticPage(cfgJSON string) []byte {
	return []byte(`<script>new Player("X` + base64.StdEncoding.EncodeToString([]byte(cfgJSON)) + `");</script>`)
}

func TestParseObrutPageQualityAndDedupe(t *testing.T) {
	cfg := `{"lang": "ru", "file": [{"title": "1 сезон", "folder": [{"title": "1 серия", "folder": [
	{"title": "(RU) AniDub", "file": "[720p]https://x/a/720.m3u8,[1080p]https://x/a/1080.m3u8"},
	{"title": "(RU) AniDub", "file": "[1080p]https://x/a/1080.m3u8"},
	{"title": "Без дорожки", "file": ""},
	{"title": "(EN) Studio | Дубляж", "file": "[HDR]https://x/b/hdr.m3u8,[480p]https://x/b/480.m3u8"},
	{"title": "Разное", "file": "[HDR]https://x/c/hdr.m3u8,[SD]https://x/c/sd.m3u8"}
]}]}]}`
	items, err := ParseObrutPage(obrutSyntheticPage(cfg))
	if err != nil {
		t.Fatalf("ParseObrutPage: %v", err)
	}
	want := []ObrutItem{
		{Season: 1, Episode: 1, Voice: "AniDub", URL: "https://x/a/1080.m3u8"},
		{Season: 1, Episode: 1, Voice: "Дубляж", URL: "https://x/b/480.m3u8"},
		{Season: 1, Episode: 1, Voice: "Разное", URL: "https://x/c/hdr.m3u8"},
	}
	if len(items) != len(want) {
		t.Fatalf("len(items) = %d, want %d:\n%+v", len(items), len(want), items)
	}
	for i := range want {
		if items[i] != want[i] {
			t.Errorf("items[%d] = %+v, want %+v", i, items[i], want[i])
		}
	}
}
