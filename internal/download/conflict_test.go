package download

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

func newFinalizeManager(t *testing.T, outDir string) *Manager {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	settings := models.DefaultSettings()
	settings.DownloadDir = outDir
	return NewManager(st, func() models.Settings { return settings }, func(string, any) {})
}

func TestTargetPath(t *testing.T) {
	got := TargetPath(`C:\videos`, "Мрачный любовник", 1, 3)
	want := filepath.Join(`C:\videos`, "Мрачный любовник", "Сезон 1", "Мрачный любовник - Серия 03.mp4")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if TargetPath("", "Тест", 0, 0) == "" {
		t.Fatal("пустой путь")
	}
}

func TestFinalizeConflictModes(t *testing.T) {
	outDir := t.TempDir()
	m := newFinalizeManager(t, outDir)
	ctx := context.Background()

	makeProduced := func(t *testing.T) *produced {
		t.Helper()
		work := t.TempDir()
		src := filepath.Join(work, "video.mp4")
		if err := os.WriteFile(src, []byte("video-bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		return &produced{VideoPath: src, FMP4: true, Progressive: true}
	}

	job := func(conflict string) *models.Job {
		return &models.Job{ID: "j1", TitleName: "Тест", Season: 1, Episode: 1,
			Translation: "MikaSalidle", Conflict: conflict}
	}

	// Первая загрузка — базовое имя.
	p1 := makeProduced(t)
	path, err := m.finalize(ctx, job(""), p1, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(outDir, "Тест", "Сезон 1", "Тест - Серия 01.mp4")
	if path != want {
		t.Fatalf("got %q, want %q", path, want)
	}

	// Повтор при режиме по умолчанию — рядом с порядковым номером.
	p2 := makeProduced(t)
	path, err = m.finalize(ctx, job(""), p2, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(outDir, "Тест", "Сезон 1", "Тест - Серия 01 (2).mp4") {
		t.Fatalf("number mode: %q", path)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("исходный файл пропал: %v", err)
	}

	// Перезапись: путь тот же, старое содержимое заменено.
	p3 := makeProduced(t)
	path, err = m.finalize(ctx, job("overwrite"), p3, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if path != want {
		t.Fatalf("overwrite mode: %q", path)
	}
	if raw, err := os.ReadFile(want); err != nil || string(raw) != "video-bytes" {
		t.Fatalf("overwrite content: %q err=%v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(outDir, "Тест", "Сезон 1", "Тест - Серия 01 (2).mp4")); err != nil {
		t.Fatalf("файл (2) пропал после перезаписи: %v", err)
	}

	// Режим переводчика: суффикс с именем переводчика.
	p4 := makeProduced(t)
	path, err = m.finalize(ctx, job("translation"), p4, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(outDir, "Тест", "Сезон 1", "Тест - Серия 01 [MikaSalidle].mp4") {
		t.Fatalf("translation mode: %q", path)
	}
}
