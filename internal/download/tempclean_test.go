package download

import (
	"os"
	"path/filepath"
	"testing"

	"doramaw/internal/models"
)

func TestCleanupStaleTemp(t *testing.T) {
	outDir := t.TempDir()
	m := newFinalizeManager(t, outDir)
	root := filepath.Join(outDir, ".tmp")

	jobs := []models.Job{
		{ID: "done-job", Status: models.StatusDone},
		{ID: "failed-job", Status: models.StatusFailed},
		{ID: "paused-job", Status: models.StatusPaused},
		{ID: "queued-job", Status: models.StatusQueued},
	}
	for _, j := range jobs {
		if err := m.store.CreateJob(j); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"done-job", "failed-job", "paused-job", "queued-job", "orphan-job"} {
		dir := filepath.Join(root, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "video.part"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	m.CleanupStaleTemp()

	for _, id := range []string{"done-job", "failed-job", "orphan-job"} {
		if _, err := os.Stat(filepath.Join(root, id)); !os.IsNotExist(err) {
			t.Errorf("временная папка %q не удалена", id)
		}
	}
	for _, id := range []string{"paused-job", "queued-job"} {
		if _, err := os.Stat(filepath.Join(root, id)); err != nil {
			t.Errorf("временная папка %q удалена, хотя задача не завершена: %v", id, err)
		}
	}
}
