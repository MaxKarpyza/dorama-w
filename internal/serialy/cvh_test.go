package serialy

import (
	"fmt"
	"strings"
	"testing"
)

// cvhPlaylistExample — пример ответа плеера CDNVideoHub (сокращённый).
const cvhPlaylistExample = `{
	"titleName": "Йеллоустоун: Маршалы",
	"isSerial": true,
	"items": [
		{"cvhId": "019cdcd1-a746-7aa7-8542-10d30a1b1043", "vkId": "13102378801868", "voiceStudio": "RuDub", "voiceType": "Дубляж", "season": 1, "episode": 1},
		{"cvhId": "019cb1dd-870d-7862-84de-2ce10434da43", "vkId": "12105172474474", "voiceStudio": "Неофициальный", "voiceType": "Дубляж", "season": 1, "episode": 1},
		{"cvhId": "019cb1dd-0000-0000-0000-000000000000", "vkId": "12105172474499", "voiceStudio": "Субтитры", "voiceType": "Субтитры", "season": 2, "episode": 3}
	]
}`

func TestParseCDNVideoHub(t *testing.T) {
	titleName, items, err := ParseCDNVideoHub([]byte(cvhPlaylistExample))
	if err != nil {
		t.Fatalf("ParseCDNVideoHub: %v", err)
	}
	if titleName != "Йеллоустоун: Маршалы" {
		t.Errorf("titleName = %q, want %q", titleName, "Йеллоустоун: Маршалы")
	}
	if len(items) != 3 {
		t.Fatalf("len(items) = %d, want 3", len(items))
	}
	first := items[0]
	if first.Season != 1 || first.Episode != 1 {
		t.Errorf("items[0]: season = %d, episode = %d, want 1 и 1", first.Season, first.Episode)
	}
	if first.Voice != "RuDub" {
		t.Errorf("items[0].Voice = %q, want %q", first.Voice, "RuDub")
	}
	if first.URL == "" || !strings.HasPrefix(first.URL, cvhVideoBase) || !strings.Contains(first.URL, first.VKID) {
		t.Errorf("items[0].URL = %q, want URL с vkId %q", first.URL, first.VKID)
	}
	if IsSubtitlesVoice(first.VoiceType, first.Voice) {
		t.Errorf("items[0]: дубляж определился как субтитры")
	}
	third := items[2]
	if !IsSubtitlesVoice(third.VoiceType, third.Voice) {
		t.Errorf("items[2]: IsSubtitlesVoice(%q, %q) = false, want true", third.VoiceType, third.Voice)
	}
}

func TestParseCDNVideoHubSkipsItemWithoutVkID(t *testing.T) {
	data := []byte(`{"titleName":"Тест","items":[
		{"vkId": "", "voiceStudio": "Пустой"},
		{"voiceStudio": "Без vkId"},
		{"vkId": "12105172474474", "voiceStudio": "RuDub"}
	]}`)
	titleName, items, err := ParseCDNVideoHub(data)
	if err != nil {
		t.Fatalf("ParseCDNVideoHub: %v", err)
	}
	if titleName != "Тест" {
		t.Errorf("titleName = %q, want %q", titleName, "Тест")
	}
	if len(items) != 1 {
		t.Fatalf("len(items) = %d, want 1", len(items))
	}
	if items[0].VKID != "12105172474474" {
		t.Errorf("items[0].VKID = %q, want %q", items[0].VKID, "12105172474474")
	}
}

func TestParseCDNVideoHubBrokenJSON(t *testing.T) {
	titleName, items, err := ParseCDNVideoHub([]byte(`{"titleName": "Тест"`))
	if err == nil {
		t.Fatal("err = nil, want ошибка разбора")
	}
	if !strings.HasPrefix(err.Error(), "cdnvideohub: ") {
		t.Errorf("err = %q, want ошибка с префиксом %q", err.Error(), "cdnvideohub: ")
	}
	if titleName != "" {
		t.Errorf("titleName = %q, want пустую строку", titleName)
	}
	if len(items) != 0 {
		t.Errorf("len(items) = %d, want 0", len(items))
	}
}

func TestParseCDNVideoHubTitleSuffix(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"сериал", "Умница (сериал 2021 – …)", "Умница"},
		{"фильм", "Клин (фильм 2020)", "Клин"},
		{"без хвоста", "Йеллоустоун: Маршалы", "Йеллоустоун: Маршалы"},
	}
	for _, tt := range tests {
		titleName, _, err := ParseCDNVideoHub([]byte(fmt.Sprintf(`{"titleName":%q}`, tt.in)))
		if err != nil {
			t.Fatalf("%s: ParseCDNVideoHub: %v", tt.name, err)
		}
		if titleName != tt.want {
			t.Errorf("%s: titleName = %q, want %q", tt.name, titleName, tt.want)
		}
	}
}
