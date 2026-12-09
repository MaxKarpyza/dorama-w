package library

import (
	"path/filepath"
	"testing"

	"doramaw/internal/models"
)

func TestSimilarity(t *testing.T) {
	cases := []struct {
		name     string
		a, b     string
		min, max float64
	}{
		{"идентичные", "Близкие друзья", "Близкие друзья", 1, 1},
		{"регистр", "Истина в костях", "ИСТИНА В КОСТЯХ", 1, 1},
		{"ё и е", "Ёжик и Торопыжка", "Ежик и Торопыжка", 1, 1},
		{"пунктуация", "Дорама: наследие", "Дорама — наследие!", 1, 1},
		{"порядок слов", "Queer as Folk", "Folk as Queer", 0.99, 1},
		{"опечатка в длинном", "неизвестная дорама 2024", "неизвестнная дорама 2024", 0.95, 1},
		{"опечатка в коротком", "Близкие друзья", "Близкне друзья", 0, 0.949},
		{"разные тайтлы", "Истина в костях", "Путь дракона", 0, 0.5},
		{"цифры в имени", "Тайга 2024", "Тайга 2025", 0.89, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Similarity(c.a, c.b)
			if got < c.min || got > c.max {
				t.Errorf("Similarity(%q, %q) = %f; want %f..%f", c.a, c.b, got, c.min, c.max)
			}
		})
	}
}

func TestSimilarityEmpty(t *testing.T) {
	if got := Similarity("", "Дорама"); got != 0 {
		t.Errorf("Similarity(\"\", ...) = %f; want 0", got)
	}
	if got := Similarity("   ", "Дорама"); got != 0 {
		t.Errorf("Similarity(\"   \", ...) = %f; want 0", got)
	}
	if got := Similarity("Дорама", ""); got != 0 {
		t.Errorf("Similarity(..., \"\") = %f; want 0", got)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"Истина-в-костях!": "истина в костях",
		"  Дорама.2023  ":  "дорама 2023",
		"Ёжик[1080p]":      "ежик 1080p",
		"":                 "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestBestTitle(t *testing.T) {
	candidates := []models.Title{
		{ID: "adrama:1", Name: "Близкие друзья", OriginalName: "Queer as Folk"},
		{ID: "adrama:2", Name: "Истина в костях", OriginalName: "Truth in Bones"},
		{ID: "adrama:3", Name: "Дорама", OriginalName: ""},
	}
	cases := []struct {
		name     string
		names    []string
		wantID   string
		wantOK   bool
		minScore float64
	}{
		{"точное имя", []string{"Близкие друзья"}, "adrama:1", true, 1},
		{"оригинальное имя", []string{"Queer as Folk"}, "adrama:1", true, 1},
		{"порядок слов", []string{"Folk as Queer"}, "adrama:1", true, 1},
		{"пунктуация", []string{"близкие-друзья!"}, "adrama:1", true, 1},
		{"несколько имён", []string{"??? ", "Истина в костях"}, "adrama:2", true, 1},
		{"ниже порога", []string{"Близкне друзья"}, "", false, 0},
		{"нет совпадений", []string{"Совсем другое имя"}, "", false, 0},
		{"пустые имена", []string{"", "  "}, "", false, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, score, ok := BestTitle(c.names, candidates)
			if ok != c.wantOK {
				t.Fatalf("BestTitle(%v) ok = %v; want %v (score %f)", c.names, ok, c.wantOK, score)
			}
			if ok && got.ID != c.wantID {
				t.Errorf("BestTitle(%v) = %s; want %s", c.names, got.ID, c.wantID)
			}
			if ok && score < c.minScore {
				t.Errorf("score %f < %f", score, c.minScore)
			}
		})
	}
}

func TestBestTitleShortNames(t *testing.T) {
	// Короткие имена строгие: одна буква отличия при длине 5 не проходит
	// порог 0.95 (отсечка по длине).
	candidates := []models.Title{{ID: "adrama:9", Name: "Офис", OriginalName: ""}}
	if _, _, ok := BestTitle([]string{"Офисы"}, candidates); ok {
		t.Error("«Офисы» не должны совпадать с «Офис» при пороге 0.95")
	}
	if _, _, ok := BestTitle([]string{"Офис"}, candidates); !ok {
		t.Error("«Офис» должен совпадать с «Офис»")
	}
}

func TestTitleFolder(t *testing.T) {
	cases := []struct{ path, want string }{
		{filepath.Join(`C:\media`, "Show", "Season 2", "file.mkv"), filepath.Join(`C:\media`, "Show")},
		{filepath.Join(`C:\media`, "Show", "Сезон 1", "S01E01.mkv"), filepath.Join(`C:\media`, "Show")},
		{filepath.Join(`C:\media`, "Show", "file.mkv"), filepath.Join(`C:\media`, "Show")},
		{filepath.Join(`C:\media`, "Show", "Season 1", "Season 2", "f.mkv"), filepath.Join(`C:\media`, "Show")},
		// «1 сезон» — папка сезона: TitleFolder поднимается выше.
		{filepath.Join(`C:\media`, "1 сезон", "f.mkv"), filepath.Join(`C:\media`)},
	}
	for _, c := range cases {
		if got := TitleFolder(c.path); got != c.want {
			t.Errorf("TitleFolder(%q) = %q; want %q", c.path, got, c.want)
		}
	}
}

func TestCleanTitleFolderNames(t *testing.T) {
	// Имя папки тайтла чистится тем же парсером: год и теги отбрасываются.
	cases := map[string]string{
		"Близкие друзья (2000)": "Близкие друзья",
		"Дорама.2023":           "Дорама",
		"Show [1080p] WEB-DL":   "Show",
		"Сезон 3":               "Сезон 3",
	}
	for in, want := range cases {
		if got := ParseFilename(in).Title; got != want {
			t.Errorf("ParseFilename(%q).Title = %q; want %q", in, got, want)
		}
	}
}
