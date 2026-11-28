package download

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"doramaw/internal/models"
)

// runFile downloads a plain media file with byte-range resume.
func (m *Manager) runFile(ctx context.Context, job *models.Job, c *counters, workDir string) (*produced, error) {
	dst := filepath.Join(workDir, "video.part")
	doer := m.doer()
	srcURL := job.URL
	if job.Variant.URL != "" {
		srcURL = job.Variant.URL
	}
	var offset int64
	if info, err := os.Stat(dst); err == nil && info.Size() > 0 {
		offset = info.Size()
		c.bytesDone.Store(offset)
	}
	err := withRetry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", userAgent)
		current := c.bytesDone.Load()
		if current > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", current))
		}
		resp, err := doer.client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 && resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
			io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return &httpStatusError{Code: resp.StatusCode, URL: srcURL}
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			// The file is already complete.
			if total := parseTotalSize(resp.Header.Get("Content-Range")); total > 0 {
				c.bytesTotal.Store(total)
			}
			return nil
		}
		flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
		if resp.StatusCode == http.StatusOK && current > 0 {
			// The server ignored Range: restart from scratch.
			flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
			c.bytesDone.Store(0)
			offset = 0
		}
		if total := parseTotalSize(resp.Header.Get("Content-Range")); total > 0 {
			c.bytesTotal.Store(total)
		} else if resp.ContentLength > 0 {
			c.bytesTotal.Store(c.bytesDone.Load() + resp.ContentLength)
		}
		f, err := os.OpenFile(dst, flags, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := copyWithProgress(ctx, f, doer.throttled(resp.Body, ctx), &c.bytesDone); err != nil {
			return err
		}
		offset = c.bytesDone.Load()
		return nil
	})
	if err != nil {
		return nil, err
	}
	ext := strings.ToLower(path.Ext(srcURL))
	progressive := ext == ".mp4" || ext == ".m4v"
	if c.bytesTotal.Load() == 0 {
		if info, err := os.Stat(dst); err == nil {
			c.bytesTotal.Store(info.Size())
		}
	}
	return &produced{VideoPath: dst, Progressive: progressive}, nil
}

func parseTotalSize(contentRange string) int64 {
	if contentRange == "" {
		return 0
	}
	i := strings.LastIndexByte(contentRange, '/')
	if i < 0 {
		return 0
	}
	total, _ := strconv.ParseInt(strings.TrimSpace(contentRange[i+1:]), 10, 64)
	return total
}
