package store

import (
	"os"
	"path/filepath"
	"testing"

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
	if s.GetToken() != "" {
		t.Fatal("token should be empty")
	}
	if err := s.SetToken("secret-token"); err != nil {
		t.Fatal(err)
	}
	if s.GetToken() != "secret-token" {
		t.Fatal("token roundtrip failed")
	}
	if err := s.SetToken(""); err != nil {
		t.Fatal(err)
	}
	if s.GetToken() != "" {
		t.Fatal("token should be cleared")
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
