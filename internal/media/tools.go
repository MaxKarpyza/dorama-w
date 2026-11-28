package media

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Tools points at the ffmpeg binaries. Empty paths mean the binaries must be
// available in PATH; absolute paths are used as is.
type Tools struct {
	FFmpeg  string
	FFprobe string
}

// Available reports whether both binaries can be found.
func (t *Tools) Available() bool {
	if t == nil {
		return false
	}
	return lookup(t.FFprobe) && lookup(t.FFmpeg)
}

func lookup(bin string) bool {
	if bin == "" {
		return false
	}
	if filepath.IsAbs(bin) {
		st, err := os.Stat(bin)
		return err == nil && !st.IsDir()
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
