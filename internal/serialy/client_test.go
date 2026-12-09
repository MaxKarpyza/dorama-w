package serialy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"
)

const verifyForm = `<html><body><form method="post"><input type="hidden" name="hg_token" value="T"></form></body></html>`

func TestGetPassesVisitorVerify(t *testing.T) {
	var mu sync.Mutex
	firstGet := true
	var getAt, postAt time.Time
	posts := 0
	var lastForm url.Values

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodPost {
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			posts++
			postAt = time.Now()
			lastForm = r.PostForm
			io.WriteString(w, `<html>ok</html>`)
			return
		}
		if firstGet {
			firstGet = false
			getAt = time.Now()
			w.Header().Set("Set-Cookie", "tvr_human=1; Path=/")
			io.WriteString(w, verifyForm)
			return
		}
		io.WriteString(w, `<html>ok</html>`)
	}))
	defer srv.Close()

	c := New(nil)
	c.base = srv.URL

	body, err := c.Get(context.Background(), "/korejskie-serialy/")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if string(body) != `<html>ok</html>` {
		t.Fatalf("unexpected body: %q", body)
	}
	if posts != 1 {
		t.Fatalf("expected exactly 1 verify POST, got %d", posts)
	}
	if lastForm.Get("hg_action") != "verify" || lastForm.Get("hg_human") != "1" || lastForm.Get("hg_token") != "T" {
		t.Fatalf("unexpected verify form: %v", lastForm)
	}
	if delta := postAt.Sub(getAt); delta < 2400*time.Millisecond {
		t.Fatalf("verify pause too short: %v", delta)
	}
	u, _ := url.Parse(srv.URL)
	if cookies := c.hc.Jar.Cookies(u); len(cookies) == 0 {
		t.Fatal("tvr_human cookie was not stored in jar")
	}
}

func TestGetVerifyNeverPasses(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, verifyForm)
	}))
	defer srv.Close()

	c := New(nil)
	c.base = srv.URL
	if _, err := c.Get(context.Background(), "/"); err == nil {
		t.Fatal("expected error for always-verify server, got nil")
	}
}

func TestGetSendsSiteReferer(t *testing.T) {
	var gotReferer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReferer = r.Header.Get("Referer")
		io.WriteString(w, `<html>ok</html>`)
	}))
	defer srv.Close()

	c := New(nil)
	c.base = srv.URL
	if _, err := c.Get(context.Background(), "/player/aloha/"); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotReferer != siteReferer {
		t.Fatalf("expected Referer %q, got %q", siteReferer, gotReferer)
	}
}
