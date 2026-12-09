package library

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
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
	setDownloadDir(t, db)
	if err := db.AddFolder(lib); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db} // Tools == nil: no ffprobe, metadata stays zero
	// Emit is called from every scan worker, the counter has to be atomic.
	var progressCount atomic.Int64
	s.Emit = func(models.ScanProgress) { progressCount.Add(1) }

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
	if progressCount.Load() == 0 {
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
	setDownloadDir(t, db)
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
	setDownloadDir(t, db)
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

func TestScanKeepsDetachedFile(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(lib, "Известный тайтл s01e01.mp4")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	setDownloadDir(t, db)
	if err := db.UpsertTitle(models.Title{ID: "adrama:1", Provider: "adrama", Name: "Известный тайтл"}); err != nil {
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
	if err != nil || len(files) != 1 {
		t.Fatalf("files = %v, %v; want one", files, err)
	}
	if err := db.AttachLocalFile(files[0].ID, "", 0, 0, "detached"); err != nil {
		t.Fatal(err)
	}

	// файл изменился: сканер не должен привязать его к тому же тайтлу заново
	if err := os.WriteFile(path, []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Updated != 1 || res.Unmatched != 1 || res.Files[0].TitleID != "" {
		t.Fatalf("detached file was attached again: %+v", res)
	}
}

func TestScanAttachesCyrillicLowerCaseName(t *testing.T) {
	lib := filepath.Join(t.TempDir(), "library")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "милая обманщица s01e01.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	setDownloadDir(t, db)
	if err := db.UpsertTitle(models.Title{ID: "tmdb:3", Provider: "tmdb", Name: "Милая Обманщица"}); err != nil {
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
	if res.Added != 1 || res.Unmatched != 0 || len(res.Files) != 1 || res.Files[0].TitleID != "tmdb:3" {
		t.Fatalf("result = %+v, want one file attached to tmdb:3", res)
	}
}

// setDownloadDir записывает настройки с временной папкой загрузок: сканер
// обходит её всегда, и тесты не должны задевать настоящую папку пользователя.
func setDownloadDir(t *testing.T, db *store.Store) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSettings(models.Settings{DownloadDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestScanCoversDownloadDir: папка загрузок обходит сканер даже без папок
// наблюдения — ранее скачанные серии должны попадать в библиотеку.
func TestScanCoversDownloadDir(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dl := setDownloadDir(t, db)
	if err := db.UpsertTitle(models.Title{ID: "adrama:7", Provider: "adrama", Name: "Истина в костях"}); err != nil {
		t.Fatal(err)
	}

	title := filepath.Join(dl, "Истина в костях")
	if err := os.MkdirAll(title, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"Истина в костях - Серия 14.mp4",
		"Истина в костях - Серия 02.mp4",
	} {
		if err := os.WriteFile(filepath.Join(title, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// .tmp внутри папки загрузок — временные файлы, их не трогаем.
	tmp := filepath.Join(dl, ".tmp", "job1")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "Истина в костях - Серия 15.mp4"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 2 || res.Unmatched != 0 {
		t.Fatalf("result = %+v, want two attached files", res)
	}
	files, err := db.LocalFiles()
	if err != nil || len(files) != 2 {
		t.Fatalf("files = %v, %v; want two", files, err)
	}
	byEpisode := map[int]models.LocalFile{}
	for _, f := range files {
		if f.TitleID != "adrama:7" {
			t.Fatalf("file %q not attached: %+v", f.Path, f)
		}
		byEpisode[f.Episode] = f
	}
	if f := byEpisode[2]; f.Season != 1 {
		t.Errorf("episode 2: season = %d, want 1 (имя без маркера сезона)", f.Season)
	}
	if f := byEpisode[14]; f.Season != 1 {
		t.Errorf("episode 14: season = %d, want 1", f.Season)
	}
}

// TestScanDownloadDirSeasonTwo: каноническое имя «S02 - Серия 07» даёт
// второй сезон, а не теряется в названии.
func TestScanDownloadDirSeasonTwo(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dl := setDownloadDir(t, db)
	if err := db.UpsertTitle(models.Title{ID: "adrama:8", Provider: "adrama", Name: "Путешествие к твоему убийству 2"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dl, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dl, "Путешествие к твоему убийству 2 - S02 - Серия 07.mp4"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	s := &Scanner{Store: db}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != 1 || res.Unmatched != 0 || len(res.Files) != 1 {
		t.Fatalf("result = %+v, want one attached file", res)
	}
	if f := res.Files[0]; f.TitleID != "adrama:8" || f.Season != 2 || f.Episode != 7 {
		t.Fatalf("attached = %+v, want adrama:8 S2 E7", f)
	}
}

// TestScanSeasonFolders: подпапка сезона («S01», «Season 2») — не тайтл.
// Название берётся из родительской папки, а сезон — из подпапки, если в
// имени файла нет своего номера сезона.
func TestScanSeasonFolders(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dl := setDownloadDir(t, db)
	if err := db.UpsertTitle(models.Title{ID: "adrama:9", Provider: "adrama", Name: "Близкие друзья"}); err != nil {
		t.Fatal(err)
	}
	title := filepath.Join(dl, "Близкие друзья")
	files := map[string]struct {
		season, episode int
		matched         bool
	}{
		filepath.Join("S01", "Близкие.друзья.S01E01.mp4"): {1, 1, true},
		filepath.Join("Сезон 2", "Серия 07.mp4"):          {2, 7, true},
		filepath.Join("Сезон 3", "S03", "Серия 09.mkv"):   {3, 9, true},
		filepath.Join("Season 3", "S03E05.mkv"):           {3, 5, true},
		filepath.Join("Сезон 2", "S01E05.mkv"):            {1, 5, true},
		// без номера серии сезон из папки не подставляется
		filepath.Join("Season 4", "1080p.mkv"): {0, 0, true},
		// название в имени файла важнее папки
		filepath.Join("Season 3", "Фильм.mkv"): {0, 0, false},
	}
	for rel := range files {
		path := filepath.Join(title, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	s := &Scanner{Store: db}
	res, err := s.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Added != len(files) || res.Unmatched != 1 {
		t.Fatalf("result = %+v, want %d files, one unmatched", res, len(files))
	}
	stored, err := db.LocalFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range stored {
		rel, err := filepath.Rel(title, f.Path)
		if err != nil {
			t.Fatal(err)
		}
		want, ok := files[rel]
		if !ok {
			t.Errorf("unexpected file %q", f.Path)
			continue
		}
		wantTitle := ""
		if want.matched {
			wantTitle = "adrama:9"
		}
		if f.TitleID != wantTitle || f.Season != want.season || f.Episode != want.episode {
			t.Errorf("%s = %q S%dE%d, want %q S%dE%d", rel, f.TitleID, f.Season, f.Episode, wantTitle, want.season, want.episode)
		}
	}
}
