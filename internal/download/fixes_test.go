package download

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

// TestFetchSegmentSendsSourceHeaders: сегменты защищённого источника должны
// уходить с Referer/Cookie и с Range.
func TestFetchSegmentSendsSourceHeaders(t *testing.T) {
	var referer, cookie, rng atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referer.Store(r.Header.Get("Referer"))
		cookie.Store(r.Header.Get("Cookie"))
		rng.Store(r.Header.Get("Range"))
		_, _ = w.Write([]byte("segment"))
	}))
	defer srv.Close()

	m := &Manager{client: srv.Client()}
	headers := map[string]string{"Referer": "https://player.example.com/", "Cookie": "sid=1"}
	dst := filepath.Join(t.TempDir(), "000000")
	if _, err := m.fetchSegment(context.Background(), headers, "", srv.URL+"/seg.m4s", 10, 19, nil, dst); err != nil {
		t.Fatal(err)
	}
	if referer.Load() != "https://player.example.com/" || cookie.Load() != "sid=1" {
		t.Fatalf("source headers missing: referer=%v cookie=%v", referer.Load(), cookie.Load())
	}
	if rng.Load() != "bytes=10-19" {
		t.Fatalf("range = %v", rng.Load())
	}
	if raw, err := os.ReadFile(dst); err != nil || string(raw) != "segment" {
		t.Fatalf("segment file: %q err=%v", raw, err)
	}
}

func TestReadAllLimitedRejectsOversize(t *testing.T) {
	if _, err := readAllLimited(strings.NewReader("12345"), 5); err != nil {
		t.Fatalf("body of exactly the limit must pass: %v", err)
	}
	if _, err := readAllLimited(strings.NewReader("123456"), 5); err == nil {
		t.Fatal("body larger than the limit must be an error, not a truncated segment")
	}
}

// TestDispatchTwiceStartsOneRunner: двойной Resume не даёт двух раннеров на id.
func TestDispatchTwiceStartsOneRunner(t *testing.T) {
	m, st, _ := newRemoveTestManager(t)
	makeJob(t, st, "dup-1", models.StatusQueued, "")
	m.dispatch("dup-1")
	m.dispatch("dup-1")
	m.mu.Lock()
	n := len(m.runners)
	m.mu.Unlock()
	if n != 1 {
		t.Fatalf("runners = %d, want 1", n)
	}
	m.Stop()
}

// TestAcquireRespectsMaxJobs: проверка и инкремент слота атомарны.
func TestAcquireRespectsMaxJobs(t *testing.T) {
	settings := models.DefaultSettings()
	settings.MaxJobs = 2
	m := NewManager(nil, func() models.Settings { return settings }, func(string, any) {})
	var wg sync.WaitGroup
	var got atomic.Int32
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Не занявшие слот ждут его, пока контекст не истечёт.
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			if m.acquire(ctx) {
				got.Add(1)
				time.Sleep(20 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
	if got.Load() > 2 {
		t.Fatalf("acquire let %d jobs through with MaxJobs=2", got.Load())
	}
}

// TestStringDuringDispatch: String читает карту раннеров под локом.
func TestStringDuringDispatch(t *testing.T) {
	m, st, _ := newRemoveTestManager(t)
	makeJob(t, st, "str-1", models.StatusQueued, "")
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = m.String()
		}()
	}
	for i := 0; i < 20; i++ {
		m.dispatch("str-1")
	}
	wg.Wait()
	m.Stop()
}

