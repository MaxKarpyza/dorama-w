package adrama

import (
	"context"
	"testing"
	"time"

	"doramaw/internal/models"
)

// TestLiveMultiCountries checks that a discover query with several countries
// merges results from every requested country (the /releases endpoint itself
// accepts a single country_id, so the provider aggregates).
func TestLiveMultiCountries(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	p := NewProvider(c)
	page, err := p.Discover(ctx, models.DiscoverQuery{
		Countries: []string{"Китай", "Япония"}, Page: 1, Sort: "rating",
	})
	if err != nil {
		t.Fatalf("multi discover: %v", err)
	}
	t.Logf("multi total=%d items=%d pages=%d", page.TotalResults, len(page.Items), page.TotalPages)
	counts := map[string]int{}
	for _, it := range page.Items {
		for _, name := range it.Countries {
			counts[name]++
		}
	}
	t.Logf("counts: %v", counts)
	if counts["Китай"] == 0 || counts["Япония"] == 0 {
		t.Fatalf("в выдаче нет одной из стран: %v", counts)
	}
}
