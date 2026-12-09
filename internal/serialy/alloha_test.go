package serialy

import (
	"reflect"
	"strings"
	"testing"
)

// allohaPlayerPage — страница плеера Alloha с блоком fileList (пример из задания,
// обычные JSON-кавычки).
const allohaPlayerPage = `<html><body><script>
const fileList = JSON.parse('{"type":"serial","active":{"id":1594924,"id_file":"1593934","translation":"LostFilm"},"all":{"1":{"1":{"t34":{"id":1594924,"id_file":"1593934","id_translation":34,"translation":"LostFilm","quality":"WEB-DL","seasons":1,"episode":1},"t85":{"id":1593934,"id_translation":85,"translation":"HDrezka Studio","quality":"WEB-DL","seasons":1,"episode":1}}}},"translationList":{"34":"LostFilm"}}')
</script></body></html>`

func TestParseAllohaPage(t *testing.T) {
	items, err := ParseAllohaPage([]byte(allohaPlayerPage))
	if err != nil {
		t.Fatalf("ParseAllohaPage: %v", err)
	}
	want := []AllohaItem{
		{FileID: "1594924", VoiceTag: "34", Translation: "LostFilm", Quality: "WEB-DL", Season: 1, Episode: 1},
		{FileID: "1593934", VoiceTag: "85", Translation: "HDrezka Studio", Quality: "WEB-DL", Season: 1, Episode: 1},
	}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
}

// allohaConfigPage — фолбэк-имя config и экранирование JS-строки:
// translation = It's \ done (в исходнике \' и \\), season вместо seasons.
const allohaConfigPage = `<script>var config = JSON.parse('{"type":"serial","all":{"1":{"1":{"t7":{"id":100,"id_translation":7,"translation":"It\'s \\\\ done","quality":"SATRip","season":2,"episode":3}}}}}')</script>`

func TestParseAllohaPageConfigEscaped(t *testing.T) {
	items, err := ParseAllohaPage([]byte(allohaConfigPage))
	if err != nil {
		t.Fatalf("ParseAllohaPage: %v", err)
	}
	want := []AllohaItem{
		{FileID: "100", VoiceTag: "7", Translation: "It's \\ done", Quality: "SATRip", Season: 2, Episode: 3},
	}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
}

// allohaNestedPage — вложенность 3 уровня, массивы, дубликаты, узлы без полей;
// ключевое слово опущено.
const allohaNestedPage = `<script>
fileList = JSON.parse('{"info":{"id":99,"id_file":"x"},"deep":{"a":{"b":{"id":5,"id_translation":50,"translation":"Deep","season":7,"episode":9}}},"list":[{"id":1,"id_translation":10,"translation":"Dub","quality":"WEB-DL","seasons":1,"episode":1},{"id":1,"id_translation":10,"translation":"Dub dup","quality":"HDTV"},{"id":1,"id_translation":11,"translation":"Second","seasons":2},{"id":2,"translation":"No tag"},{"id_translation":31,"quality":"HDTV"}]}')
</script>`

func TestParseAllohaPageNestedAndDedup(t *testing.T) {
	items, err := ParseAllohaPage([]byte(allohaNestedPage))
	if err != nil {
		t.Fatalf("ParseAllohaPage: %v", err)
	}
	want := []AllohaItem{
		{FileID: "5", VoiceTag: "50", Translation: "Deep", Season: 7, Episode: 9},
		{FileID: "1", VoiceTag: "10", Translation: "Dub", Quality: "WEB-DL", Season: 1, Episode: 1},
		{FileID: "1", VoiceTag: "11", Translation: "Second", Season: 2},
	}
	if !reflect.DeepEqual(items, want) {
		t.Errorf("items = %+v, want %+v", items, want)
	}
}

func TestParseAllohaPageNotFound(t *testing.T) {
	page := []byte(`<html><body><script>var app = {"a":1};</script></body></html>`)
	items, err := ParseAllohaPage(page)
	if err == nil {
		t.Fatal("err = nil, want ошибку «каталог не найден»")
	}
	if err.Error() != "alloha: каталог не найден" {
		t.Errorf("err = %q, want %q", err.Error(), "alloha: каталог не найден")
	}
	if len(items) != 0 {
		t.Errorf("len(items) = %d, want 0", len(items))
	}
}

func TestParseAllohaPageBrokenJSON(t *testing.T) {
	page := []byte(`<script>const fileList = JSON.parse('{"type":"serial",,}')</script>`)
	items, err := ParseAllohaPage(page)
	if err == nil {
		t.Fatal("err = nil, want ошибку разбора")
	}
	if !strings.HasPrefix(err.Error(), "alloha: ") {
		t.Errorf("err = %q, want ошибку с префиксом %q", err.Error(), "alloha: ")
	}
	if len(items) != 0 {
		t.Errorf("len(items) = %d, want 0", len(items))
	}
}
