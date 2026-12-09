package adrama

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server list sources (identical mirrors maintained by the app authors).
var serverListURLs = []string{
	"https://raw.githubusercontent.com/dorama-dev/app-server-lists/main/adrama.json",
	"https://bitbucket.org/dorama-dev/app-server-lists/raw/main/adrama.json",
}

var fallbackServers = []string{"https://api.adrama.tv/", "https://api.dorama-dev.top/"}

// ErrUnsupported is returned when the API demands a newer client.
var ErrUnsupported = errors.New("adrama: сервер требует обновления клиента")

// Client talks to the ADrama catalog API.
type Client struct {
	http    *http.Client
	dataDir string

	mu     sync.Mutex
	base   string
	device string

	proxyMu   sync.Mutex
	proxies   []VideoProxy
	proxiesAt time.Time

	// Очередь поиска сервера: baseFailedAt держит неудачный обход, чтобы каждый
	// вызов не начинал его заново, а probing схлопывает параллельные вызовы.
	baseFailedAt time.Time
	probing      chan struct{}
}

// baseRetryDelay is how long a failed server search is remembered.
const baseRetryDelay = 30 * time.Second

// pingTimeout bounds one server health check: a hanging server must not
// stretch the search — candidates are probed in parallel, so the search is
// as slow as the slowest ping.
const pingTimeout = 4 * time.Second

// listTimeout bounds one server-list source fetch for the same reason.
const listTimeout = 4 * time.Second

// baseFile keeps the last working API host between launches: without it every
// start re-probes the list, and a dead first candidate costs the whole ping.
func (c *Client) baseFile() string {
	return filepath.Join(c.dataDir, "adrama-base")
}

func (c *Client) loadBase() {
	if c.dataDir == "" {
		return
	}
	if b, err := os.ReadFile(c.baseFile()); err == nil {
		if s := strings.TrimSpace(string(b)); strings.HasPrefix(s, "https://") {
			c.base = s
		}
	}
}

func (c *Client) saveBase(base string) {
	if c.dataDir == "" || base == "" {
		return
	}
	_ = os.WriteFile(c.baseFile(), []byte(base), 0o644)
}

// requestTimeout bounds one API call even when the caller's context has no
// deadline of its own.
const requestTimeout = 30 * time.Second

var errNoServer = errors.New("adrama: нет доступного сервера")

func NewClient(hc *http.Client, dataDir string) *Client {
	c := &Client{http: hc, dataDir: dataDir}
	c.loadBase()
	return c
}

// Base returns the currently selected API host (resolved lazily). A failed
// search is remembered for baseRetryDelay; callers that arrive while another
// one is searching wait for its result instead of repeating the probes.
func (c *Client) Base(ctx context.Context) (string, error) {
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		c.mu.Lock()
		if c.base != "" {
			base := c.base
			c.mu.Unlock()
			return base, nil
		}
		if wait := c.probing; wait != nil {
			c.mu.Unlock()
			select {
			case <-wait:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			continue
		}
		if !c.baseFailedAt.IsZero() && time.Since(c.baseFailedAt) < baseRetryDelay {
			c.mu.Unlock()
			return "", errNoServer
		}
		wait := make(chan struct{})
		c.probing = wait
		c.mu.Unlock()

		servers := c.loadServers(ctx)
		found := probeServers(ctx, c.http, servers)
		c.mu.Lock()
		c.base = found
		c.baseFailedAt = time.Time{}
		// Отмена контекста вызывающего кода — не доказательство того, что
		// серверы недоступны: такой обход не запоминается как неудача.
		if found == "" && ctx.Err() == nil {
			c.baseFailedAt = time.Now()
		}
		c.probing = nil
		close(wait)
		c.mu.Unlock()
		if found != "" {
			c.saveBase(found)
			return found, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errNoServer
	}
}

func (c *Client) invalidate() {
	c.mu.Lock()
	c.base = ""
	c.mu.Unlock()
}

// loadServers fetches the mirror list in parallel; the first complete list
// wins. A source that hangs is cut off by listTimeout instead of stretching
// the start of every search.
func (c *Client) loadServers(ctx context.Context) []string {
	type result struct {
		list []string
	}
	ch := make(chan result, len(serverListURLs))
	for _, u := range serverListURLs {
		go func(u string) {
			lctx, cancel := context.WithTimeout(ctx, listTimeout)
			defer cancel()
			req, err := http.NewRequestWithContext(lctx, http.MethodGet, u, nil)
			if err != nil {
				ch <- result{}
				return
			}
			resp, err := c.http.Do(req)
			if err != nil {
				ch <- result{}
				return
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			var list []string
			if json.Unmarshal(body, &list) == nil && len(list) > 0 {
				ch <- result{list}
				return
			}
			ch <- result{}
		}(u)
	}
	for range serverListURLs {
		if r := <-ch; r.list != nil {
			return r.list
		}
	}
	return fallbackServers
}

// probeServers pings all candidates at once and returns the first that
// answers. Sequential probing made a dead first candidate delay every start
// by its whole connection timeout.
func probeServers(ctx context.Context, hc *http.Client, servers []string) string {
	if len(servers) == 0 {
		return ""
	}
	ch := make(chan string, len(servers))
	for _, s := range servers {
		go func(s string) {
			pctx, cancel := context.WithTimeout(ctx, pingTimeout)
			defer cancel()
			req, err := http.NewRequestWithContext(pctx, http.MethodGet, s+"ping", nil)
			if err != nil {
				ch <- ""
				return
			}
			resp, err := hc.Do(req)
			if err != nil {
				ch <- ""
				return
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ch <- s
				return
			}
			ch <- ""
		}(s)
	}
	// Ждём все пинги: они и так параллельны, а ранняя отсечка ломает
	// семантику «один обход — один пинг на кандидата».
	found := ""
	for range servers {
		if s := <-ch; s != "" && found == "" {
			found = s
		}
	}
	return found
}

// DeviceID returns a stable per-install id (persisted next to the database).
func (c *Client) DeviceID() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.device != "" {
		return c.device, nil
	}
	path := filepath.Join(c.dataDir, "adrama-device")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			c.device = id
			return id, nil
		}
	}
	id, err := newUUID()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
		_ = os.WriteFile(path, []byte(id), 0o644)
	}
	c.device = id
	return id, nil
}

