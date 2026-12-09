package store

import (
	"encoding/json"

	"doramaw/internal/models"
)

// UpsertTitles writes a batch of titles in one transaction; every row is
// written with the same statement as UpsertTitle.
func (s *Store) UpsertTitles(titles []models.Title) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO titles(` + titleCols + `) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, original_name=excluded.original_name,
		overview=excluded.overview, poster_path=excluded.poster_path, backdrop_path=excluded.backdrop_path,
		first_air_date=excluded.first_air_date, last_air_date=excluded.last_air_date,
		status=excluded.status, countries=excluded.countries, genres=excluded.genres,
		adult=excluded.adult, vote_average=excluded.vote_average, vote_count=excluded.vote_count,
		seasons=excluded.seasons, episodes=excluded.episodes, updated_at=excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, t := range titles {
		if t.ID == "" || t.Name == "" {
			continue
		}
		countries, _ := json.Marshal(t.Countries)
		genres, _ := json.Marshal(t.Genres)
		if t.Countries == nil {
			countries = []byte("[]")
		}
		if t.Genres == nil {
			genres = []byte("[]")
		}
		if _, err := stmt.Exec(t.ID, t.Provider, providerID(t), t.Name, t.OriginalName, t.Overview, t.PosterPath, t.BackdropPath,
			t.FirstAirDate, t.LastAirDate, t.Status, string(countries), string(genres), boolInt(t.Adult),
			t.VoteAverage, t.VoteCount, t.Seasons, t.Episodes, NowStamp()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
