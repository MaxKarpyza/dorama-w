package library

import "testing"

// TestParseFilenameBoundaries guards against false positives where a letter
// follows an episode-like number (for example "E2E" or "1x02part").
func TestParseFilenameBoundaries(t *testing.T) {
	cases := []struct {
		name    string
		title   string
		season  int
		episode int
	}{
		{"E2E aes.mp4", "E2E aes", 0, 0},
		{"E2E.mp4", "E2E", 0, 0},
		{"Show E02.mkv", "Show", 1, 2},
		{"Show.EP12.1080p.mkv", "Show", 1, 12},
		{"Show 1x02.mkv", "Show", 1, 2},
		{"Show.1x02part2.mkv", "Show 1x02part2", 0, 0},
		{"Дорама.2023.S01E05.1080p.WEB-DL.mkv", "Дорама", 1, 5},
		{"Серия 7.mkv", "", 1, 7},
		{"Дорама Серия 7.mkv", "Дорама", 1, 7},
		{"Дорама S02 - Серия 7.mkv", "Дорама", 2, 7},
		{"Дорама S02 1080p.mkv", "Дорама S02", 0, 0},
	}
	for _, tc := range cases {
		got := ParseFilename(tc.name)
		if got.Title != tc.title || got.Season != tc.season || got.Episode != tc.episode {
			t.Errorf("%q => %+v, want title=%q s=%d e=%d", tc.name, got, tc.title, tc.season, tc.episode)
		}
	}
}
