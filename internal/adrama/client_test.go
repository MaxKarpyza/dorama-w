package adrama

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// apiStub replaces the server lists with a local server that answers pings by
// path: /up is alive, /down is not.
func apiStub(t *testing.T) (pingDown *atomic.Int32) {
	t.Helper()
	pingDown = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			w.Write([]byte(`[]`))
		case "/up/ping", "/limited/", "/limited/ping":
			w.Write([]byte(`{"success":true,"data":{}}`))
		case "/down/ping":
			pingDown.Add(1)
			time.Sleep(50 * time.Millisecond)
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	oldLists, oldFallback := serverListURLs, fallbackServers
	serverListURLs = []string{srv.URL + "/list"}
	t.Cleanup(func() { serverListURLs, fallbackServers = oldLists, oldFallback })
	fallbackServers = []string{srv.URL + "/down/", srv.URL + "/up/"}
	t.Cleanup(func() { fallbackServers = oldFallback })
	return pingDown
}

// When no server answers, the failed search is remembered instead of being
// repeated by every call.
func TestBaseRemembersFailure(t *testing.T) {
	pings := apiStub(t)
	fallbackServers = []string{fallbackServers[0]}
	c := NewClient(&http.Client{Timeout: 5 * time.Second}, t.TempDir())
	for i := 0; i < 3; i++ {
		if _, err := c.Base(context.Background()); !errors.Is(err, errNoServer) {
			t.Fatalf("вызов %d: err = %v", i, err)
		}
	}
	if n := pings.Load(); n != 1 {
		t.Fatalf("пингов %d, ожидался один обход", n)
	}
	c.mu.Lock()
	c.baseFailedAt = time.Now().Add(-baseRetryDelay)
	c.mu.Unlock()
	if _, err := c.Base(context.Background()); !errors.Is(err, errNoServer) {
		t.Fatalf("после истечения задержки: err = %v", err)
	}
	if n := pings.Load(); n != 2 {
		t.Fatalf("пингов %d после повтора", n)
	}
}

// Parallel callers share one search round.
func TestBaseCollapsesParallelProbes(t *testing.T) {
	pings := apiStub(t)
	c := NewClient(&http.Client{Timeout: 5 * time.Second}, t.TempDir())
	var wg sync.WaitGroup
	results := make([]string, 6)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], _ = c.Base(context.Background())
		}(i)
	}
	wg.Wait()
	for i, base := range results {
		if base != fallbackServers[1] {
			t.Fatalf("вызов %d: base = %q", i, base)
		}
	}
	if n := pings.Load(); n != 1 {
		t.Fatalf("пингов недоступного сервера %d, ожидался один", n)
	}
}

func TestBaseRequestUsesLiveServer(t *testing.T) {
	apiStub(t)
	c := NewClient(&http.Client{Timeout: 5 * time.Second}, t.TempDir())
	var out json.RawMessage
	if err := c.Get(context.Background(), "ping", nil, &out); err != nil {
		t.Fatal(err)
	}
}

// A second 429 in a row is the server's answer, not a reason to keep waiting.
func TestRequest429ReturnsServerError(t *testing.T) {
	apiStub(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		w.Write([]byte(`{"success":false,"status":429,"error":"too many requests"}`))
	}))
	defer srv.Close()
	c := NewClient(&http.Client{Timeout: 5 * time.Second}, t.TempDir())
	c.base = srv.URL + "/"
	var apiErr *APIError
	err := c.Get(context.Background(), "releases", nil, &PageData{})
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || apiErr.Message != "too many requests" {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 2 {
		t.Fatalf("запросов %d, ожидалось 2", calls.Load())
	}
	// Отмена во время паузы прерывает её, а не ждёт истечения.
	c.base = srv.URL + "/"
	short, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := c.Get(short, "releases", nil, &PageData{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("запросов %d: после отмены не должно быть повтора", calls.Load())
	}
}
