//go:build android

package media

import (
	"os"
	"path/filepath"
)

// existsPath checks an absolute binary path on Android. Binaries in the native
// library directory are known to exist: the loader maps them from there, and
// SELinux may deny stat() on that directory while exec() still works.
func existsPath(path string) bool {
	if dir := nativeLibDir(); dir != "" && filepath.Dir(path) == dir {
		return true
	}
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
