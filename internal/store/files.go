package store

import (
	"database/sql"
	"errors"
	"os"
	"time"

	"doramaw/internal/models"
)

const fileCols = `id, path, title_id, season, episode, size, mtime, duration_ms, width, height,
	vcodec, acodec, container, created_at, matched_by`

func scanFile(row rowScanner) (models.LocalFile, int64, error) {
	var f models.LocalFile
	var mtime int64
	err := row.Scan(&f.ID, &f.Path, &f.TitleID, &f.Season, &f.Episode, &f.Size, &mtime,
		&f.DurationMs, &f.Width, &f.Height, &f.VCodec, &f.ACodec, &f.Container, &f.CreatedAt,
		&f.TitleName, &f.PosterPath)
	return f, mtime, err
}

// UpsertLocalFile inserts or updates a file row keyed by path. It returns the row id.
func (s *Store) UpsertLocalFile(f models.LocalFile) (int64, error) {
	var mtime int64
	if info, err := os.Stat(f.Path); err == nil {
		mtime = info.ModTime().Unix()
		f.Size = info.Size()
	}
	var existing int64
	err := s.db.QueryRow(`SELECT id FROM local_files WHERE path=?`, f.Path).Scan(&existing)
	if errors.Is(err, sql.ErrNoRows) {
		res, err := s.db.Exec(`INSERT INTO local_files(path,title_id,season,episode,size,mtime,duration_ms,
			width,height,vcodec,acodec,container,created_at,matched_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			f.Path, f.TitleID, f.Season, f.Episode, f.Size, mtime, f.DurationMs, f.Width, f.Height,
			f.VCodec, f.ACodec, f.Container, NowStamp(), f.TitleName)
		if err != nil {
			return 0, err
		}
		id, _ := res.LastInsertId()
		if f.TitleID != "" {
			_ = s.AttachLocalFile(id, f.TitleID, f.Season, f.Episode, "download")
		}
		return id, nil
	}
	if err != nil {
		return 0, err
	}
	_, err = s.db.Exec(`UPDATE local_files SET title_id=?, season=?, episode=?, size=?, mtime=?,
		duration_ms=?, width=?, height=?, vcodec=?, acodec=?, container=? WHERE id=?`,
		f.TitleID, f.Season, f.Episode, f.Size, mtime, f.DurationMs, f.Width, f.Height,
		f.VCodec, f.ACodec, f.Container, existing)
	return existing, err
}

func (s *Store) LocalFiles() ([]models.LocalFile, error) {
	rows, err := s.db.Query(`SELECT f.id, f.path, f.title_id, f.season, f.episode, f.size, f.mtime,
		f.duration_ms, f.width, f.height, f.vcodec, f.acodec, f.container, f.created_at,
		COALESCE(t.name, ''), COALESCE(t.poster_path, '') FROM local_files f LEFT JOIN titles t ON t.id = f.title_id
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
	row := s.db.QueryRow(`SELECT f.id, f.path, f.title_id, f.season, f.episode, f.size, f.mtime,
		f.duration_ms, f.width, f.height, f.vcodec, f.acodec, f.container, f.created_at,
		COALESCE(t.name, ''), COALESCE(t.poster_path, '') FROM local_files f LEFT JOIN titles t ON t.id = f.title_id WHERE f.id=?`, id)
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
	row := s.db.QueryRow(`SELECT f.id, f.path, f.title_id, f.season, f.episode, f.size, f.mtime,
		f.duration_ms, f.width, f.height, f.vcodec, f.acodec, f.container, f.created_at,
		COALESCE(t.name, ''), COALESCE(t.poster_path, '') FROM local_files f LEFT JOIN titles t ON t.id = f.title_id WHERE f.path=?`, path)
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
	rows, err := s.db.Query(`SELECT f.id, f.path, f.title_id, f.season, f.episode, f.size, f.mtime,
		f.duration_ms, f.width, f.height, f.vcodec, f.acodec, f.container, f.created_at,
		COALESCE(t.name, ''), COALESCE(t.poster_path, '') FROM local_files f LEFT JOIN titles t ON t.id = f.title_id
		WHERE f.title_id=? ORDER BY f.season, f.episode`, titleID)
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
