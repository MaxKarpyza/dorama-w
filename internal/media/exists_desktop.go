//go:build !android

package media

import "os"

// existsPath checks an absolute binary path on the desktop.
func existsPath(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
