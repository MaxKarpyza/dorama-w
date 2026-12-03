package app

import (
	"context"
	"os"
	"testing"
	"time"

	"doramaw/internal/models"
)

// Live check: an episode whose host blocks the region must resolve and start
// downloading through a server-provided proxy.
func TestLiveQueueEpisodeProxy(t *testing.T) {
	if os.Getenv("ADRAMA_LIVE") == "" {
		t.Skip("ADRAMA_LIVE не задан")
	}
	dir := t.TempDir()
	a, err := New(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	settings := a.Settings()
	settings.DownloadDir = dir + "/downloads"
	settings.FFmpegPath = "ffmpeg"
	settings.FFprobePath = "ffprobe"
	a.SetSettings(settings)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	job, err := a.queueEpisode(ctx, queueRequest{
		TitleID: "adrama:66141", EpisodeID: 153830, Season: 1, Episode: 1, MaxQuality: 720,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("job %s proxy=%q url=%s", job.ID, job.Proxy, job.URL)
	if job.Proxy == "" {
		t.Fatal("источник разрешился без прокси")
	}

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		cur, err := a.Store.Job(job.ID)
		if err != nil || cur == nil {
			time.Sleep(time.Second)
			continue
		}
		switch cur.Status {
		case models.StatusDone:
			t.Logf("готово: %s", cur.OutputPath)
			return
		case models.StatusFailed:
			t.Fatalf("загрузка не удалась: %s", cur.Error)
		}
		if cur.BytesDone > 0 {
			t.Logf("скачано %d байт, статус %s", cur.BytesDone, cur.Status)
			_ = a.Downloads.Cancel(job.ID)
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("загрузка не началась за 90 секунд")
}