func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// Request performs a signed API call and decodes data into out.
func (c *Client) Request(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	did, err := c.DeviceID()
	if err != nil {
		return err
	}
	token, err := appToken(did)
	if err != nil {
		return err
	}
	devToken, err := deviceToken(did)
	if err != nil {
		return err
	}
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	for attempt := 0; attempt < 2; attempt++ {
		base, err := c.Base(ctx)
		if err != nil {
			return err
		}
		u := base + strings.TrimPrefix(path, "/")
		if len(query) > 0 {
			u += "?" + query.Encode()
		}
		if body != nil {
			// body was consumed on retry; rebuild
			raw, _ := json.Marshal(body)
			payload = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, payload)
		if err != nil {
			return err
		}
		req.Header.Set("X-Client-Version", strconv.Itoa(clientVersion))
		req.Header.Set("X-App-Token", token)
		req.Header.Set("X-Device-Token", devToken)
		req.Header.Set("X-Platform", "android")
		req.Header.Set("X-Locale", "ru")
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.http.Do(req)
		if err != nil {
			c.invalidate()
			if attempt == 0 {
				continue
			}
			return err
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		isLimited := resp.StatusCode == http.StatusTooManyRequests
		var env struct {
			Success bool            `json:"success"`
			Status  int             `json:"status"`
			Data    json.RawMessage `json:"data"`
			Error   any             `json:"error"`
			Detail  struct {
				Code   string `json:"code"`
				Reason string `json:"reason"`
			} `json:"detail"`
		}
		if err := json.Unmarshal(raw, &env); err != nil && !isLimited {
			return fmt.Errorf("adrama: ответ не разобран (%d)", resp.StatusCode)
		}
		if isLimited || env.Status == http.StatusTooManyRequests {
			// Второй 429 подряд — уже ответ сервера, а не повод спать дальше.
			if attempt > 0 {
				return apiError(http.StatusTooManyRequests, env.Error)
			}
			select {
			case <-time.After(700 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		if env.Status == http.StatusUpgradeRequired || env.Detail.Reason == "token_missing" {
			if attempt == 0 {
				c.invalidate()
				continue
			}
			return ErrUnsupported
		}
		if !env.Success {
			if attempt == 0 && env.Status >= 500 {
				c.invalidate()
				continue
			}
			return apiError(env.Status, env.Error)
		}
		if out != nil && len(env.Data) > 0 {
			if err := json.Unmarshal(env.Data, out); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.New("adrama: запрос не выполнен")
}

// APIError is a structured server error.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return e.Message }

func apiError(status int, raw any) error {
	var msg string
	switch v := raw.(type) {
	case string:
		msg = v
	case map[string]any:
		for _, f := range v {
			if s, ok := f.(string); ok {
				msg = s
				break
			}
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	return &APIError{Status: status, Message: msg}
}

// Get is a helper for GET requests with a query.
func (c *Client) Get(ctx context.Context, path string, q url.Values, out any) error {
	return c.Request(ctx, http.MethodGet, path, q, nil, out)
}

// PostRaw is Post with access to the response headers.
func (c *Client) PostRaw(ctx context.Context, path string, body any, out any, onHeader func(http.Header)) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	did, err := c.DeviceID()
	if err != nil {
		return err
	}
	token, err := appToken(did)
	if err != nil {
		return err
	}
	devToken, err := deviceToken(did)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	base, err := c.Base(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+strings.TrimPrefix(path, "/"), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("X-Client-Version", strconv.Itoa(clientVersion))
	req.Header.Set("X-App-Token", token)
	req.Header.Set("X-Device-Token", devToken)
	req.Header.Set("X-Platform", "android")
	req.Header.Set("X-Locale", "ru")
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if onHeader != nil {
		onHeader(resp.Header)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var env struct {
		Success bool            `json:"success"`
		Status  int             `json:"status"`
		Data    json.RawMessage `json:"data"`
		Error   any             `json:"error"`
	}
	if err := json.Unmarshal(data, &env); err != nil {
		return err
	}
	if !env.Success {
		return apiError(env.Status, env.Error)
	}
	if out != nil && len(env.Data) > 0 {
		return json.Unmarshal(env.Data, out)
	}
	return nil
}

// Post is a helper for POST requests.
func (c *Client) Post(ctx context.Context, path string, body any, out any) error {
	return c.Request(ctx, http.MethodPost, path, nil, body, out)
}

// Config fetches the app config as the signed client sees it.
func (c *Client) Config(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Get(ctx, "config", nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

// PublicConfig fetches /config without client proof. The server returns the full
// filter dictionary (countries, genres) for unsigned requests, while signed ones
// get a trimmed regional list.
func (c *Client) PublicConfig(ctx context.Context) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	base, err := c.Base(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"config", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Client-Version", strconv.Itoa(clientVersion))
	req.Header.Set("X-Platform", "android")
	req.Header.Set("X-Locale", "ru")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var env struct {
		Success bool            `json:"success"`
		Status  int             `json:"status"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("adrama: config HTTP %d", resp.StatusCode)
	}
	return env.Data, nil
}
