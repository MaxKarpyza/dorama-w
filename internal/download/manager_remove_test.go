package download

import (
	"os"
	"path/filepath"
	"testing"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

func newRemoveTestManager(t *testing.T) (*Manager, *store.Store, string) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	settings := models.DefaultSettings()
	settings.DownloadDir = dir
	m := NewManager(st, func() models.Settings { return settings }, func(string, any) {})
	return m, st, dir
}

func makeJob(t *testing.T, st *store.Store, id, status, output string) {
	t.Helper()
	job := models.Job{ID: id, TitleID: "tmdb:1", TitleName: "Тест", Season: 1, Episode: 1,
		URL: "https://example.com/a.m3u8", Kind: "hls", Status: status, OutputPath: output}
	if err := st.CreateJob(job); err != nil {
		t.Fatal(err)
	}
}

func TestClearRemovesOnlyTerminal(t *testing.T) {
	m, st, dir := newRemoveTestManager(t)

	path := filepath.Join(dir, "done.mp4")
	if err := os.WriteFile(path, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	makeJob(t, st, "done-1", models.StatusDone, path)
	makeJob(t, st, "failed-1", models.StatusFailed, "")
	makeJob(t, st, "cancelled-1", models.StatusCancelled, "")
	makeJob(t, st, "paused-1", models.StatusPaused, "")
	makeJob(t, st, "queued-1", models.StatusQueued, "")

	if err := m.Clear(); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"done-1", "failed-1", "cancelled-1"} {
		if got, _ := st.Job(id); got != nil {
			t.Fatalf("job %s should be removed", id)
		}
	}
	for _, id := range []string{"paused-1", "queued-1"} {
		if got, _ := st.Job(id); got == nil {
			t.Fatalf("job %s must survive", id)
		}
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file must survive: %v", err)
	}
}
