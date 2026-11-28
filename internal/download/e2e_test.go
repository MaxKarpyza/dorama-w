package download

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"doramaw/internal/models"
	"doramaw/internal/store"
)

func TestDownloadHLSPlainAndAES(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not found")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not found")
	}

	dir := t.TempDir()
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	settings := models.DefaultSettings()
	settings.DownloadDir = outDir
	settings.MaxJobs = 1
	settings.SegmentsPerJob = 2
	settings.SpeedLimitKBps = 0
	settings.AutoResume = false

	run := func(name string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, name, args...)
		applyHidden(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}

	plainDir := filepath.Join(dir, "plain")
	aesDir := filepath.Join(dir, "aes")
	_ = os.MkdirAll(plainDir, 0o755)
	_ = os.MkdirAll(aesDir, 0o755)

	run(ffmpeg, "-hide_banner", "-y", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100", "-t", "3",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-f", "hls", "-hls_time", "1", "-hls_playlist_type", "vod",
		"-hls_segment_filename", filepath.Join(plainDir, "seg%03d.ts"),
		filepath.Join(plainDir, "index.m3u8"))

	key := make([]byte, 16)
	for i := range key {
		key[i] = byte(i)
	}
	if err := os.WriteFile(filepath.Join(aesDir, "enc.key"), key, 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer srv.Close()

	keyInfo := srv.URL + "/aes/enc.key\n" + filepath.Join(aesDir, "enc.key") + "\n000102030405060708090a0b0c0d0e0f\n"
	if err := os.WriteFile(filepath.Join(aesDir, "key_info.txt"), []byte(keyInfo), 0o644); err != nil {
		t.Fatal(err)
	}
	run(ffmpeg, "-hide_banner", "-y", "-f", "lavfi", "-i", "testsrc=size=160x120:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100", "-t", "2",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-c:a", "aac",
		"-f", "hls", "-hls_time", "1", "-hls_playlist_type", "vod",
		"-hls_key_info_file", filepath.Join(aesDir, "key_info.txt"),
		"-hls_segment_filename", filepath.Join(aesDir, "seg%03d.ts"),
		filepath.Join(aesDir, "index.m3u8"))

	manager := NewManager(st, func() models.Settings { return settings }, func(string, any) {})
	manager.Start(context.Background())
	defer manager.Stop()

	cases := []struct {
		name string
		url  string
		file string
	}{
		{"plain", srv.URL + "/plain/index.m3u8", "plain.mp4"},
		{"aes", srv.URL + "/aes/index.m3u8", "aes.mp4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			job, err := manager.Add(models.AddDownload{URL: tc.url, Label: tc.name})
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(90 * time.Second)
			var last *models.Job
			for time.Now().Before(deadline) {
				j, err := st.Job(job.ID)
				if err != nil {
					t.Fatal(err)
				}
				last = j
				if j != nil && (j.Status == models.StatusDone || j.Status == models.StatusFailed) {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
			if last == nil || last.Status != models.StatusDone {
				t.Fatalf("job did not finish: %+v", last)
			}
			info, err := os.Stat(last.OutputPath)
			if err != nil || info.Size() == 0 {
				t.Fatalf("output missing: %v", err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, ffprobe, "-v", "error", "-show_entries",
				"format=duration:stream=codec_type", "-of", "csv=p=0", last.OutputPath).Output()
			if err != nil {
				t.Fatalf("ffprobe: %v", err)
			}
			probeOut := strings.TrimSpace(string(out))
			if !strings.Contains(probeOut, "video") {
				t.Fatalf("no video stream in output:\n%s", probeOut)
			}
			if !strings.Contains(probeOut, "audio") {
				t.Fatalf("no audio stream in output:\n%s", probeOut)
			}
			if !strings.Contains(probeOut, "2.") && !strings.Contains(probeOut, "3.") {
				t.Fatalf("bad duration:\n%s", probeOut)
			}
		})
	}
}
