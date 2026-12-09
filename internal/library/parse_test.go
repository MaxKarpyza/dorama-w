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
		// Канонические имена загрузок: сезон первого не пишется, сезон
		// второй и дальше — «S02 - Серия».
		{"Истина в костях, любовь в наших сердцах - Серия 14.mp4", "Истина в костях любовь в наших сердцах", 1, 14, 0},
		{"Путешествие к твоему убийству 2 - S02 - Серия 01.mp4", "Путешествие к твоему убийству 2", 2, 1, 0},
		{"Я, гангстер, стал старшеклассником (2024) - Серия 01 [озвучка-Дубляж-fe80fdfb1e].mp4", "Я гангстер стал старшеклассником", 1, 1, 2024},
		{"Моя.Дорама.EP02.avi", "Моя Дорама", 1, 2, 0},
		{"Моя дорама E2.mkv", "Моя дорама", 1, 2, 0},
		{"Сериал.Серия 2.mkv", "Сериал", 1, 2, 0},
		{"Сериал.Серия 02.2022.mkv", "Сериал", 1, 2, 2022},
		{"Сериал.выпуск 2.webm", "Сериал", 1, 2, 0},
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

func TestSeasonFolder(t *testing.T) {
	seasons := map[string]int{
		"S01": 1, "s1": 1, "Season 2": 2, "Season.3": 3, "Сезон 4": 4,
		"СЕЗОН 5": 5, "2 сезон": 2, " Season 7 ": 7, "S00": 0,
	}
	for name, want := range seasons {
		if n, ok := SeasonFolder(name); !ok || n != want {
			t.Errorf("SeasonFolder(%q) = %d, %v; want %d", name, n, ok, want)
		}
	}
	for _, name := range []string{
		"", "S", "S01E02", "Seasons", "Specials", "Сезон", "2", "2024",
		"Season 1 Extra", "Близкие друзья (Queer as Folk)",
	} {
		if n, ok := SeasonFolder(name); ok {
			t.Errorf("SeasonFolder(%q) = %d, true; want not a season folder", name, n)
		}
	}
}
