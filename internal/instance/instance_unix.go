//go:build !windows && !android && !server

package instance

import (
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

// На Unix блокировка — flock на файле в temp. Второй экземпляр завершается:
// перенести окно на передний план кроссплатформенно нельзя, а открывать БД
// повторно нельзя тем более.

var (
	mu       sync.Mutex
	lockFile *os.File
)

func Acquire(id string) bool {
	mu.Lock()
	defer mu.Unlock()
	if lockFile != nil {
		return true
	}
	path := filepath.Join(os.TempDir(), "doramaw-"+id+".lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return true
	}
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		return false
	}
	lockFile = f
	return true
}

func Activate(id string) {}
