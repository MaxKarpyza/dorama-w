package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"doramaw/internal/models"
	"doramaw/internal/resolve"
)

// TestLiveDownload exercises the whole path: catalog -> episode sources ->
// extraction scenario -> queue -> file on disk. Requires network and ffmpeg.
func TestLiveDownload(t *testing.T) {
	if os.Getenv("ADRAMA_LIVE") == "" {
		t.Skip("ADRAMA_LIVE не задан")
	}
	dir := t.TempDir()
	a, err := New(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	a.Downloads.Start(ctx)

	home, err := a.Catalog.Home(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var titles []models.Title
	seen := map[string]bool{}
	for _, sec := range home.Sections {
		// "updates" и "new" содержат вышедшие серии — пробуем их первыми.
		if sec.ID != "updates" && sec.ID != "new" && sec.ID != "current_watch" {
			continue
		}
		for _, it := range sec.Items {
			if !seen[it.ID] {
				seen[it.ID] = true
				titles = append(titles, it)
			}
		}
	}
	for _, sec := range home.Sections {
		for _, it := range sec.Items {
			if !seen[it.ID] {
				seen[it.ID] = true
				titles = append(titles, it)
			}
		}
	}
	if len(titles) > 25 {
		titles = titles[:25]
	}
	t.Logf("каталог: %d секций, пробуем %d тайтлов", len(home.Sections), len(titles))

	for _, title := range titles {
		season, err := a.Catalog.Season(ctx, title.ID, 0)
		if err != nil || len(season.Episodes) == 0 {
			t.Logf("%s: нет серий (%v)", title.Name, err)
			continue
		}
		for _, ep := range season.Episodes[:min(2, len(season.Episodes))] {
			trs, err := a.Catalog.EpisodeTranslations(ctx, title.ID, ep.Season, ep.Number, atoiSafe(ep.ID))
			if err != nil {
				continue
			}
			for _, tr := range trs {
				for _, src := range tr.Sources {
					t.Logf("%s S%dE%d: %s / %s", title.Name, ep.Season, ep.Number, tr.Title, src.SourceName)
					media, err := a.Resolver.Resolve(ctx, resolve.Request{
						SourceID: src.SourceID, URL: src.URL, LinkID: src.LinkID,
						EpisodeID: src.EpisodeID, ReleaseID: releaseID(title.ID),
						TranslationID: tr.ID, Action: "download",
					})
					if err != nil {
						t.Logf("  ошибка: %v", err)
						time.Sleep(1500 * time.Millisecond)
						continue
					}
					best := bestMedia(media, 1080)
					t.Logf("  нашли %dp %s %s", best.Quality, best.Kind, best.URL)
					job, err := a.Downloads.Add(models.AddDownload{
						URL: best.URL, Kind: best.Kind, Headers: best.Headers,
						TitleID: title.ID, Season: ep.Season, Episode: ep.Number,
						Label:   episodeLabel(ep.Season, ep.Number, tr, src),
						Variant: models.Variant{ID: "auto", Kind: best.Kind, URL: best.URL, Height: best.Quality},
					})
					if err != nil {
						t.Logf("  очередь: %v", err)
						continue
					}
					if out := waitJob(t, a, job.ID, 12*time.Minute); out != "" {
						st, _ := os.Stat(out)
						t.Logf("ГОТОВО: %s (%d МБ)", out, st.Size()>>20)
						return
					}
					t.Logf("  загрузка не удалась, пробуем дальше")
				}
			}
		}
	}
	t.Fatal("не удалось скачать ни одной серии")
}

func waitJob(t *testing.T, a *App, id string, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := ""
	for time.Now().Before(deadline) {
		j, err := a.Store.Job(id)
		if err == nil && j != nil {
			if j.Status != last {
				t.Logf("  статус: %s %s", j.Status, j.Error)
				last = j.Status
			}
			switch j.Status {
			case models.StatusDone:
				return j.OutputPath
			case models.StatusFailed, models.StatusCancelled:
				return ""
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Log("  таймаут загрузки")
	return ""
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = filepath.Join
