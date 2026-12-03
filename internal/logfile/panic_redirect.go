//go:build android

package logfile

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// RedirectPanicLog перенаправляет stderr (fd 2) в <dataDir>/logs/go-panic.log:
// на Android падение Go-runtime иначе уходит в logcat и теряется.
func RedirectPanicLog(dataDir string) {
	path := filepath.Join(dataDir, "logs", "go-panic.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	if err := unix.Dup3(int(f.Fd()), 2, 0); err != nil {
		f.Close()
		return
	}
	f.Close()
}
