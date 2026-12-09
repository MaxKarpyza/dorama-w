package store

import (
	"database/sql"
	"errors"

	"doramaw/internal/models"
)

const subCols = `title_id, title_name, poster_path, translation_id, source_id, season,
	from_episode, max_quality, enabled, last_episode, created_at, updated_at,
	last_check_at, last_error`

func scanSub(row rowScanner) (models.Subscription, error) {
	var s models.Subscription
	err := row.Scan(&s.TitleID, &s.TitleName, &s.PosterPath, &s.TranslationID, &s.SourceID,
		&s.Season, &s.FromEpisode, &s.MaxQuality, &s.Enabled, &s.LastEpisode,
		&s.CreatedAt, &s.UpdatedAt, &s.LastCheckAt, &s.LastError)
	return s, err
}

func (s *Store) Subscriptions() ([]models.Subscription, error) {
	rows, err := s.db.Query(`SELECT ` + subCols + ` FROM subscriptions ORDER BY title_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Subscription{}
	for rows.Next() {
		sub, err := scanSub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Store) Subscription(titleID string) (*models.Subscription, error) {
	row := s.db.QueryRow(`SELECT `+subCols+` FROM subscriptions WHERE title_id=?`, titleID)
	sub, err := scanSub(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sub, nil
}

func (s *Store) SaveSubscription(sub models.Subscription) error {
	now := NowStamp()
	if sub.CreatedAt == "" {
		sub.CreatedAt = now
	}
	sub.UpdatedAt = now
	// The poll state (last_episode, last_check_at, last_error) is left alone:
	// a caller editing a subscription may carry zeroes there, the poller
	// writes these columns through SetSubscriptionCheck only.
	_, err := s.db.Exec(`INSERT INTO subscriptions(`+subCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(title_id) DO UPDATE SET
			title_name=excluded.title_name, poster_path=excluded.poster_path,
			translation_id=excluded.translation_id, source_id=excluded.source_id,
			season=excluded.season, from_episode=excluded.from_episode,
			max_quality=excluded.max_quality, enabled=excluded.enabled,
			updated_at=excluded.updated_at`,
		sub.TitleID, sub.TitleName, sub.PosterPath, sub.TranslationID, sub.SourceID, sub.Season,
		sub.FromEpisode, sub.MaxQuality, sub.Enabled, sub.LastEpisode, sub.CreatedAt,
		sub.UpdatedAt, sub.LastCheckAt, sub.LastError)
	return err
}

func (s *Store) DeleteSubscription(titleID string) error {
	_, err := s.db.Exec(`DELETE FROM subscriptions WHERE title_id=?`, titleID)
	return err
}

// SetSubscriptionCheck records the outcome of one poll.
func (s *Store) SetSubscriptionCheck(titleID, at string, lastEpisode int, errMsg string) error {
	_, err := s.db.Exec(`UPDATE subscriptions SET last_check_at=?, last_episode=?, last_error=?, updated_at=? WHERE title_id=?`,
		at, lastEpisode, errMsg, NowStamp(), titleID)
	return err
}

// JobForEpisode reports whether an episode is already queued or downloading.
func (s *Store) JobForEpisode(titleID string, episodeID int) (bool, error) {
	if episodeID <= 0 {
		return false, nil
	}
	var status string
	err := s.db.QueryRow(`SELECT status FROM download_jobs WHERE title_id=? AND episode_id=? ORDER BY created_at DESC LIMIT 1`,
		titleID, episodeID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch status {
	case models.StatusQueued, models.StatusProbing, models.StatusDownloading,
		models.StatusMuxing, models.StatusPaused:
		return true, nil
	}
	return false, nil
}
