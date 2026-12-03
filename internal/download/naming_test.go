package download

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEpisodeBaseName(t *testing.T) {
	cases := []struct {
		title   string
		season  int
		episode int
		want    string
	}{
		{"Правила после полуночи", 1, 7, "Правила после полуночи - Серия 07"},
		{"Правила после полуночи", 0, 7, "Правила после полуночи - Серия 07"},
		{"Правила после полуночи", 2, 3, "Правила после полуночи - S02 - Серия 03"},
		{"Фильм", 0, 0, "Фильм"},
		{"", 1, 1, "video - Серия 01"},
	}
	for _, c := range cases {
		if got := EpisodeBaseName(c.title, c.season, c.episode); got != c.want {
			t.Errorf("EpisodeBaseName(%q,%d,%d) = %q, want %q", c.title, c.season, c.episode, got, c.want)
		}
	}
}

func TestParseEpisodeStem(t *testing.T) {
	cases := []struct {
		stem    string
		season  int
		episode int
		ok      bool
	}{
		{"Серия 7", 1, 7, true},
		{"Серия 7 (2)", 1, 7, true},
		{"Правила после полуночи S01E07", 1, 7, true},
		{"Правила после полуночи E07", 1, 7, true},
		{"Правила после полуночи - Серия 07", 1, 7, true},
		{"Правила после полуночи - S02 - Серия 03", 2, 3, true},
		{"Тест S01E01 [MikaSalidle]", 1, 1, true},
		{"Бог и юридическая фирма - 10 серия [озвучка-SoftBox-aced7f32ae]", 1, 10, true},
		{"1 серия [озвучка-light-breeze-b7835d382a]", 1, 1, true},
		{"Правда-внутри - 21 серия", 1, 21, true},
		{"Навсегда-с-тобой (2024) - S02E13 серия [озвучка-puski-production-e1e4c01506]", 2, 13, true},
		{"ep1", 1, 1, true},
		{"Случайное видео", 0, 0, false},
	}
	for _, c := range cases {
		season, episode, _, ok := parseEpisodeStem(c.stem)
		if ok != c.ok || (ok && (season != c.season || episode != c.episode)) {
			t.Errorf("parseEpisodeStem(%q) = %d,%d,%v, want %d,%d,%v",
				c.stem, season, episode, ok, c.season, c.episode, c.ok)
		}
	}
}

func TestNormalizeDownloads(t *testing.T) {
	outDir := t.TempDir()
	m := newFinalizeManager(t, outDir)
	dir := filepath.Join(outDir, "Правила после полуночи")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := []string{
		"Серия 1.mp4",
		"Серия 2.mp4",
		"Правила после полуночи S01E07.mp4",
		"Правила после полуночи - Серия 03 (2).mp4",
		"постер.jpg",
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "Правила после полуночи S01E07.vtt"), []byte("subs"), 0o644); err != nil {
		t.Fatal(err)
	}

	m.NormalizeDownloads()

	want := []string{
		"Правила после полуночи - Серия 01.mp4",
		"Правила после полуночи - Серия 02.mp4",
		"Правила после полуночи - Серия 07.mp4",
		"Правила после полуночи - Серия 03 (2).mp4",
		"постер.jpg",
	}
	for _, name := range want {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("нет файла %q: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "Правила после полуночи - Серия 07.vtt")); err != nil {
		t.Errorf("субтитры не переименованы: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "Серия 1.mp4")); !os.IsNotExist(err) {
		t.Error("старое имя осталось")
	}

	// Папка с набором ep1, ep2 — тоже сериал.
	epDir := filepath.Join(outDir, "Ночные этюды")
	if err := os.MkdirAll(epDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ep1.mp4", "ep2.mp4"} {
		if err := os.WriteFile(filepath.Join(epDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Папка без признаков загрузок DoramaW не трогается.
	other := filepath.Join(outDir, "Youtube")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"clip1.mp4", "clip2.mp4"} {
		if err := os.WriteFile(filepath.Join(other, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m.NormalizeDownloads()
	for _, name := range []string{"Ночные этюды - Серия 01.mp4", "Ночные этюды - Серия 02.mp4"} {
		if _, err := os.Stat(filepath.Join(epDir, name)); err != nil {
			t.Errorf("ep-файлы не переименованы: %v", err)
		}
	}
	for _, name := range []string{"clip1.mp4", "clip2.mp4"} {
		if _, err := os.Stat(filepath.Join(other, name)); err != nil {
			t.Errorf("чужой файл %q переименован: %v", name, err)
		}
	}
}
