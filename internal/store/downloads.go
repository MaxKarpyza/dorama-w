package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"doramaw/internal/models"
)

const jobCols = `id, title_id, title_name, season, episode, label, url, kind, variant_id, variant_json,
	status, error, bytes_done, bytes_total, speed_bps, segments_done, segments_total, output_path,
	created_at, updated_at, headers_json, episode_id, proxy, translation, conflict`

func scanJob(row rowScanner) (models.Job, error) {
	var j models.Job
	var variantJSON, headersJSON string
	err := row.Scan(&j.ID, &j.TitleID, &j.TitleName, &j.Season, &j.Episode, &j.Label, &j.URL, &j.Kind,
		&j.VariantID, &variantJSON, &j.Status, &j.Error, &j.BytesDone, &j.BytesTotal, &j.SpeedBps,
		&j.SegmentsDone, &j.SegmentsTotal, &j.OutputPath, &j.CreatedAt, &j.UpdatedAt,
		&headersJSON, &j.EpisodeID, &j.Proxy, &j.Translation, &j.Conflict)
	if err == nil && variantJSON != "" {
		_ = json.Unmarshal([]byte(variantJSON), &j.Variant)
	}
	if err == nil && headersJSON != "" {
		_ = json.Unmarshal([]byte(headersJSON), &j.Headers)
	}
	return j, err
}

func (s *Store) CreateJob(j models.Job) error {
	now := NowStamp()
	variantJSON, _ := json.Marshal(j.Variant)
	headersJSON, _ := json.Marshal(j.Headers)
	_, err := s.db.Exec(`INSERT INTO download_jobs(`+jobCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.ID, j.TitleID, j.TitleName, j.Season, j.Episode, j.Label, j.URL, j.Kind, j.VariantID,
		string(variantJSON), j.Status, j.Error, j.BytesDone, j.BytesTotal, j.SpeedBps, j.SegmentsDone,
		j.SegmentsTotal, j.OutputPath, now, now, string(headersJSON), j.EpisodeID, j.Proxy,
		j.Translation, j.Conflict)
	return err
}

func (s *Store) UpdateJob(j models.Job) error {
	variantJSON, _ := json.Marshal(j.Variant)
	_, err := s.db.Exec(`UPDATE download_jobs SET status=?, error=?, bytes_done=?, bytes_total=?,
		speed_bps=?, segments_done=?, segments_total=?, output_path=?, title_id=?, title_name=?,
		season=?, episode=?, label=?, kind=?, variant_id=?, variant_json=?, proxy=?, updated_at=?,
		translation=?, conflict=? WHERE id=?`,
		j.Status, j.Error, j.BytesDone, j.BytesTotal, j.SpeedBps, j.SegmentsDone, j.SegmentsTotal,
		j.OutputPath, j.TitleID, j.TitleName, j.Season, j.Episode, j.Label, j.Kind, j.VariantID,
		string(variantJSON), j.Proxy, NowStamp(), j.Translation, j.Conflict, j.ID)
	return err
}

func (s *Store) SetJobStatus(id, status, errMsg string) error {
	_, err := s.db.Exec(`UPDATE download_jobs SET status=?, error=?, updated_at=? WHERE id=?`,
		status, errMsg, NowStamp(), id)
	return err
}

func (s *Store) SetJobProgress(id string, bytesDone, bytesTotal, speed int64, segDone, segTotal int) error {
	_, err := s.db.Exec(`UPDATE download_jobs SET bytes_done=?, bytes_total=?, speed_bps=?,
		segments_done=?, segments_total=?, updated_at=? WHERE id=?`,
		bytesDone, bytesTotal, speed, segDone, segTotal, NowStamp(), id)
	return err
}

func (s *Store) SetJobEpisode(id string, episodeID int) error {
	_, err := s.db.Exec(`UPDATE download_jobs SET episode_id=?, updated_at=? WHERE id=?`,
		episodeID, NowStamp(), id)
	return err
}

func (s *Store) SetJobOutput(id, path string) error {
	_, err := s.db.Exec(`UPDATE download_jobs SET output_path=?, updated_at=? WHERE id=?`,
		path, NowStamp(), id)
	return err
}

func (s *Store) Job(id string) (*models.Job, error) {
	row := s.db.QueryRow(`SELECT `+jobCols+` FROM download_jobs WHERE id=?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (s *Store) Jobs() ([]models.Job, error) {
	rows, err := s.db.Query(`SELECT ` + jobCols + ` FROM download_jobs ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) UnfinishedJobs() ([]models.Job, error) {
	rows, err := s.db.Query(`SELECT ` + jobCols + ` FROM download_jobs
		WHERE status IN ('queued','probing','downloading','muxing') ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) DeleteJob(id string) error {
	if _, err := s.db.Exec(`DELETE FROM download_segments WHERE job_id=?`, id); err != nil {
		return err
	}
	_, err := s.db.Exec(`DELETE FROM download_jobs WHERE id=?`, id)
	return err
}

type Segment struct {
	Index      int
	URL        string
	RangeStart int64
	RangeEnd   int64
	Bytes      int64
	Status     string
}

func (s *Store) ReplaceSegments(jobID string, segments []Segment) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM download_segments WHERE job_id=?`, jobID); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO download_segments(job_id,idx,url,range_start,range_end,bytes,status)
		VALUES(?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, seg := range segments {
		status := seg.Status
		if status == "" {
			status = "pending"
		}
		if _, err := stmt.Exec(jobID, seg.Index, seg.URL, seg.RangeStart, seg.RangeEnd, seg.Bytes, status); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Segments(jobID string) ([]Segment, error) {
	rows, err := s.db.Query(`SELECT idx, url, range_start, range_end, bytes, status
		FROM download_segments WHERE job_id=? ORDER BY idx ASC`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Segment{}
	for rows.Next() {
		var seg Segment
		if err := rows.Scan(&seg.Index, &seg.URL, &seg.RangeStart, &seg.RangeEnd, &seg.Bytes, &seg.Status); err != nil {
			return nil, err
		}
		out = append(out, seg)
	}
	return out, rows.Err()
}

func (s *Store) MarkSegment(jobID string, index int, status string, bytes int64) error {
	_, err := s.db.Exec(`UPDATE download_segments SET status=?, bytes=? WHERE job_id=? AND idx=?`,
		status, bytes, jobID, index)
	return err
}

func (s *Store) ResetSegments(jobID string) error {
	_, err := s.db.Exec(`UPDATE download_segments SET status='pending' WHERE job_id=?`, jobID)
	return err
}

// SetJobOutputPath rewrites output_path of every job pointing at oldPath,
// after the file has been moved on disk.
func (s *Store) SetJobOutputPath(oldPath, newPath string) error {
	_, err := s.db.Exec(`UPDATE download_jobs SET output_path=?, updated_at=? WHERE output_path=?`,
		newPath, NowStamp(), oldPath)
	return err
}
