package library

import "testing"

func TestParseFilename(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		season  int
		episode int
		year    int
	}{
		{"Дорама.2023.S01E05.1080p.WEB-DL.mkv", "Дорама", 1, 5, 2023},
		{"Дорама s1e2 (2021) [1080p].mkv", "Дорама", 1, 2, 2021},
		{"Дорама.1x02.WEBRip.720p.mp4", "Дорама", 1, 2, 0},
		{"Моя.Дорама.EP02.avi", "Моя Дорама", 0, 2, 0},
		{"Моя дорама E2.mkv", "Моя дорама", 0, 2, 0},
		{"Сериал.Серия 2.mkv", "Сериал", 0, 2, 0},
		{"Сериал.Серия 02.2022.mkv", "Сериал", 0, 2, 2022},
		{"Сериал.выпуск 2.webm", "Сериал", 0, 2, 0},
		{"Дорама.2023.mkv", "Дорама", 0, 0, 2023},
		{"Дорама (2020).mp4", "Дорама", 0, 0, 2020},
		{"Дорама.mkv", "Дорама", 0, 0, 0},
		{"Дорама.1080p.WEB-DL.Rus.m4v", "Дорама", 0, 0, 0},
		{"Моя_дорама_S03E12_2160p.mov", "Моя дорама", 3, 12, 0},
		{"[Rus] Дорама 2024 S02E07.ts", "Дорама", 2, 7, 2024},
		{"The.Office.S01E01.mkv", "The Office", 1, 1, 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseFilename(tt.name)
			if got.Title != tt.title {
				t.Errorf("Title = %q, want %q", got.Title, tt.title)
			}
			if got.Season != tt.season {
				t.Errorf("Season = %d, want %d", got.Season, tt.season)
			}
			if got.Episode != tt.episode {
				t.Errorf("Episode = %d, want %d", got.Episode, tt.episode)
			}
			if got.Year != tt.year {
				t.Errorf("Year = %d, want %d", got.Year, tt.year)
			}
		})
	}
}

func TestParseFilenameFullPath(t *testing.T) {
	got := ParseFilename(`C:\media\Дорама.2023.S01E05.1080p.WEB-DL.mkv`)
	if got.Title != "Дорама" || got.Season != 1 || got.Episode != 5 || got.Year != 2023 {
		t.Fatalf("unexpected parse: %+v", got)
	}
}
