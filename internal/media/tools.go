package media

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// Tools points at the ffmpeg binaries. Empty paths mean the binaries must be
// available in PATH; absolute paths are used as is. The paths change from the
// settings while the scanner and the asset handler read them, so access goes
// through SetPaths and the *Bin getters.
type Tools struct {
	FFmpeg  string
	FFprobe string

	mu sync.Mutex
}

// SetPaths switches the ffmpeg and ffprobe binaries.
func (t *Tools) SetPaths(ffmpeg, ffprobe string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.FFmpeg, t.FFprobe = ffmpeg, ffprobe
	t.mu.Unlock()
}

// FFmpegBin returns the configured ffmpeg binary.
func (t *Tools) FFmpegBin() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.FFmpeg
}

// FFprobeBin returns the configured ffprobe binary.
func (t *Tools) FFprobeBin() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.FFprobe
}

// Available reports whether both binaries can be found.
func (t *Tools) Available() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return Exists(t.FFprobe) && Exists(t.FFmpeg)
}

// Exists reports whether a binary is available: an absolute path is checked
// on disk (on Android the bundled binaries live in the native lib dir), a
// name is looked up in PATH.
func Exists(bin string) bool {
	if bin == "" {
		return false
	}
	if filepath.IsAbs(bin) {
		return existsPath(bin)
	}
	_, err := exec.LookPath(bin)
	return err == nil
}

func errNotFound(name string) error {
	return fmt.Errorf("%s не найден: укажите путь в настройках", name)
}

// Run executes bin with args and returns stdout. Non-empty stderr is included
// in the error (truncated to 2000 bytes) so ffmpeg failures stay readable.
func Run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = sysProcAttr()
	if env := CmdEnv(); len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		out := stdout.Bytes()
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 2000 {
			msg = msg[:2000]
		}
		if msg == "" {
			return out, fmt.Errorf("%s: %w", filepath.Base(bin), err)
		}
		return out, fmt.Errorf("%s: %w: %s", filepath.Base(bin), err, msg)
	}
	return stdout.Bytes(), nil
}
