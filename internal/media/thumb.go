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
// thumbSeek seconds are retried from the first frame. The frame is rendered
// into a temporary file and renamed, so two requests for the same video never
// run ffmpeg into one file and never serve a half-written image.
func (t *Tools) Thumbnail(ctx context.Context, src, dst string) error {
	ffmpeg := t.FFmpegBin()
	if ffmpeg == "" || !Exists(ffmpeg) {
		return errNotFound("ffmpeg")
	}
	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(dst)+".tmp*.jpg") // расширение остаётся последним: ffmpeg выбирает формат по нему
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	tmp.Close()
	defer os.Remove(tmpPath)
	ctx, cancel := context.WithTimeout(ctx, thumbTimeout)
	defer cancel()

	err = t.frame(ctx, ffmpeg, src, tmpPath, thumbSeek)
	if err != nil || fileSize(tmpPath) == 0 {
		os.Remove(tmpPath)
		if err := t.frame(ctx, ffmpeg, src, tmpPath, 0); err != nil {
			return fmt.Errorf("ffmpeg %s: %w", filepath.Base(src), err)
		}
		if fileSize(tmpPath) == 0 {
			return fmt.Errorf("ffmpeg %s: не удалось получить кадр", filepath.Base(src))
		}
	}
	return os.Rename(tmpPath, dst)
}

func (t *Tools) frame(ctx context.Context, ffmpeg, src, dst string, seek int) error {
	_, err := Run(ctx, ffmpeg, "-hide_banner", "-nostdin", "-y",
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
