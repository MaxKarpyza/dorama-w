package store

import (
	"database/sql"
	"errors"
	"os"
	"time"

	"doramaw/internal/models"
)

// fileSelect joins the title and its episode progress so a library row knows
// whether the episode was watched and where playback stopped.
const fileSelect = `SELECT f.id, f.path, f.title_id, f.season, f.episode, f.size, f.mtime,
	f.duration_ms, f.width, f.height, f.vcodec, f.acodec, f.container, f.created_at, f.matched_by,
	COALESCE(t.name, ''), COALESCE(t.poster_path, ''),
	COALESCE(p.watched, 0), COALESCE(p.position_ms, 0), COALESCE(p.progress_updated_at, '')
	FROM local_files f LEFT JOIN titles t ON t.id = f.title_id
	LEFT JOIN episode_progress p ON p.title_id = f.title_id AND p.season = f.season AND p.episode = f.episode`

func scanFile(row rowScanner) (models.LocalFile, int64, error) {
	var f models.LocalFile
	var mtime int64
	var watched int
	err := row.Scan(&f.ID, &f.Path, &f.TitleID, &f.Season, &f.Episode, &f.Size, &mtime,
		&f.DurationMs, &f.Width, &f.Height, &f.VCodec, &f.ACodec, &f.Container, &f.CreatedAt,
		&f.MatchedBy, &f.TitleName, &f.PosterPath, &watched, &f.PositionMs, &f.ProgressUpdatedAt)
	f.Watched = watched != 0
	return f, mtime, err
}

// UpsertLocalFile inserts or updates a file row keyed by path. It returns the row id.
//
// One statement, no read-before-write: a scan and a finishing download may
// index the same path at once, and a separate SELECT would race on the insert.
// A new row with a title gets matched_by="download" right away. An existing
// row keeps matched_by and created_at; the scanner rewrites the former with
// AttachLocalFile when it matches the file.
func (s *Store) UpsertLocalFile(f models.LocalFile) (int64, error) {
	var mtime int64
	if info, err := os.Stat(f.Path); err == nil {
		mtime = info.ModTime().Unix()
		f.Size = info.Size()
	}
	matchedBy := f.TitleName
	if f.TitleID != "" {
		matchedBy = "download"
	}
	var id int64
	err := s.db.QueryRow(`INSERT INTO local_files(path,title_id,season,episode,size,mtime,duration_ms,
		width,height,vcodec,acodec,container,created_at,matched_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET
			title_id=excluded.title_id, season=excluded.season, episode=excluded.episode,
			size=excluded.size, mtime=excluded.mtime, duration_ms=excluded.duration_ms,
			width=excluded.width, height=excluded.height, vcodec=excluded.vcodec,
			acodec=excluded.acodec, container=excluded.container
		RETURNING id`,
		f.Path, f.TitleID, f.Season, f.Episode, f.Size, mtime, f.DurationMs, f.Width, f.Height,
		f.VCodec, f.ACodec, f.Container, NowStamp(), matchedBy).Scan(&id)
	return id, err
}

func (s *Store) LocalFiles() ([]models.LocalFile, error) {
	rows, err := s.db.Query(fileSelect + `
		ORDER BY f.created_at DESC, f.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LocalFile{}
	for rows.Next() {
		f, _, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		if f.TitleID != "" {
			f.ThumbURL = "/thumb/" + itoa64(f.ID)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	return string(b[i:])
}

func (s *Store) LocalFile(id int64) (*models.LocalFile, error) {
	row := s.db.QueryRow(fileSelect+` WHERE f.id=?`, id)
	f, _, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) LocalFileByPath(path string) (*models.LocalFile, error) {
	row := s.db.QueryRow(fileSelect+` WHERE f.path=?`, path)
	f, _, err := scanFile(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) LocalFilesForTitle(titleID string) ([]models.LocalFile, error) {
	rows, err := s.db.Query(fileSelect+`
		WHERE f.title_id=? ORDER BY f.season, f.episode, f.path`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.LocalFile{}
	for rows.Next() {
		f, _, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		f.ThumbURL = "/thumb/" + itoa64(f.ID)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) DeleteLocalFile(id int64) error {
	_, err := s.db.Exec(`DELETE FROM local_files WHERE id=?`, id)
	return err
}

func (s *Store) AttachLocalFile(id int64, titleID string, season, episode int, matchedBy string) error {
	_, err := s.db.Exec(`UPDATE local_files SET title_id=?, season=?, episode=?, matched_by=? WHERE id=?`,
		titleID, season, episode, matchedBy, id)
	return err
}

func (s *Store) Folders() ([]string, error) {
	rows, err := s.db.Query(`SELECT path FROM library_folders ORDER BY path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) AddFolder(path string) error {
	_, err := s.db.Exec(`INSERT INTO library_folders(path,added_at) VALUES(?,?)
		ON CONFLICT(path) DO NOTHING`, path, NowStamp())
	return err
}

func (s *Store) RemoveFolder(path string) error {
	_, err := s.db.Exec(`DELETE FROM library_folders WHERE path=?`, path)
	return err
}

// SetFolders replaces the watched folders list in one transaction.
func (s *Store) SetFolders(paths []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM library_folders`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO library_folders(path,added_at) VALUES(?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, p := range paths {
		if _, err := stmt.Exec(p, NowStamp()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetLocalFilePath rewrites the path of a local file row after the file has
// been moved on disk. mtime keeps the Unix timestamp of the file on disk.
func (s *Store) SetLocalFilePath(oldPath, newPath string) error {
	var mtime int64
	if info, err := os.Stat(newPath); err == nil {
		mtime = info.ModTime().Unix()
	} else {
		mtime = time.Now().Unix()
	}
	_, err := s.db.Exec(`UPDATE local_files SET path=?, mtime=? WHERE path=?`,
		newPath, mtime, oldPath)
	return err
}
