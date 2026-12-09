package app

import (
	"fmt"
	"testing"
	"time"

	"doramaw/internal/models"
)

func TestTranslationKind(t *testing.T) {
	cases := []struct {
		title, kind, want string
	}{
		{"Оригинал", "voice", "original"},
		{"Original", "voice", "original"},
		{"MikaSalidle", "voice", "voice"},
		{"Русские субтитры", "subtitles", "subtitles"},
		{"Автоперевод", "auto_subtitles", "auto_subtitles"},
	}
	for _, c := range cases {
		if got := translationKind(c.title, c.kind); got != c.want {
			t.Errorf("translationKind(%q, %q) = %q, want %q", c.title, c.kind, got, c.want)
		}
	}
}

func TestKindOrder(t *testing.T) {
	want := []string{"original", "voice", "subtitles", "auto_subtitles"}
	last := -1
	for _, kind := range want {
		if n := kindOrder(kind); n <= last {
			t.Fatalf("kindOrder(%q)=%d, expected after %d", kind, n, last)
		} else {
			last = n
		}
	}
}

// The overview cache drops expired entries and stays within the size limit.
func TestOverviewCacheBounded(t *testing.T) {
	e := &EpisodeService{ovCache: map[string]overviewEntry{}}
	old := time.Now().Add(-2 * overviewTTL)
	e.ovCache["stale"] = overviewEntry{at: old, data: &models.SeasonOverview{}}
	for i := 0; i < overviewSize+10; i++ {
		key := fmt.Sprintf("t%d:1", i)
		if got := e.cacheOverview(key, &models.SeasonOverview{Season: 1}); got == nil || got.Season != 1 {
			t.Fatalf("cacheOverview(%s) = %v", key, got)
		}
		if _, ok := e.ovCache[key]; !ok {
			t.Fatalf("свежая запись %s вытеснена", key)
		}
	}
	if _, ok := e.ovCache["stale"]; ok {
		t.Error("протухшая запись не удалена")
	}
	if len(e.ovCache) > overviewSize {
		t.Errorf("в кэше %d записей, лимит %d", len(e.ovCache), overviewSize)
	}
}
