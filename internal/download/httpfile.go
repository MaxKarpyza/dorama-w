package download

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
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
	srcURL := job.URL
	if job.Variant.URL != "" {
		srcURL = job.Variant.URL
	}
	if err := m.fetchToFile(ctx, job, c, dst, srcURL); err != nil {
		return nil, err
	}
	ext := urlExt(srcURL)
	progressive := ext == ".mp4" || ext == ".m4v"
	if c.bytesTotal.Load() == 0 {
		if info, err := os.Stat(dst); err == nil {
			c.bytesTotal.Store(info.Size())
		}
	}
	return &produced{VideoPath: dst, Progressive: progressive}, nil
}

// fetchToFile downloads srcURL into dst with byte-range resume. It applies the
// job headers and proxy, honours the speed limit and reports the progress
// through the counters.
func (m *Manager) fetchToFile(ctx context.Context, job *models.Job, c *counters, dst, srcURL string) error {
	doer := m.doerFor(job.RequestHeaders(), job.Proxy)
	if info, err := os.Stat(dst); err == nil && info.Size() > 0 {
		c.bytesDone.Store(info.Size())
	}
	return withRetry(ctx, 3, func() error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srcURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", userAgent)
		for k, v := range job.RequestHeaders() {
			req.Header.Set(k, v)
		}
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
		return copyWithProgress(ctx, f, doer.throttled(resp.Body, ctx), &c.bytesDone)
	})
}

// urlExt returns the lowercased extension of the URL path; the query string
// ("file.mp4?Signature=...") does not take part in it.
func urlExt(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(path.Ext(u.Path))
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
