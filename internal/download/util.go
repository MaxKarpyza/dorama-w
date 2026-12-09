package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"
)

const userAgent = "DoramaW/0.1"

type counters struct {
	bytesDone  atomic.Int64
	bytesTotal atomic.Int64
	segDone    atomic.Int32
	segTotal   atomic.Int32
	speed      atomic.Int64
}

// sourceTimeoutError marks an expired deadline of a source probe, so it is
// reported as a failure instead of a silent pause.
type sourceTimeoutError struct {
	Err error
}

func (e *sourceTimeoutError) Error() string {
	return "источник не ответил за отведённое время: " + e.Err.Error()
}

func (e *sourceTimeoutError) Unwrap() error { return e.Err }

type httpStatusError struct {
	Code int
	URL  string
}

func (e *httpStatusError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.Code, e.URL)
}

func statusCode(err error) int {
	var se *httpStatusError
	if errors.As(err, &se) {
		return se.Code
	}
	return 0
}

func retryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if code := statusCode(err); code != 0 {
		return code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500
	}
	return true
}

func withRetry(ctx context.Context, attempts int, fn func() error) error {
	if attempts < 1 {
		attempts = 1
	}
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil {
			return nil
		}
		if !retryable(err) || i == attempts-1 {
			return err
		}
		delay := time.Duration(500*(1<<i)) * time.Millisecond
		if delay > 8*time.Second {
			delay = 8 * time.Second
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return err
}

type httpDoer struct {
	client  *http.Client
	limiter *rate.Limiter
	headers map[string]string
}

func (h *httpDoer) get(ctx context.Context, url string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	for k, v := range h.headers {
		req.Header.Set(k, v)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &httpStatusError{Code: resp.StatusCode, URL: url}
	}
	return resp, nil
}

// getRange is get with a byte-range request; the per-source headers are applied
// before Range, as in every other request of the doer.
func (h *httpDoer) getRange(ctx context.Context, url string, rangeStart, rangeEnd int64) (*http.Response, error) {
	headers := map[string]string{}
	if rangeStart >= 0 && rangeEnd >= rangeStart {
		headers["Range"] = fmt.Sprintf("bytes=%d-%d", rangeStart, rangeEnd)
	}
	return h.get(ctx, url, headers)
}

// readAllLimited reads at most limit bytes; a larger body is an error rather
// than a silently truncated segment.
func readAllLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("ответ больше %d МБ", limit>>20)
	}
	return data, nil
}

func (h *httpDoer) fetchBytes(ctx context.Context, url string, headers map[string]string, limit int64) ([]byte, error) {
	resp, err := h.get(ctx, url, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if limit <= 0 {
		limit = 32 << 20
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, err
	}
	return body, nil
}

func (h *httpDoer) fetchString(ctx context.Context, url string, headers map[string]string, limit int64) (string, error) {
	body, err := h.fetchBytes(ctx, url, headers, limit)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

func (h *httpDoer) throttled(r io.Reader, ctx context.Context) io.Reader {
	if h.limiter == nil {
		return r
	}
	return &limitedReader{ctx: ctx, r: r, limiter: h.limiter}
}

type limitedReader struct {
	ctx     context.Context
	r       io.Reader
	limiter *rate.Limiter
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if len(p) > 128<<10 {
		p = p[:128<<10]
	}
	if len(p) > 0 {
		if err := l.limiter.WaitN(l.ctx, len(p)); err != nil {
			return 0, err
		}
	}
	return l.r.Read(p)
}

// copyWithProgress streams body to w, updating done by the number of bytes copied.
func copyWithProgress(ctx context.Context, w io.Writer, body io.Reader, done *atomic.Int64) error {
	buf := make([]byte, 64<<10)
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		n, err := body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return werr
			}
			if done != nil {
				done.Add(int64(n))
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func concatFiles(dst string, paths []string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	for _, p := range paths {
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			in.Close()
			return err
		}
		in.Close()
	}
	return out.Sync()
}

func sanitizeName(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32 || r == 127:
			continue
		case strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.Trim(out, " .")
	if out == "" {
		out = "video"
	}
	// Windows refuses to create files and folders with device names.
	switch strings.ToUpper(out) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		out += "_"
	}
	runes := []rune(out)
	if len(runes) > 90 {
		out = string(runes[:90])
	}
	return out
}

func uniquePath(path string) string {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 2; i < 1000; i++ {
		candidate := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return path
}
