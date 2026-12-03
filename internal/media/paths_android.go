//go:build android

package media

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// tempDir holds the writable temporary directory for ffmpeg/ffprobe.
// /data/local/tmp is not accessible to an app, so Android needs its own.
var tempDir string

// SetTempDir sets the temporary directory (TMPDIR) for child processes.
func SetTempDir(dir string) { tempDir = dir }

// nativeLibDir returns the directory where the native libraries of the app are
// extracted (libwails.so and the bundled ffmpeg/ffprobe next to it).
func nativeLibDir() string { return nativeLibDirOnce() }

var nativeLibDirOnce = sync.OnceValue(func() string {
	f, err := os.Open("/proc/self/maps")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.Contains(line, "libwails.so") {
			continue
		}
		// address perms offset dev inode path
		fields := strings.SplitN(line, " ", 6)
		if len(fields) < 6 {
			continue
		}
		return filepath.Dir(strings.TrimSpace(fields[5]))
	}
	return ""
})

// DefaultFFmpeg returns the path of the bundled ffmpeg binary.
func DefaultFFmpeg() string {
	dir := nativeLibDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "libffmpeg.so")
	EnsureExecutable(path)
	return path
}

// DefaultFFprobe returns the path of the bundled ffprobe binary.
func DefaultFFprobe() string {
	dir := nativeLibDir()
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "libffprobe.so")
	EnsureExecutable(path)
	return path
}

// EnsureExecutable restores the executable bit of a binary extracted from the
// APK: the package manager drops it, and then exec fails with EACCES.
func EnsureExecutable(path string) {
	if path == "" {
		return
	}
	_ = os.Chmod(path, 0o755)
}

// CmdEnv returns the environment variables needed to run the bundled
// ffmpeg/ffprobe: the shared libraries live next to the binary, and the
// temporary directory must be writable.
func CmdEnv() []string {
	env := []string{}
	if dir := nativeLibDir(); dir != "" {
		env = append(env, "LD_LIBRARY_PATH="+dir)
	}
	if tempDir != "" {
		env = append(env, "TMPDIR="+tempDir)
	}
	return env
}
