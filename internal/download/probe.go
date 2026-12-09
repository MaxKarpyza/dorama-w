package download

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	"doramaw/internal/models"
)

// Probe inspects a URL and reports the media kind and available variants.
func (m *Manager) Probe(ctx context.Context, rawURL string) (*models.ProbeResult, error) {
	return m.ProbeHeaders(ctx, rawURL, nil)
}

// ProbeHeaders probes a URL with source headers applied.
func (m *Manager) ProbeHeaders(ctx context.Context, rawURL string, headers map[string]string) (*models.ProbeResult, error) {
	return m.ProbeHeadersProxy(ctx, rawURL, headers, "")
}

// ProbeHeadersProxy probes a URL through an optional per-job HTTP proxy.
func (m *Manager) ProbeHeadersProxy(ctx context.Context, rawURL string, headers map[string]string, proxy string) (*models.ProbeResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, errors.New("нужна ссылка http(s)")
	}
	doer := m.doerFor(headers, proxy)
	head, _, contentType, err := doer.headBytes(ctx, rawURL, 8192)
	if err != nil {
		return nil, err
	}
	result := &models.ProbeResult{URL: rawURL, SuggestedName: suggestName(u)}
	text := strings.TrimSpace(strings.TrimPrefix(string(head), "\ufeff"))

	switch {
	case strings.HasPrefix(text, "#EXTM3U"):
		body, err := doer.fetchString(ctx, rawURL, nil, 8<<20)
		if err != nil {
			return nil, err
		}
		pl, err := parseHLS(body, rawURL)
		if err != nil {
			return nil, err
		}
		result.Kind = "hls"
		if pl.Master {
			result.Variants = hlsVariants(pl)
		} else {
			v := models.Variant{ID: "media", Kind: "hls", URL: rawURL, Label: "Видео"}
			result.Variants = []models.Variant{v}
			result.DurationMs = int64(pl.Duration * 1000)
		}
		return result, nil

	case strings.Contains(text, "<MPD"), strings.Contains(strings.ToLower(contentType), "dash+xml"):
		body, err := doer.fetchString(ctx, rawURL, nil, 16<<20)
		if err != nil {
			return nil, err
		}
		doc, err := parseMPD(body, rawURL)
		if err != nil {
			return nil, err
		}
		if doc.DRM {
			return nil, errors.New("поток защищён DRM и не может быть скачан")
		}
		result.Kind = "dash"
		result.Variants = doc.variants()
		result.DurationMs = doc.DurationMs
		return result, nil
	}

	if isVideoType(contentType) || isVideoExt(u.Path) {
		result.Kind = "file"
		result.Variants = []models.Variant{{ID: "file", Kind: "file", URL: rawURL, Label: "Файл"}}
		return result, nil
	}

	// Unknown page: let ffmpeg try to read it as a media source. It is the last
	// resort and fails with a clear error when the URL is not media.
	result.Kind = "ffmpeg"
	result.Variants = []models.Variant{{ID: "ffmpeg", Kind: "ffmpeg", URL: rawURL, Label: "Источник"}}
	return result, nil
}

func suggestName(u *url.URL) string {
	base := path.Base(u.Path)
	if base == "." || base == "/" || base == "" {
		return "video"
	}
	if decoded, err := url.PathUnescape(base); err == nil {
		base = decoded
	}
	base = strings.TrimSuffix(base, path.Ext(base))
	return sanitizeName(base)
}

func isVideoType(contentType string) bool {
	ct := strings.ToLower(contentType)
	return strings.HasPrefix(ct, "video/") || ct == "application/octet-stream" || strings.HasPrefix(ct, "binary/")
}

func isVideoExt(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".mp4", ".m4v", ".mkv", ".webm", ".mov", ".avi", ".ts", ".flv":
		return true
	}
	return false
}

func (h *httpDoer) headBytes(ctx context.Context, rawURL string, n int64) ([]byte, int64, string, error) {
	body, total, contentType, status, err := h.headBytesOnce(ctx, rawURL, n, true)
	if err != nil {
		return nil, 0, "", err
	}
	// Some CDNs (VK/OK) reject Range requests with HTTP 400 but serve the
	// whole file fine; retry without the header and read only the prefix.
	if status == http.StatusBadRequest {
		body, total, contentType, _, err = h.headBytesOnce(ctx, rawURL, n, false)
		if err != nil {
			return nil, 0, "", err
		}
	}
	return body, total, contentType, nil
}

func (h *httpDoer) headBytesOnce(ctx context.Context, rawURL string, n int64, withRange bool) ([]byte, int64, string, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, "", 0, err
	}
	req.Header.Set("User-Agent", userAgent)
	if withRange {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", n-1))
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return nil, 0, "", 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		if resp.StatusCode == http.StatusBadRequest {
			io.Copy(io.Discard, io.LimitReader(resp.Body, n))
			return nil, 0, "", resp.StatusCode, nil
		}
		return nil, 0, "", resp.StatusCode, &httpStatusError{Code: resp.StatusCode, URL: rawURL}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, n))
	if err != nil {
		return nil, 0, "", resp.StatusCode, err
	}
	var total int64
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if i := strings.LastIndexByte(cr, '/'); i >= 0 {
			total, _ = strconv.ParseInt(strings.TrimSpace(cr[i+1:]), 10, 64)
		}
	}
	if total == 0 && resp.StatusCode == http.StatusOK {
		total = resp.ContentLength
	}
	return body, total, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}
