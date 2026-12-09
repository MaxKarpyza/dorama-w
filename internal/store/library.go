package store

import (
	"database/sql"
	"errors"
	"strconv"

	"doramaw/internal/models"
)

func (s *Store) MarkEpisode(titleID string, season, episode int, watched bool) error {
	watchedAt := ""
	if watched {
		watchedAt = NowStamp()
	}
	_, err := s.db.Exec(`INSERT INTO episode_progress(title_id,season,episode,watched,position_ms,duration_ms,watched_at,progress_updated_at)
		VALUES(?,?,?,?,0,0,?,?)
		ON CONFLICT(title_id,season,episode) DO UPDATE SET watched=excluded.watched,
		watched_at=excluded.watched_at, progress_updated_at=excluded.progress_updated_at`, titleID, season, episode, boolInt(watched), watchedAt, NowStamp())
	return err
}

func (s *Store) SetPosition(titleID string, season, episode int, positionMs, durationMs int64) error {
	_, err := s.db.Exec(`INSERT INTO episode_progress(title_id,season,episode,watched,position_ms,duration_ms,watched_at,progress_updated_at)
		VALUES(?,?,?,0,?,?,'',?)
		ON CONFLICT(title_id,season,episode) DO UPDATE SET position_ms=excluded.position_ms,
		duration_ms=excluded.duration_ms, progress_updated_at=excluded.progress_updated_at`, titleID, season, episode, positionMs, durationMs, NowStamp())
	return err
}

// ResetProgress drops all watching history of a title: watched marks and
// saved playback positions.
func (s *Store) ResetProgress(titleID string) error {
	_, err := s.db.Exec(`DELETE FROM episode_progress WHERE title_id=?`, titleID)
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
		WHERE title_id=? ORDER BY progress_updated_at DESC, season DESC, episode DESC LIMIT 1`, titleID)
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
