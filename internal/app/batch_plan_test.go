package app

import (
	"testing"

	"doramaw/internal/models"
)

func refsFixture() map[int][]models.Episode {
	return map[int][]models.Episode{
		1: {
			{ID: "10002", Season: 1, Number: 2},
			{ID: "10001", Season: 1, Number: 1},
			{ID: "10003", Season: 1, Number: 3},
		},
		2: {
			{ID: "20002", Season: 2, Number: 2},
			{ID: "20001", Season: 2, Number: 1},
		},
	}
}

func TestPlanBatchAllSeasons(t *testing.T) {
	plan := planBatch(refsFixture(), []int{1, 2}, nil)
	want := []batchItem{
		{Season: 1, Number: 1, EpisodeID: 10001},
		{Season: 1, Number: 2, EpisodeID: 10002},
		{Season: 1, Number: 3, EpisodeID: 10003},
		{Season: 2, Number: 1, EpisodeID: 20001},
		{Season: 2, Number: 2, EpisodeID: 20002},
	}
	if len(plan) != len(want) {
		t.Fatalf("plan length = %d, want %d", len(plan), len(want))
	}
	for i, w := range want {
		if plan[i] != w {
			t.Errorf("plan[%d] = %+v, want %+v", i, plan[i], w)
		}
	}
}

func TestPlanBatchFilteredNumbers(t *testing.T) {
	plan := planBatch(refsFixture(), []int{2}, []int{2})
	want := []batchItem{{Season: 2, Number: 2, EpisodeID: 20002}}
	if len(plan) != 1 || plan[0] != want[0] {
		t.Fatalf("plan = %+v, want %+v", plan, want)
	}
}

func TestPlanBatchUnknownSeason(t *testing.T) {
	if plan := planBatch(refsFixture(), []int{3}, nil); len(plan) != 0 {
		t.Fatalf("plan for unknown season = %+v, want empty", plan)
	}
}
