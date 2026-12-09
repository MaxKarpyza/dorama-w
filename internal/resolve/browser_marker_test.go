package resolve

import "testing"

func TestBrowserMarkerRoundTrip(t *testing.T) {
	page := "https://serialy-novinki.vip/4458-.html"
	player := "https://ollo-as.stravers.live/?a=1"
	marker := BrowserMarker(page, player, 1, 3)
	gotPage, gotPlayer, season, episode, ok := ParseBrowserMarker(marker)
	if !ok {
		t.Fatalf("маркер не распознан: %s", marker)
	}
	if gotPage != page || gotPlayer != player || season != 1 || episode != 3 {
		t.Fatalf("round-trip: page=%q player=%q season=%d episode=%d", gotPage, gotPlayer, season, episode)
	}
}

func TestParseBrowserMarkerPlainURL(t *testing.T) {
	if _, _, _, _, ok := ParseBrowserMarker("https://example.com/master.m3u8"); ok {
		t.Fatal("обычная ссылка распознана как маркер")
	}
}

func TestParseBrowserMarkerBroken(t *testing.T) {
	if _, _, _, _, ok := ParseBrowserMarker("browser://" + "aGk"); ok {
		t.Fatal("битый маркер (не 4 части) распознан")
	}
}
