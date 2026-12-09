package store

import (
	"os"
	"path/filepath"
	"sync"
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

func TestCachePurgeInvalidatesPrefix(t *testing.T) {
	s := openTest(t)
	put := func(key string) {
		t.Helper()
		if err := s.CachePut(key, []byte(key), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	const home = "1.0/5:adrama:home:aaa"
	put(home)
	put("1.0/5:adrama:home2:bbb") // соседний префикс: не должен попасть под пурж
	put("1.0/5:adrama:search:ccc")

	keys, err := s.CachePurge("1.0/5:adrama:home:")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 1 || keys[0] != home {
		t.Fatalf("purged keys = %v, want [%s]", keys, home)
	}
	if body, ok := s.CacheGet(home); ok {
		t.Fatalf("stale value after purge: %q", body)
	}
	if _, ok := s.CacheGet("1.0/5:adrama:home2:bbb"); !ok {
		t.Fatal("purge hit a neighbour prefix")
	}
	if _, ok := s.CacheGet("1.0/5:adrama:search:ccc"); !ok {
		t.Fatal("purge hit another kind")
	}
}

func TestCachePurgeExceptDropsOtherGenerations(t *testing.T) {
	s := openTest(t)
	put := func(key string) {
		t.Helper()
		if err := s.CachePut(key, []byte(key), time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	put("1.0/5:adrama:home:old")
	put("1.0/5:adrama:title:old")
	put("2.0/5:adrama:home:new")

	keys, err := s.CachePurgeExcept("2.0/5:")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("purged keys = %v, want 2 old keys", keys)
	}
	if _, ok := s.CacheGet("1.0/5:adrama:home:old"); ok {
		t.Fatal("old generation survived the cleanup")
	}
	if _, ok := s.CacheGet("2.0/5:adrama:home:new"); !ok {
		t.Fatal("current generation was purged")
	}
}

func TestCachePurgeAll(t *testing.T) {
	s := openTest(t)
	if err := s.CachePut("1.0/5:adrama:home:a", []byte("a"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.CachePut("1.0/5:adrama:title:b", []byte("b"), time.Hour); err != nil {
		t.Fatal(err)
	}
	keys, err := s.CachePurge("")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 {
		t.Fatalf("purged keys = %v, want 2", keys)
	}
	for _, key := range []string{"1.0/5:adrama:home:a", "1.0/5:adrama:title:b"} {
		if _, ok := s.CacheGet(key); ok {
			t.Fatalf("stale value after full purge: %s", key)
		}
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
	// A fresh database is created at V5: step it back to V4, as a real database
	// written by the old code would be.
	if _, err := s.DB().Exec(`PRAGMA user_version = 4`); err != nil {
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

func TestSaveSubscriptionKeepsPollState(t *testing.T) {
	s := openTest(t)
	sub := models.Subscription{TitleID: "adrama:1", TitleName: "Тест", Season: 1, Enabled: true, LastEpisode: 12,
		LastCheckAt: "2026-12-01T10:00:00.000", LastError: "старая ошибка"}
	if err := s.SaveSubscription(sub); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSubscriptionCheck("adrama:1", "2026-12-03T10:00:00.000", 12, ""); err != nil {
		t.Fatal(err)
	}
	// Редактирование из UI: та же подписка, MaxQuality изменён, поллер не трогал.
	edit := models.Subscription{TitleID: "adrama:1", TitleName: "Тест", Season: 1, Enabled: true, MaxQuality: 1080}
	if err := s.SaveSubscription(edit); err != nil {
		t.Fatal(err)
	}
	got, err := s.Subscription("adrama:1")
	if err != nil || got == nil {
		t.Fatalf("subscription: %v", err)
	}
	if got.MaxQuality != 1080 {
		t.Fatalf("max quality = %d, want 1080", got.MaxQuality)
	}
	if got.LastEpisode != 12 || got.LastCheckAt != "2026-12-03T10:00:00.000" || got.LastError != "" {
		t.Fatalf("poll state overwritten: %+v", got)
	}
}

func upsertTestFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "S01E01.mkv")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Скан и завершение загрузки индексируют один путь одновременно: оба должны
// пройти, а строка остаётся одна.
func TestUpsertLocalFileConcurrent(t *testing.T) {
	s := openTest(t)
	path := upsertTestFile(t)
	const workers = 16
	ids := make([]int64, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ids[i], errs[i] = s.UpsertLocalFile(models.LocalFile{Path: path})
		}(i)
	}
	wg.Wait()
	for i := 0; i < workers; i++ {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("worker %d got id %d, want %d", i, ids[i], ids[0])
		}
	}
	files, err := s.LocalFiles()
	if err != nil || len(files) != 1 || files[0].ID != ids[0] {
		t.Fatalf("files = %+v err=%v", files, err)
	}
}

func TestUpsertLocalFileRowContents(t *testing.T) {
	s := openTest(t)
	path := upsertTestFile(t)

	// Новый файл с тайтлом — сразу помечен как скачанный.
	id, err := s.UpsertLocalFile(models.LocalFile{Path: path, TitleID: "tmdb:1", Season: 1, Episode: 2, VCodec: "hevc"})
	if err != nil {
		t.Fatal(err)
	}
	var matchedBy, createdAt string
	if err := s.DB().QueryRow(`SELECT matched_by, created_at FROM local_files WHERE id=?`, id).
		Scan(&matchedBy, &createdAt); err != nil {
		t.Fatal(err)
	}
	if matchedBy != "download" {
		t.Fatalf("matched_by = %q, want download", matchedBy)
	}

	// Повторный выз обновляет метаданные и привязку, но не источник и дату.
	if err := s.AttachLocalFile(id, "tmdb:1", 1, 2, "manual"); err != nil {
		t.Fatal(err)
	}
	again, err := s.UpsertLocalFile(models.LocalFile{Path: path, TitleID: "tmdb:9", Season: 2, Episode: 5, DurationMs: 1400})
	if err != nil {
		t.Fatal(err)
	}
	if again != id {
		t.Fatalf("id = %d, want %d", again, id)
	}
	f, err := s.LocalFile(id)
	if err != nil || f == nil {
		t.Fatalf("file: %v", err)
	}
	var matched2, created2 string
	if err := s.DB().QueryRow(`SELECT matched_by, created_at FROM local_files WHERE id=?`, id).
		Scan(&matched2, &created2); err != nil {
		t.Fatal(err)
	}
	if f.TitleID != "tmdb:9" || f.Season != 2 || f.Episode != 5 || f.DurationMs != 1400 || f.VCodec != "" {
		t.Fatalf("updated row = %+v", f)
	}
	if matched2 != "manual" || created2 != createdAt {
		t.Fatalf("matched_by/created_at changed: %q %q -> %q %q", matchedBy, createdAt, matched2, created2)
	}
}

func TestFindTitlesByNameCyrillicCase(t *testing.T) {
	s := openTest(t)
	for _, title := range []models.Title{
		{ID: "tmdb:1", Provider: "tmdb", Name: "Милая Обманщица", OriginalName: "My Lovely Liar"},
		{ID: "tmdb:2", Provider: "tmdb", Name: "Лунный чай", OriginalName: "달빛 차"},
	} {
		if err := s.UpsertTitle(title); err != nil {
			t.Fatal(err)
		}
	}
	// Имя из имени файла: нижний регистр, разделители вместо пробелов.
	found, err := s.FindTitlesByName("милая обманщица", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].ID != "tmdb:1" {
		t.Fatalf("found = %+v", found)
	}
	found, err = s.FindTitlesByName("МИЛАЯ-ОБМАНЩИЦА", 10)
	if err != nil || len(found) != 1 || found[0].ID != "tmdb:1" {
		t.Fatalf("found = %+v err=%v", found, err)
	}
	// Оригинальное имя ищется так же, пустой запрос ничего не возвращает.
	if found, _ = s.FindTitlesByName("MY LOVELY", 10); len(found) != 1 || found[0].ID != "tmdb:1" {
		t.Fatalf("original name search = %+v", found)
	}
	if found, _ = s.FindTitlesByName("лунный", 10); len(found) != 1 || found[0].ID != "tmdb:2" {
		t.Fatalf("ascii-like cyrillic = %+v", found)
	}
	if found, _ = s.FindTitlesByName("   ", 10); len(found) != 0 {
		t.Fatalf("blank query = %+v", found)
	}
	if found, _ = s.FindTitlesByName("обманщица", 10); len(found) != 1 {
		t.Fatalf("substring = %+v", found)
	}
}

// Второй DELETE падает на триггере: без транзакции сегменты уже ушли бы.
func TestDeleteJobAtomic(t *testing.T) {
	s := openTest(t)
	job := models.Job{ID: "job-tx", URL: "https://example.com/a.m3u8", Kind: "hls", Status: models.StatusQueued}
	if err := s.CreateJob(job); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceSegments("job-tx", []Segment{{Index: 0, URL: "https://example.com/0.ts"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`CREATE TRIGGER block_job_delete BEFORE DELETE ON download_jobs
		BEGIN SELECT RAISE(ABORT, 'blocked'); END`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteJob("job-tx"); err == nil {
		t.Fatal("DeleteJob should fail on the trigger")
	}
	if segs, err := s.Segments("job-tx"); err != nil || len(segs) != 1 {
		t.Fatalf("segments lost: %+v err=%v", segs, err)
	}
	if got, _ := s.Job("job-tx"); got == nil {
		t.Fatal("job should stay")
	}
	if _, err := s.DB().Exec(`DROP TRIGGER block_job_delete`); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteJob("job-tx"); err != nil {
		t.Fatal(err)
	}
	if segs, _ := s.Segments("job-tx"); len(segs) != 0 {
		t.Fatalf("segments left: %+v", segs)
	}
	if got, _ := s.Job("job-tx"); got != nil {
		t.Fatal("job should be deleted")
	}
}

func TestFreshDatabaseAtV7(t *testing.T) {
	s := openTest(t)
	var version int
	if err := s.DB().QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != 7 {
		t.Fatalf("fresh user_version = %d, want 7", version)
	}
}

func TestLocalFileProgressAndResumeOrder(t *testing.T) {
	s := openTest(t)
	path := filepath.Join(t.TempDir(), "S01E01.mp4")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := s.UpsertLocalFile(models.LocalFile{
		Path: path, TitleID: "tmdb:9", Season: 1, Episode: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPosition("tmdb:9", 1, 1, 5000, 60000); err != nil {
		t.Fatal(err)
	}
	f, err := s.LocalFile(id)
	if err != nil || f == nil {
		t.Fatalf("local file: %v", err)
	}
	if f.Watched || f.PositionMs != 5000 || f.ProgressUpdatedAt == "" {
		t.Fatalf("progress not joined: %+v", f)
	}
	if err := s.MarkEpisode("tmdb:9", 1, 1, true); err != nil {
		t.Fatal(err)
	}
	if f, _ = s.LocalFile(id); !f.Watched {
		t.Fatal("watched flag not joined")
	}

	// Resume follows the most recently updated episode, not the highest number.
	if err := s.SetPosition("tmdb:9", 1, 5, 7000, 60000); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec(`UPDATE episode_progress SET progress_updated_at='2999-01-01T00:00:00.000'
		WHERE title_id='tmdb:9' AND season=1 AND episode=1`); err != nil {
		t.Fatal(err)
	}
	p, err := s.GetProgress("tmdb:9")
	if err != nil {
		t.Fatal(err)
	}
	if p.LastEpisode != 1 || p.PositionMs != 5000 {
		t.Fatalf("resume = S%dE%d @%d, want S1E1 @5000", p.LastSeason, p.LastEpisode, p.PositionMs)
	}

	if err := s.ResetProgress("tmdb:9"); err != nil {
		t.Fatal(err)
	}
	if f, _ = s.LocalFile(id); f.Watched || f.PositionMs != 0 || f.ProgressUpdatedAt != "" {
		t.Fatalf("history not reset: %+v", f)
	}
	if err := s.SetPosition("tmdb:9", 1, 1, 1234, 60000); err != nil {
		t.Fatal(err)
	}
	if f, _ = s.LocalFile(id); f.PositionMs != 1234 || f.ProgressUpdatedAt == "" {
		t.Fatalf("new history not recorded after reset: %+v", f)
	}
}
