//go:build !android

package download

import (
	"errors"
	"os/exec"
)

// Reveal opens Explorer with the finished file selected.
func (m *Manager) Reveal(id string) error {
	job, err := m.store.Job(id)
	if err != nil || job == nil {
		return err
	}
	if job.OutputPath == "" {
		return errors.New("файл ещё не готов")
	}
	cmd := exec.Command("explorer.exe", "/select,"+job.OutputPath)
	applyHidden(cmd)
	return cmd.Start()
}
