package serialy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	baseURL = "https://serialy-novinki.vip"

	// siteReferer нужен страницам плееров: без него Alloha отвечает 404, Obrut — 403.
	siteReferer = "https://serialy-novinki.vip/"

	userAgent      = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	verifyPause    = 2500 * time.Millisecond
	requestTimeout = 30 * time.Second
	maxBodySize    = 8 << 20
)

var (
	hgTokenRe     = regexp.MustCompile(`name="hg_token"\s+value="([^"]+)"`)
	hgTokenReRev  = regexp.MustCompile(`value="([^"]+)"\s+name="hg_token"`)
	hgTokenMarker = []byte(`name="hg_token"`)
)

// Client — HTTP-клиент сайта serialy-novinki.vip с обходом проверки посетителя.
type Client struct {
	hc   *http.Client
	base string
}

// New создаёт клиент на основе копии hc, чтобы не трогать общий клиент приложения.
func New(hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{}
	}
	clone := *hc
	jar, _ := cookiejar.New(nil)
	clone.Jar = jar
	clone.Timeout = requestTimeout
	return &Client{hc: &clone, base: baseURL}
}

// Get загружает страницу по rawURL (относительный или абсолютный URL).
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	return c.get(ctx, rawURL)
}

func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	target, err := c.resolve(rawURL)
	if err != nil {
		return nil, err
	}
	body, err := c.fetch(ctx, target, rawURL)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(body, hgTokenMarker) {
		return body, nil
	}
	if err := c.verify(ctx, target, body); err != nil {
		return nil, err
	}
	body, err = c.fetch(ctx, target, rawURL)
	if err != nil {
		return nil, err
	}
	if bytes.Contains(body, hgTokenMarker) {
		return nil, fmt.Errorf("serialy: %s: visitor verification failed", rawURL)
	}
	return body, nil
}

func (c *Client) resolve(rawURL string) (string, error) {
	ref, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("serialy: %s: %w", rawURL, err)
	}
	base, err := url.Parse(c.base)
	if err != nil {
		return "", err
	}
	return base.ResolveReference(ref).String(), nil
}

func (c *Client) fetch(ctx context.Context, target, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Referer", siteReferer)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
	if err != nil {
		return nil, fmt.Errorf("serialy: %s: %w", rawURL, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("serialy: %s: HTTP %d", rawURL, resp.StatusCode)
	}
	return body, nil
}

// verify отправляет форму проверки посетителя на тот же URL после паузы.
func (c *Client) verify(ctx context.Context, pageURL string, body []byte) error {
	token, ok := extractToken(body)
	if !ok {
		return errors.New("serialy: hg_token not found")
	}
	select {
	case <-time.After(verifyPause):
	case <-ctx.Done():
		return ctx.Err()
	}
	form := url.Values{}
	form.Set("hg_action", "verify")
	form.Set("hg_token", token)
	form.Set("hg_human", "1")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pageURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", baseURL)
	req.Header.Set("Referer", pageURL)
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodySize))
	if resp.StatusCode < 200 || resp.StatusCode > 399 {
		return fmt.Errorf("serialy: %s: HTTP %d", pageURL, resp.StatusCode)
	}
	return nil
}

func extractToken(body []byte) (string, bool) {
	if m := hgTokenRe.FindSubmatch(body); m != nil {
		return string(m[1]), true
	}
	if m := hgTokenReRev.FindSubmatch(body); m != nil {
		return string(m[1]), true
	}
	return "", false
}
