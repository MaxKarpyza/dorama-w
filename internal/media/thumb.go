package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const (
	thumbTimeout = 60 * time.Second
	thumbSeek    = 10
)

// Thumbnail grabs a single 400px-wide frame into dst. Files shorter than
// thumbSeek seconds are retried from the first frame.
func (t *Tools) Thumbnail(ctx context.Context, src, dst string) error {
	if t == nil || !Exists(t.FFmpeg) {
		return errNotFound("ffmpeg")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, thumbTimeout)
	defer cancel()

	err := t.frame(ctx, src, dst, thumbSeek)
	if err == nil && fileSize(dst) > 0 {
		return nil
	}
	_ = os.Remove(dst)
	if err := t.frame(ctx, src, dst, 0); err != nil {
		return fmt.Errorf("ffmpeg %s: %w", filepath.Base(src), err)
	}
	if fileSize(dst) == 0 {
		return fmt.Errorf("ffmpeg %s: не удалось получить кадр", filepath.Base(src))
	}
	return nil
}

func (t *Tools) frame(ctx context.Context, src, dst string, seek int) error {
	_, err := Run(ctx, t.FFmpeg, "-hide_banner", "-nostdin", "-y",
		"-ss", strconv.Itoa(seek), "-i", src,
		"-frames:v", "1", "-vf", "scale=400:-2", "-q:v", "3", dst)
	return err
}

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}
