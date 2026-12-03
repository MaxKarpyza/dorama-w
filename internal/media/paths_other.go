//go:build !android

package media

// DefaultFFmpeg returns the name of the ffmpeg binary (resolved via PATH).
func DefaultFFmpeg() string { return "ffmpeg" }

// DefaultFFprobe returns the name of the ffprobe binary (resolved via PATH).
func DefaultFFprobe() string { return "ffprobe" }

// CmdEnv returns no extra environment variables outside Android.
func CmdEnv() []string { return nil }

// SetTempDir is a no-op outside Android: ffmpeg/ffprobe use the system
// temporary directory.
func SetTempDir(dir string) {}

// EnsureExecutable is a no-op outside Android.
func EnsureExecutable(path string) {}
