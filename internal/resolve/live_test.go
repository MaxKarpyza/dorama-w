package resolve

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"doramaw/internal/adrama"
)

func TestLiveResolve(t *testing.T) {
	if os.Getenv("ADRAMA_LIVE") == "" {
		t.Skip("ADRAMA_LIVE не задан")
	}
	hc := &http.Client{Timeout: 40 * time.Second}
	api := adrama.NewClient(hc, t.TempDir())
	r := New(api, hc)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	p := adrama.NewProvider(api)
	ok := false
	for _, rel := range []string{"66112", "66002", "67350"} {
		season, err := p.Season(ctx, rel, 0)
		if err != nil {
			t.Logf("release %s: %v", rel, err)
			continue
		}
		for _, ep := range season.Episodes {
			tr, err := p.EpisodeTranslations(ctx, atoi(ep.ID))
			if err != nil {
				t.Logf("эпизод %s: %v", ep.ID, err)
				continue
			}
			for _, x := range tr {
				for _, src := range x.Sources {
					media, err := r.Resolve(ctx, Request{SourceID: src.SourceID, URL: src.URL, LinkID: src.LinkID,
						EpisodeID: src.EpisodeID, ReleaseID: atoi(rel), TranslationID: x.ID, Action: "download"})
					if err != nil {
						t.Logf("rel %s ep %s источник %s: %v", rel, ep.ID, src.SourceName, err)
						time.Sleep(1200 * time.Millisecond)
						continue
					}
					t.Logf("OK rel %s ep %s источник %s: %d ссылок", rel, ep.ID, src.SourceName, len(media))
					for _, m := range media {
						t.Logf("  %dp %s %s", m.Quality, m.Kind, m.URL)
					}
					ok = true
					time.Sleep(1200 * time.Millisecond)
				}
			}
		}
	}
	if !ok {
		t.Fatal("ни один источник не разрешился")
	}
	t.Fatal("ни один источник не разрешился")
}

func atoi(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
	}
	return n
}

func TestLiveSource(t *testing.T) {
	raw := os.Getenv("ADRAMA_URL")
	if raw == "" {
		t.Skip("ADRAMA_URL не задан")
	}
	hc := &http.Client{Timeout: 40 * time.Second}
	api := adrama.NewClient(hc, t.TempDir())
	r := New(api, hc)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	sid := atoi(os.Getenv("ADRAMA_SOURCE_ID"))
	rel := atoi(os.Getenv("ADRAMA_RELEASE_ID"))
	ep := atoi(os.Getenv("ADRAMA_EPISODE_ID"))
	tr := atoi(os.Getenv("ADRAMA_TRANSLATION_ID"))
	media, err := r.Resolve(ctx, Request{SourceID: sid, URL: raw, ReleaseID: rel,
		EpisodeID: ep, TranslationID: tr, Action: "download"})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range media {
		t.Logf("%dp %s %s", m.Quality, m.Kind, m.URL)
	}
	if len(media) == 0 {
		t.Fatal("нет ссылок")
	}
}
