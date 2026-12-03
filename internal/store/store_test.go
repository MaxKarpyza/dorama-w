package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"doramaw/internal/models"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSettingsAndToken(t *testing.T) {
	s := openTest(t)
	settings := s.GetSettings()
	if settings.Language != "ru-RU" || !settings.IncludeAdult {
		t.Fatalf("defaults = %+v", settings)
	}
	if settings.DownloadDir == "" {
		t.Fatal("download dir should have a default")
	}
	settings.MaxJobs = 4
	settings.LibraryFolders = []string{`C:\Video`}
	if err := s.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	got := s.GetSettings()
	if got.MaxJobs != 4 {
		t.Fatalf("maxJobs = %d", got.MaxJobs)
	}
}

func TestTitlesLibraryAndProgress(t *testing.T) {
	s := openTest(t)
	title := models.Title{ID: "tmdb:1", Provider: "tmdb", Name: "Лунный чай",
		OriginalName: "Moon Tea", Countries: []string{"KR"},
		Genres: []models.Genre{{ID: 18, Name: "Drama"}}, Episodes: 10}
	if err := s.UpsertTitle(title); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetTitle("tmdb:1")
	if err != nil || got == nil {
		t.Fatalf("get title: %v", err)
	}
	if got.Name != "Лунный чай" || len(got.Countries) != 1 || len(got.Genres) != 1 {
		t.Fatalf("title = %+v", got)
	}
	if found, _ := s.FindTitlesByName("Лунный", 5); len(found) != 1 {
		t.Fatalf("find = %+v", found)
	}

	entry, err := s.SetStatus("tmdb:1", "watching")
	if err != nil || entry == nil || entry.Status != "watching" {
		t.Fatalf("set status: %v %+v", err, entry)
	}
	if _, err := s.SetRating("tmdb:1", 9); err != nil {
		t.Fatal(err)
	}
	if fav, _ := s.ToggleFavorite("tmdb:1"); fav == nil || !fav.Favorite {
		t.Fatal("favorite toggle failed")
	}
	if err := s.MarkEpisode("tmdb:1", 1, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkEpisode("tmdb:1", 1, 2, true); err != nil {
		t.Fatal(err)
	}
	progress, err := s.GetProgress("tmdb:1")
	if err != nil || progress.WatchedEpisodes != 2 || progress.TotalEpisodes != 10 {
		t.Fatalf("progress = %+v err=%v", progress, err)
	}
	watched, _ := s.WatchedEpisodes("tmdb:1")
	if !watched["1:1"] || !watched["1:2"] {
		t.Fatalf("watched = %+v", watched)
	}
}

func TestSourcesAndJobs(t *testing.T) {
	s := openTest(t)
	src, err := s.SaveSource(models.SourceInput{TitleID: "tmdb:1", Season: 1, Episode: 3,
		Kind: "voice", Label: "Дубляж", URL: "https://example.com/a.m3u8", Priority: 5})
	if err != nil || src == nil {
		t.Fatalf("save source: %v", err)
	}
	list, _ := s.Sources("tmdb:1", 1, 3)
	if len(list) != 1 || list[0].URL != "https://example.com/a.m3u8" {
		t.Fatalf("sources = %+v", list)
	}
	if _, err := s.SaveSource(models.SourceInput{TitleID: "tmdb:1", Season: 1, Episode: 3,
		Kind: "voice", Label: "Дубляж 2", URL: "https://example.com/a.m3u8"}); err != nil {
		t.Fatal(err)
	}
	list, _ = s.Sources("tmdb:1", 1, 3)
	if len(list) != 1 || list[0].Label != "Дубляж 2" {
		t.Fatalf("source upsert = %+v", list)
	}

	job := models.Job{ID: "job-1", TitleID: "tmdb:1", TitleName: "Лунный чай", Season: 1, Episode: 3,
		URL: "https://example.com/a.m3u8", Kind: "hls", VariantID: "hls-1",
		Headers: map[string]string{"Referer": "https://site.example/"},
		Variant: models.Variant{ID: "hls-1", Kind: "hls", URL: "https://example.com/media.m3u8", Height: 1080},
		Status:  models.StatusQueued}
	if err := s.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	got, err := s.Job("job-1")
	if err != nil || got == nil {
		t.Fatalf("job: %v", err)
	}
	if got.Variant.Height != 1080 || got.Variant.URL != "https://example.com/media.m3u8" {
		t.Fatalf("variant roundtrip = %+v", got.Variant)
	}
	if got.Headers["Referer"] != "https://site.example/" {
		t.Fatalf("headers roundtrip = %+v", got.Headers)
	}
	if err := s.SetJobStatus("job-1", models.StatusDone, ""); err != nil {
		t.Fatal(err)
	}
	if unfinished, _ := s.UnfinishedJobs(); len(unfinished) != 0 {
		t.Fatalf("unfinished = %+v", unfinished)
	}
	if err := s.DeleteJob("job-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Job("job-1"); got != nil {
		t.Fatal("job should be deleted")
	}
}

func TestLocalFiles(t *testing.T) {
	s := openTest(t)
	path := filepath.Join(t.TempDir(), "S01E01.mp4")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.UpsertLocalFile(models.LocalFile{Path: path, Size: 4})
	if err != nil || id == 0 {
		t.Fatalf("upsert: %v", err)
	}
	file, err := s.LocalFileByPath(path)
	if err != nil || file == nil {
		t.Fatalf("by path: %v", err)
	}
	if err := s.AttachLocalFile(id, "tmdb:1", 1, 1, "manual"); err != nil {
		t.Fatal(err)
	}
	files, err := s.LocalFilesForTitle("tmdb:1")
	if err != nil || len(files) != 1 || files[0].Season != 1 {
		t.Fatalf("files = %+v err=%v", files, err)
	}
	if err := s.SetFolders([]string{filepath.Dir(path)}); err != nil {
		t.Fatal(err)
	}
	folders, _ := s.Folders()
	if len(folders) != 1 {
		t.Fatalf("folders = %+v", folders)
	}
}

func TestSubscriptions(t *testing.T) {
	s := openTest(t)
	sub := models.Subscription{TitleID: "adrama:1", TitleName: "Тест", Season: 1, FromEpisode: 4, Enabled: true}
	if err := s.SaveSubscription(sub); err != nil {
		t.Fatal(err)
	}
	got, err := s.Subscription("adrama:1")
	if err != nil || got == nil {
		t.Fatalf("subscription: %v", err)
	}
	if !got.Enabled || got.FromEpisode != 4 {
		t.Fatalf("subscription = %+v", got)
	}
	if err := s.SetSubscriptionCheck("adrama:1", "2026-11-29T10:00:00.000", 7, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Subscription("adrama:1")
	if got.LastEpisode != 7 {
		t.Fatalf("last episode = %d", got.LastEpisode)
	}
	list, _ := s.Subscriptions()
	if len(list) != 1 {
		t.Fatalf("list = %d", len(list))
	}
	if err := s.DeleteSubscription("adrama:1"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Subscription("adrama:1")
	if got != nil {
		t.Fatal("подписка не удалена")
	}
}

func TestSetLocalFilePathKeepsUnixMtime(t *testing.T) {
	s := openTest(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "a.mp4")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.UpsertLocalFile(models.LocalFile{Path: src})
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "b.mp4")
	if err := os.Rename(src, dst); err != nil {
		t.Fatal(err)
	}
	if err := s.SetLocalFilePath(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := s.LocalFile(id)
	if err != nil || got == nil {
		t.Fatalf("read file: %v", err)
	}
	if got.Path != dst {
		t.Fatalf("path = %s, want %s", got.Path, dst)
	}
	var mtime int64
	if err := s.DB().QueryRow(`SELECT mtime FROM local_files WHERE id=?`, id).Scan(&mtime); err != nil {
		t.Fatalf("mtime is not an integer: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if mtime != info.ModTime().Unix() {
		t.Fatalf("mtime = %d, want %d", mtime, info.ModTime().Unix())
	}
}

func TestMigrateV5RepairsTextMtime(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")
	src := filepath.Join(dir, "a.mp4")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.UpsertLocalFile(models.LocalFile{Path: src})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the old bug: a text timestamp in mtime.
	if _, err := s.DB().Exec(`UPDATE local_files SET mtime=? WHERE id=?`,
		"2026-12-03T10:25:31.586", id); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s2, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	var mtime int64
	if err := s2.DB().QueryRow(`SELECT mtime FROM local_files WHERE id=?`, id).Scan(&mtime); err != nil {
		t.Fatalf("mtime is not an integer after migration: %v", err)
	}
	want, err := time.Parse("2006-01-02T15:04:05.000", "2026-12-03T10:25:31.586")
	if err != nil {
		t.Fatal(err)
	}
	if mtime != want.Unix() {
		t.Fatalf("mtime = %d, want %d", mtime, want.Unix())
	}
	// The row must be readable now (the reported failure).
	if _, err := s2.LocalFile(id); err != nil {
		t.Fatalf("LocalFile after migration: %v", err)
	}
}
