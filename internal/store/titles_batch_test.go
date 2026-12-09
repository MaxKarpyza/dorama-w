package store

import (
	"testing"

	"doramaw/internal/models"
)

func TestUpsertTitlesBatch(t *testing.T) {
	s := openTest(t)
	err := s.UpsertTitles([]models.Title{
		{ID: "adrama:1", Provider: "adrama", Name: "Первая", Countries: []string{"CN"}, Genres: []models.Genre{{Name: "Драма"}}, Adult: true},
		{ID: "adrama:2", Provider: "adrama", Name: "Вторая"},
		{ID: "", Name: "без id"},
		{ID: "adrama:3", Name: ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Пустой пакет — тоже успешная операция.
	if err := s.UpsertTitles(nil); err != nil {
		t.Fatalf("пустой пакет: %v", err)
	}
	for id, want := range map[string]bool{"adrama:1": true, "adrama:2": true, "adrama:3": false} {
		got, err := s.GetTitle(id)
		if err != nil || (got != nil) != want {
			t.Fatalf("%s: got=%v err=%v", id, got, err)
		}
	}
	first, _ := s.GetTitle("adrama:1")
	if !first.Adult || len(first.Countries) != 1 || len(first.Genres) != 1 {
		t.Fatalf("первая: %+v", first)
	}
	// Повторная запись обновляет карточку.
	if err := s.UpsertTitles([]models.Title{{ID: "adrama:2", Provider: "adrama", Name: "Вторая (обновлено)", Episodes: 12}}); err != nil {
		t.Fatal(err)
	}
	second, _ := s.GetTitle("adrama:2")
	if second.Name != "Вторая (обновлено)" || second.Episodes != 12 {
		t.Fatalf("вторая: %+v", second)
	}
}
