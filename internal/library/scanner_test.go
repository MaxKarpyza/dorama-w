package library

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

func TestScanTemporaryFolder(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"Дорама.2023.S01E01.1080p.mp4",
		"Неизвестный.фильм.2020.mp4",
	} {
		if err := os.WriteFile(filepath.Join(lib, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// ignored: not a video, hidden folder, node_modules
	if err := os.WriteFile(filepath.Join(lib, "readme.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(lib, ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, ".hidden", "Скрытая.S01E01.mp4"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.AddFolder(lib); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db} // Tools == nil: no ffprobe, metadata stays zero
	var progressCount int
	s.Emit = func(models.ScanProgress) { progressCount++ }

	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 {
		t.Errorf("Added = %d, want 2", res.Added)
	}
	if len(res.Files) != 2 {
		t.Errorf("Files = %d, want 2", len(res.Files))
	}
	if res.Unmatched < 1 {
		t.Errorf("Unmatched = %d, want >= 1", res.Unmatched)
	}
	if progressCount == 0 {
		t.Error("Scan did not emit progress")
	}

	stored, err := db.LocalFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 {
		t.Fatalf("stored files = %d, want 2", len(stored))
	}

	// второй прогон: файлы не изменились, всё пропущено
	res2, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res2.Added != 0 || res2.Updated != 0 || len(res2.Files) != 0 {
		t.Errorf("second scan = %+v, want no changes", res2)
	}
}

func TestScanAttachesKnownTitle(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "Дорама.2023.S01E02.mp4"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.UpsertTitle(models.Title{ID: "tmdb:1", Provider: "tmdb", Name: "Дорама"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddFolder(lib); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 || res.Unmatched != 0 || len(res.Files) != 1 {
		t.Fatalf("result = %+v, want one matched file", res)
	}
	got := res.Files[0]
	if got.TitleID != "tmdb:1" || got.Season != 1 || got.Episode != 2 {
		t.Fatalf("attached file = %+v", got)
	}

	// изменение размера: файл обновляется, ручная/авто привязка не теряется
	if err := os.WriteFile(filepath.Join(lib, "Дорама.2023.S01E02.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 || res.Files[0].TitleID != "tmdb:1" {
		t.Fatalf("updated result = %+v", res)
	}
}

func TestScanManualAttachPreserved(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(lib, "Совсем.другое.имя.mp4")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.UpsertTitle(models.Title{ID: "tmdb:2", Provider: "tmdb", Name: "Ручной"}); err != nil {
		t.Fatal(err)
	}
	if err := db.AddFolder(lib); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db}
	if _, err := s.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	files, err := db.LocalFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("files = %d, want 1", len(files))
	}
	if err := db.AttachLocalFile(files[0].ID, "tmdb:2", 3, 4, "manual"); err != nil {
		t.Fatal(err)
	}

	// файл изменился: сканер не должен перезаписать ручную привязку
	if err := os.WriteFile(path, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 || res.Unmatched != 0 {
		t.Fatalf("result = %+v, want one updated matched file", res)
	}
	if res.Files[0].TitleID != "tmdb:2" || res.Files[0].Season != 3 || res.Files[0].Episode != 4 {
		t.Fatalf("manual attach lost: %+v", res.Files[0])
	}
}