func TestFinalizeOverwriteKeepsOldFileOnFailure(t *testing.T) {
	outDir := t.TempDir()
	m := newFinalizeManager(t, outDir)
	final := filepath.Join(outDir, "Тест", "Тест - Серия 01.mp4")
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(final, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := &models.Job{ID: "j1", TitleName: "Тест", Season: 1, Episode: 1, Conflict: "overwrite"}
	p := &produced{VideoPath: filepath.Join(t.TempDir(), "missing.mp4"), FMP4: true, Progressive: true}
	if _, err := m.finalize(context.Background(), job, p, t.TempDir()); err == nil {
		t.Fatal("finalize must fail when the source is missing")
	}
	if raw, err := os.ReadFile(final); err != nil || string(raw) != "old" {
		t.Fatalf("old copy lost after a failed overwrite: %q err=%v", raw, err)
	}
}

func TestPickAudioPrefersRuRegardlessOfOrder(t *testing.T) {
	ru := dashRep{ID: "ru", Lang: "ru", Bandwidth: 96000}
	en := dashRep{ID: "en", Lang: "en", Bandwidth: 192000}
	for _, audio := range [][]dashRep{{en, ru}, {ru, en}} {
		got, ok := (&dashDoc{Audio: audio}).pickAudio("")
		if !ok || got.ID != "ru" {
			t.Fatalf("pickAudio(%v) = %q, want ru", audio, got.ID)
		}
	}
	got, ok := (&dashDoc{Audio: []dashRep{{ID: "low", Lang: "en", Bandwidth: 1}, {ID: "hi", Lang: "en", Bandwidth: 2}}}).pickAudio("")
	if !ok || got.ID != "hi" {
		t.Fatalf("without ru the widest band must win, got %q", got.ID)
	}
}

func TestSanitizeNameReservedNames(t *testing.T) {
	for in, want := range map[string]string{
		"CON": "CON_", "con": "con_", "Prn.": "Prn_", "AUX ": "AUX_", "nul": "nul_",
		"COM1": "COM1_", "com9.": "com9_", "LPT1": "LPT1_", "lpt9 ": "lpt9_",
		"CONSOLE": "CONSOLE", "COM10": "COM10", "Comfort": "Comfort",
	} {
		if got := sanitizeName(in); got != want {
			t.Errorf("sanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestURLExtIgnoresQuery(t *testing.T) {
	for in, want := range map[string]string{
		"https://cdn.example.com/file.mp4?Signature=abc&Expires=1": ".mp4",
		"https://cdn.example.com/path/file.MKV":                    ".mkv",
		"https://cdn.example.com/path/noext?x=.mp4":                "",
	} {
		if got := urlExt(in); got != want {
			t.Errorf("urlExt(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHandleFailureProbeTimeoutIsFailure(t *testing.T) {
	m, st, _ := newRemoveTestManager(t)
	makeJob(t, st, "f-1", models.StatusDownloading, "")
	job, _ := st.Job("f-1")

	m.handleFailure(job, &sourceTimeoutError{Err: context.DeadlineExceeded})
	if job.Status != models.StatusFailed || !strings.Contains(job.Error, "источник не ответил") {
		t.Fatalf("probe timeout: status=%s err=%q", job.Status, job.Error)
	}
	job, _ = st.Job("f-1")
	m.handleFailure(job, context.Canceled)
	if job.Status != models.StatusPaused || job.Error != "" {
		t.Fatalf("pause on cancel: status=%s err=%q", job.Status, job.Error)
	}
}

// TestRemoveWaitsForRunner: Remove не удаляет задачу из БД, пока раннер пишет.
func TestRemoveWaitsForRunner(t *testing.T) {
	m, st, _ := newRemoveTestManager(t)
	makeJob(t, st, "r-1", models.StatusDownloading, "")
	if err := st.ReplaceSegments("r-1", []store.Segment{{Index: 0, URL: "https://example.com/0.m4s", Status: "pending"}}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	m.mu.Lock()
	m.runners["r-1"] = &runner{c: &counters{}, cancel: cancel}
	m.mu.Unlock()
	go func() {
		defer close(stopped)
		<-ctx.Done()
		time.Sleep(300 * time.Millisecond)
		// Отметка сегмента после отмены: задача ещё должна существовать.
		if job, _ := st.Job("r-1"); job == nil {
			t.Error("job was deleted before its runner stopped")
		}
		m.mu.Lock()
		delete(m.runners, "r-1")
		m.mu.Unlock()
	}()

	if err := m.Remove("r-1", false); err != nil {
		t.Fatal(err)
	}
	<-stopped
	if job, _ := st.Job("r-1"); job != nil {
		t.Fatal("job must be removed after the runner stopped")
	}
	if segs, _ := st.Segments("r-1"); len(segs) != 0 {
		t.Fatalf("orphan segment rows: %d", len(segs))
	}
}

// TestDASHSegTotalCountsBothTracks: segTotal ставится один раз суммой видео+аудио.
func TestDASHSegTotalCountsBothTracks(t *testing.T) {
	mpd := `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static">
<Period duration="PT20S">
<AdaptationSet contentType="video"><Representation id="v1" bandwidth="1000000" width="640" height="360">
<SegmentTemplate media="$Number$.m4s" initialization="initv.mp4" startNumber="1" duration="10" timescale="1"/>
</Representation></AdaptationSet>
<AdaptationSet contentType="audio"><Representation id="a1" bandwidth="128000">
<SegmentTemplate media="a$Number$.m4s" initialization="inita.mp4" startNumber="1" duration="10" timescale="1"/>
</Representation></AdaptationSet>
</Period></MPD>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.mpd" {
			_, _ = w.Write([]byte(mpd))
			return
		}
		if r.Header.Get("Referer") == "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte("data"))
	}))
	defer srv.Close()

	m, _, dir := newRemoveTestManager(t)
	job := &models.Job{ID: "d-1", URL: srv.URL + "/manifest.mpd", Kind: "dash", Headers: map[string]string{"Referer": "https://player.example.com/"}}
	c := &counters{}
	if _, err := m.runDASH(context.Background(), job, c, filepath.Join(dir, "work")); err != nil {
		t.Fatal(err)
	}
	if got := c.segTotal.Load(); got != 4 {
		t.Fatalf("segTotal = %d, want 4 (2 video + 2 audio)", got)
	}
	if got := c.segDone.Load(); got != 4 {
		t.Fatalf("segDone = %d, want 4", got)
	}
}
