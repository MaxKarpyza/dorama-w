package store

import (
	"database/sql"
	"errors"
	"strconv"

	"doramaw/internal/models"
)

func (s *Store) GetEntry(titleID string) (*models.LibraryEntry, error) {
	row := s.db.QueryRow(`SELECT title_id, status, rating, favorite, note, added_at, updated_at
		FROM library_entries WHERE title_id=?`, titleID)
	e, err := scanEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if t, _ := s.GetTitle(titleID); t != nil {
		e.Title = t
	}
	return &e, nil
}

func scanEntry(row rowScanner) (models.LibraryEntry, error) {
	var e models.LibraryEntry
	var fav int
	err := row.Scan(&e.TitleID, &e.Status, &e.Rating, &fav, &e.Note, &e.AddedAt, &e.UpdatedAt)
	e.Favorite = fav != 0
	return e, err
}

func (s *Store) Entries() ([]models.LibraryEntry, error) {
	rows, err := s.db.Query(`SELECT title_id, status, rating, favorite, note, added_at, updated_at
		FROM library_entries ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LibraryEntry{}
	ids := []string{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
		ids = append(ids, e.TitleID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	titles, err := s.TitlesByIDs(ids)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if t, ok := titles[out[i].TitleID]; ok {
			tt := t
			out[i].Title = &tt
		}
	}
	return out, nil
}

func (s *Store) ensureEntry(titleID string) error {
	now := NowStamp()
	_, err := s.db.Exec(`INSERT INTO library_entries(title_id,status,rating,favorite,note,added_at,updated_at)
		VALUES(?, 'planned', 0, 0, '', ?, ?)
		ON CONFLICT(title_id) DO NOTHING`, titleID, now, now)
	return err
}

func (s *Store) SetStatus(titleID, status string) (*models.LibraryEntry, error) {
	if err := s.ensureEntry(titleID); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`UPDATE library_entries SET status=?, updated_at=? WHERE title_id=?`,
		status, NowStamp(), titleID)
	if err != nil {
		return nil, err
	}
	return s.GetEntry(titleID)
}

func (s *Store) SetRating(titleID string, rating int) (*models.LibraryEntry, error) {
	if rating < 0 {
		rating = 0
	}
	if rating > 10 {
		rating = 10
	}
	if err := s.ensureEntry(titleID); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`UPDATE library_entries SET rating=?, updated_at=? WHERE title_id=?`,
		rating, NowStamp(), titleID)
	if err != nil {
		return nil, err
	}
	return s.GetEntry(titleID)
}

func (s *Store) SetNote(titleID, note string) (*models.LibraryEntry, error) {
	if err := s.ensureEntry(titleID); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`UPDATE library_entries SET note=?, updated_at=? WHERE title_id=?`,
		note, NowStamp(), titleID)
	if err != nil {
		return nil, err
	}
	return s.GetEntry(titleID)
}

func (s *Store) ToggleFavorite(titleID string) (*models.LibraryEntry, error) {
	if err := s.ensureEntry(titleID); err != nil {
		return nil, err
	}
	_, err := s.db.Exec(`UPDATE library_entries SET favorite = 1 - favorite, updated_at=? WHERE title_id=?`,
		NowStamp(), titleID)
	if err != nil {
		return nil, err
	}
	return s.GetEntry(titleID)
}

func (s *Store) RemoveEntry(titleID string) error {
	_, err := s.db.Exec(`DELETE FROM library_entries WHERE title_id=?`, titleID)
	return err
}

func (s *Store) MarkEpisode(titleID string, season, episode int, watched bool) error {
	watchedAt := ""
	if watched {
		watchedAt = NowStamp()
	}
	_, err := s.db.Exec(`INSERT INTO episode_progress(title_id,season,episode,watched,position_ms,duration_ms,watched_at)
		VALUES(?,?,?,?,0,0,?)
		ON CONFLICT(title_id,season,episode) DO UPDATE SET watched=excluded.watched,
		watched_at=excluded.watched_at`, titleID, season, episode, boolInt(watched), watchedAt)
	return err
}

func (s *Store) SetPosition(titleID string, season, episode int, positionMs, durationMs int64) error {
	_, err := s.db.Exec(`INSERT INTO episode_progress(title_id,season,episode,watched,position_ms,duration_ms,watched_at)
		VALUES(?,?,?,0,?,?,'')
		ON CONFLICT(title_id,season,episode) DO UPDATE SET position_ms=excluded.position_ms,
		duration_ms=excluded.duration_ms`, titleID, season, episode, positionMs, durationMs)
	return err
}

func (s *Store) GetProgress(titleID string) (models.Progress, error) {
	p := models.Progress{TitleID: titleID}
	var total int
	_ = s.db.QueryRow(`SELECT episodes FROM titles WHERE id=?`, titleID).Scan(&total)
	p.TotalEpisodes = total

	_ = s.db.QueryRow(`SELECT COUNT(*) FROM episode_progress WHERE title_id=? AND watched=1`, titleID).
		Scan(&p.WatchedEpisodes)

	row := s.db.QueryRow(`SELECT season, episode, position_ms, duration_ms FROM episode_progress
		WHERE title_id=? ORDER BY season DESC, episode DESC LIMIT 1`, titleID)
	if err := row.Scan(&p.LastSeason, &p.LastEpisode, &p.PositionMs, &p.DurationMs); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	return p, nil
}

func (s *Store) WatchedEpisodes(titleID string) (map[string]bool, error) {
	rows, err := s.db.Query(`SELECT season, episode FROM episode_progress WHERE title_id=? AND watched=1`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var season, episode int
		if err := rows.Scan(&season, &episode); err != nil {
			return nil, err
		}
		out[epKey(season, episode)] = true
	}
	return out, rows.Err()
}

func epKey(season, episode int) string {
	return strconv.Itoa(season) + ":" + strconv.Itoa(episode)
}

// Sources

func (s *Store) Sources(titleID string, season, episode int) ([]models.Source, error) {
	rows, err := s.db.Query(`SELECT id, title_id, season, episode, kind, label, url, priority,
		created_at, last_ok_at, fail_count FROM sources
		WHERE title_id=? AND season=? AND episode=? ORDER BY priority DESC, id ASC`,
		titleID, season, episode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Source{}
	for rows.Next() {
		var src models.Source
		if err := rows.Scan(&src.ID, &src.TitleID, &src.Season, &src.Episode, &src.Kind, &src.Label,
			&src.URL, &src.Priority, &src.CreatedAt, &src.LastOKAt, &src.FailCount); err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func (s *Store) SaveSource(in models.SourceInput) (*models.Source, error) {
	if in.Kind == "" {
		in.Kind = "voice"
	}
	if in.Label == "" {
		in.Label = "Источник"
	}
	var id int64
	err := s.db.QueryRow(`SELECT id FROM sources WHERE title_id=? AND season=? AND episode=? AND url=?`,
		in.TitleID, in.Season, in.Episode, in.URL).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := s.db.Exec(`INSERT INTO sources(title_id,season,episode,kind,label,url,priority,created_at)
			VALUES(?,?,?,?,?,?,?,?)`, in.TitleID, in.Season, in.Episode, in.Kind, in.Label, in.URL, in.Priority, NowStamp())
		if err != nil {
			return nil, err
		}
		id, _ = res.LastInsertId()
	} else if err != nil {
		return nil, err
	} else {
		if _, err := s.db.Exec(`UPDATE sources SET kind=?, label=?, priority=? WHERE id=?`,
			in.Kind, in.Label, in.Priority, id); err != nil {
			return nil, err
		}
	}
	row := s.db.QueryRow(`SELECT id, title_id, season, episode, kind, label, url, priority,
		created_at, last_ok_at, fail_count FROM sources WHERE id=?`, id)
	var src models.Source
	if err := row.Scan(&src.ID, &src.TitleID, &src.Season, &src.Episode, &src.Kind, &src.Label,
		&src.URL, &src.Priority, &src.CreatedAt, &src.LastOKAt, &src.FailCount); err != nil {
		return nil, err
	}
	return &src, nil
}

func (s *Store) DeleteSource(id int64) error {
	_, err := s.db.Exec(`DELETE FROM sources WHERE id=?`, id)
	return err
}

func (s *Store) TouchSource(id int64, ok bool) {
	if ok {
		_, _ = s.db.Exec(`UPDATE sources SET last_ok_at=?, fail_count=0 WHERE id=?`, NowStamp(), id)
		return
	}
	_, _ = s.db.Exec(`UPDATE sources SET fail_count=fail_count+1 WHERE id=?`, id)
}

// Collections

type Collection struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	CreatedAt string         `json:"createdAt"`
	Titles    []models.Title `json:"titles"`
}

func (s *Store) Collections() ([]Collection, error) {
	rows, err := s.db.Query(`SELECT id, name, created_at FROM collections ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		var c Collection
		if err := rows.Scan(&c.ID, &c.Name, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) CreateCollection(name string) (Collection, error) {
	res, err := s.db.Exec(`INSERT INTO collections(name,created_at) VALUES(?,?)`, name, NowStamp())
	if err != nil {
		return Collection{}, err
	}
	id, _ := res.LastInsertId()
	return Collection{ID: id, Name: name, CreatedAt: NowStamp()}, nil
}

func (s *Store) DeleteCollection(id int64) error {
	_, err := s.db.Exec(`DELETE FROM collections WHERE id=?`, id)
	return err
}

func (s *Store) AddToCollection(collectionID int64, titleID string) error {
	_, err := s.db.Exec(`INSERT INTO collection_items(collection_id,title_id,added_at) VALUES(?,?,?)
		ON CONFLICT DO NOTHING`, collectionID, titleID, NowStamp())
	return err
}

func (s *Store) RemoveFromCollection(collectionID int64, titleID string) error {
	_, err := s.db.Exec(`DELETE FROM collection_items WHERE collection_id=? AND title_id=?`, collectionID, titleID)
	return err
}
