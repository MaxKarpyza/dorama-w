package download

import (
	"os"
	"path/filepath"

	"doramaw/internal/models"
)

// CleanupStaleTemp removes per-job temporary folders left behind by finished,
// cancelled or failed downloads. Folders of unfinished (including paused)
// jobs are kept so they can resume.
func (m *Manager) CleanupStaleTemp() {
	root := filepath.Join(m.settings().DownloadDir, ".tmp")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	keep := map[string]bool{}
	if jobs, err := m.store.Jobs(); err == nil {
		for _, job := range jobs {
			switch job.Status {
			case models.StatusDone, models.StatusFailed, models.StatusCancelled:
			default:
				keep[job.ID] = true
			}
		}
	}
	for _, e := range entries {
		// A job whose row is gone has nothing to resume either.
		if keep[e.Name()] {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, e.Name()))
	}
}

// cleanupIfFinal removes the temp folder of a job that has reached a final
// state but has not been swept yet.
func (m *Manager) cleanupIfFinal(job *Job) {
	switch job.Status {
	case models.StatusDone, models.StatusFailed, models.StatusCancelled:
		m.cleanup(job.ID)
	}
}
