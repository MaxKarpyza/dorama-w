package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"doramaw/internal/logfile"
	"doramaw/internal/models"
)

var movingDir atomic.Bool

// MoveDownloadDir switches the download folder and moves every downloaded
// file to it. Validation errors are returned immediately; the move itself
// runs in the background and reports progress via the download:move event.
func (d *DownloadService) MoveDownloadDir(newDir string) (string, error) {
	newDir = filepath.Clean(strings.TrimSpace(newDir))
	if newDir == "" || newDir == "." {
		return "", errors.New("укажите папку")
	}
	cur := d.app.Settings().DownloadDir
	if newDir == filepath.Clean(cur) {
		return "", errors.New("это уже текущая папка")
	}
	if info, err := os.Stat(newDir); err == nil && !info.IsDir() {
		return "", errors.New("это файл, а не папка")
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		return "", fmt.Errorf("не удалось создать папку: %w", err)
	}
	if !movingDir.CompareAndSwap(false, true) {
		return "", errors.New("перенос уже выполняется")
	}
	go d.moveDownloads(cur, newDir)
	return newDir, nil
}

type moveTask struct {
	old    string
	new    string
	isFile bool // local_files row vs download_jobs.output_path
}

func (d *DownloadService) moveDownloads(oldDir, newDir string) {
	m := d.app.Downloads
	defer movingDir.Store(false)

	m.EmitMove(models.DirMoveProgress{Phase: "preparing"})
	m.PauseAllAndWait()

	var tasks []moveTask
	seen := map[string]bool{}
	add := func(p string, isFile bool) {
		if p == "" || seen[p] {
			return
		}
		if rel, ok := relUnder(oldDir, p); ok {
			seen[p] = true
			tasks = append(tasks, moveTask{old: p, new: filepath.Join(newDir, rel), isFile: isFile})
		}
	}
	if files, err := d.app.Store.LocalFiles(); err == nil {
		for _, f := range files {
			add(f.Path, true)
		}
	}
	if jobs, err := d.app.Store.Jobs(); err == nil {
		for _, j := range jobs {
			add(j.OutputPath, false)
		}
	}

	total := len(tasks)
	emitMoving := func(done int) {
		m.EmitMove(models.DirMoveProgress{Phase: "moving", Done: done, Total: total})
	}
	emitMoving(0)

	// Partial downloads live in <dir>/.tmp; move the whole tree so unfinished
	// jobs can resume after the switch.
	if _, err := os.Stat(filepath.Join(oldDir, ".tmp")); err == nil {
		if err := moveTree(filepath.Join(oldDir, ".tmp"), filepath.Join(newDir, ".tmp")); err != nil {
			logfile.Errorf("move %s: %v", filepath.Join(oldDir, ".tmp"), err)
		}
	}

	failed := 0
	for i, t := range tasks {
		if err := moveFile(t.old, t.new); err != nil {
			failed++
			logfile.Errorf("move %s: %v", t.old, err)
		} else if t.isFile {
			if err := d.app.Store.SetLocalFilePath(t.old, t.new); err != nil {
				logfile.Errorf("local_files path %s: %v", t.old, err)
			}
		} else {
			if err := d.app.Store.SetJobOutputPath(t.old, t.new); err != nil {
				logfile.Errorf("download_jobs output_path %s: %v", t.old, err)
			}
		}
		emitMoving(i + 1)
	}

	// Read the settings right before saving so a change made during the
	// move is not overwritten with a stale copy.
	settings := d.app.Settings()
	settings.DownloadDir = newDir
	if _, err := NewSettingsService(d.app).save(settings, true); err != nil {
		m.EmitMove(models.DirMoveProgress{Phase: "error", Error: err.Error()})
		return
	}
	m.ApplySettings()
	go func() {
		m.CleanupStaleTemp()
		m.NormalizeDownloads()
	}()
	if failed > 0 {
		m.EmitMove(models.DirMoveProgress{Phase: "done", Total: total,
			Error: fmt.Sprintf("не перенесено файлов: %d", failed)})
		return
	}
	m.EmitMove(models.DirMoveProgress{Phase: "done", Total: total})
}

func relUnder(base, p string) (string, bool) {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// moveFile renames the file, falling back to copy+delete for cross-drive moves.
func moveFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(dst)
		return err
	}
	if err := os.Remove(src); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// moveTree moves a directory with its contents, across drives too.
func moveTree(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		t := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := moveTree(s, t); err != nil {
				return err
			}
		} else if err := moveFile(s, t); err != nil {
			return err
		}
	}
	return os.RemoveAll(src)
}

// DeleteOldFolder removes the folder left behind after a completed move.
// It only deletes folders containing no files at all, so tracked or
// untracked data is never removed silently.
func (d *DownloadService) DeleteOldFolder(path string) (string, error) {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == filepath.Dir(path) {
		return "", errors.New("некорректная папка")
	}
	cur := d.app.Settings().DownloadDir
	if filepath.Clean(path) == filepath.Clean(cur) {
		return "", errors.New("это текущая папка загрузок")
	}
	count := 0
	err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			count++
		}
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if count > 0 {
		return "", fmt.Errorf("папка не пуста (%d файлов), удаление отменено", count)
	}
	if err := os.RemoveAll(path); err != nil {
		return "", err
	}
	return "deleted", nil
}
