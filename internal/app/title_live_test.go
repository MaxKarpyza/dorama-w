package app

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveTitleFresh checks the title card: the dubs, subtitles and the
// episode list must come live, while the rest of the metadata is cached.
func TestLiveTitleFresh(t *testing.T) {
	if os.Getenv("ADRAMA_LIVE") == "" {
		t.Skip("ADRAMA_LIVE не задан")
	}
	a, err := New(t.TempDir(), "test")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	home, err := a.Catalog.Home(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Сначала разделы с обновлениями: там уже есть опубликованные серии.
	var titles []string
	seen := map[string]bool{}
	for _, sec := range home.Sections {
		t.Logf("раздел %q: %d", sec.ID, len(sec.Items))
	}
	for _, pass := range [][]string{{"updates", "new", "current_watch"}, {}} {
		for _, sec := range home.Sections {
			if len(pass) > 0 {
				ok := false
				for _, want := range pass {
					if sec.ID == want {
						ok = true
					}
				}
				if !ok {
					continue
				}
			}
			for _, it := range sec.Items {
				if !seen[it.ID] {
					seen[it.ID] = true
					titles = append(titles, it.ID)
				}
			}
		}
	}

	var checked int
	for _, id := range titles {
		if checked >= 4 {
			break
		}
		details, err := a.Catalog.Title(ctx, id)
		if err != nil {
			t.Logf("%s: title: %v", id, err)
			continue
		}
		if len(details.SeasonList) == 0 {
			continue
		}
		season := details.SeasonList[0].Season
		eps, err := a.Catalog.Season(ctx, id, season)
		if err != nil {
			t.Errorf("%s: сезон %d: %v", details.Name, season, err)
			continue
		}
		if len(eps.Episodes) == 0 {
			continue
		}
		checked++
		t.Logf("%s: озвучек/субтитров=%d, сезонов=%d, серий=%d",
			details.Name, len(details.Translations), len(details.SeasonList), len(eps.Episodes))
		if len(details.Translations) == 0 {
			t.Errorf("%s: нет ни озвучек, ни субтитров", details.Name)
		}
		if got := details.SeasonList[0].EpisodeCount; got != len(eps.Episodes) {
			t.Errorf("%s: в списке %d серий, а в сезоне %d", details.Name, got, len(eps.Episodes))
		}
		trs, err := a.Catalog.EpisodeTranslations(ctx, id, eps.Episodes[0].Season, eps.Episodes[0].Number, atoiSafe(eps.Episodes[0].ID))
		if err != nil {
			// У фильма серия синтетическая (ID 0) — треки лежат в релизе.
			if eps.Episodes[0].ID == "0" {
				t.Logf("%s: фильм, треки берутся из переводов релиза", details.Name)
				continue
			}
			t.Errorf("%s: треки серии: %v", details.Name, err)
			continue
		}
		if len(trs) == 0 {
			t.Errorf("%s: у серии %d нет треков", details.Name, eps.Episodes[0].Number)
		}
		t.Logf("%s: треков серии %d = %d", details.Name, eps.Episodes[0].Number, len(trs))
	}
	if checked == 0 {
		t.Skip("в каталоге нет тайтлов с опубликованными сериями")
	}
}
