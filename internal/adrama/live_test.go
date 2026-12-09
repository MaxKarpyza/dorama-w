package adrama

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"doramaw/internal/models"
)

func liveClient(t *testing.T) *Client {
	t.Helper()
	if os.Getenv("ADRAMA_LIVE") == "" {
		t.Skip("ADRAMA_LIVE не задан")
	}
	return NewClient(&http.Client{Timeout: 30 * time.Second}, t.TempDir())
}

func TestLiveCatalog(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := NewProvider(c)
	home, err := p.Home(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(home) == 0 {
		t.Fatal("пустая главная")
	}
	t.Logf("секций: %d, первая: %s (%d)", len(home), home[0].Title, len(home[0].Items))
	if len(home[0].Items) == 0 {
		t.Fatal("нет элементов")
	}
	id := home[0].Items[0].ID
	d, err := p.Title(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("тайтл: %s, переводов: %d, сезонов: %d", d.Name, len(d.Translations), len(d.SeasonList))
	season, err := p.Season(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("серий: %d", len(season.Episodes))
	if len(season.Episodes) > 0 {
		tr, err := p.EpisodeTranslations(ctx, atoiID(season.Episodes[0].ID))
		if err != nil {
			t.Log(err)
		}
		for _, x := range tr {
			t.Logf("перевод %d %s: источников %d", x.ID, x.Title, len(x.Sources))
		}
	}
}

func atoiID(s string) int { n, _ := strconv.Atoi(s); return n }

func TestLiveFilters(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := NewProvider(c)
	tags, err := p.Tags(ctx, "romance")
	if err != nil {
		t.Fatal(err)
	}
	var bl int
	for _, tag := range tags {
		if tag.Name == "Гей-романтика" {
			bl = tag.ID
		}
	}
	if bl == 0 {
		t.Fatal("тег BL не найден")
	}
	page, err := p.Discover(ctx, models.DiscoverQuery{Tags: []int{bl}, Page: 1, Sort: "date_updated"})
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalResults == 0 || len(page.Items) == 0 {
		t.Fatal("BL-фильтр ничего не вернул")
	}
	t.Logf("BL: всего %d", page.TotalResults)

	cn, err := p.Discover(ctx, models.DiscoverQuery{Countries: []string{"Китай"}, Page: 1, Sort: "rating"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Китай: всего %d", cn.TotalResults)
	for _, it := range cn.Items[:min(3, len(cn.Items))] {
		if len(it.Countries) != 1 || it.Countries[0] != "Китай" {
			t.Fatalf("страна не совпала: %v", it.Countries)
		}
	}
}

// TestLiveListingShape checks what the local filter and pagination rely on:
// the share of 18+ releases and the fact that the server reports Total only on
// the first page (the provider keeps pagination going while pages come back
// full).
func TestLiveListingShape(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for page := 1; page <= 3; page++ {
		data, err := c.Releases(ctx, ListParams{Page: page, PerPage: 30, Sort: "date_updated"})
		if err != nil {
			t.Fatalf("страница %d: %v", page, err)
		}
		adult := 0
		for _, it := range data.Items {
			if it.Restrict >= 18 {
				adult++
			}
		}
		t.Logf("страница %d: total=%d items=%d 18+=%d", page, data.Total, len(data.Items), adult)
		if page > 1 && data.Total != 0 {
			t.Errorf("страница %d вернула total=%d", page, data.Total)
		}
	}
	first, err := c.Search(ctx, "дорама", 1)
	if err != nil {
		t.Fatalf("поиск: %v", err)
	}
	second, err := c.Search(ctx, "дорама", 2)
	if err != nil {
		t.Fatalf("поиск 2: %v", err)
	}
	// В отличие от /releases, поиск отдаёт total на каждой странице; за концом
	// выдачи items пуст.
	t.Logf("поиск: страница 1 total=%d items=%d, страница 2 total=%d items=%d",
		first.Total, len(first.Items), second.Total, len(second.Items))
	if len(first.Items) == 0 {
		t.Error("поиск ничего не вернул")
	}
}

func TestLiveCountryName(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	p := NewProvider(c)
	for _, name := range []string{"Япония", "Вьетнам", "Китай"} {
		page, err := p.Discover(ctx, models.DiscoverQuery{Countries: []string{name}, Page: 1, Sort: "date_updated"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := "<none>"
		if len(page.Items) > 0 {
			got = page.Items[0].Countries[0]
		}
		t.Logf("%s -> total=%d first=%s", name, page.TotalResults, got)
	}
}
