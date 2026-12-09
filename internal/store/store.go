package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"doramaw/internal/models"
)

type Store struct {
	db *sql.DB
}

const stampLayout = "2006-01-02T15:04:05.000"

func NowStamp() string { return time.Now().Format(stampLayout) }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open(driverName, dsn(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) migrate() error {
	var version int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version >= 7 {
		return nil
	}
	// V7 is the last schema change: a fresh database is created with the full
	// schema, so it is born at 7.
	if version == 6 {
		return s.migrateV7()
	}
	if version == 5 {
		if err := s.migrateV6(); err != nil {
			return err
		}
		return s.migrateV7()
	}
	if version == 4 {
		if err := s.migrateV5(); err != nil {
			return err
		}
		if err := s.migrateV6(); err != nil {
			return err
		}
		return s.migrateV7()
	}
	if version == 3 {
		if err := s.migrateV4(); err != nil {
			return err
		}
		if err := s.migrateV5(); err != nil {
			return err
		}
		if err := s.migrateV6(); err != nil {
			return err
		}
		return s.migrateV7()
	}
	if version == 2 {
		if err := s.migrateV3(); err != nil {
			return err
		}
		if err := s.migrateV4(); err != nil {
			return err
		}
		if err := s.migrateV5(); err != nil {
			return err
		}
		if err := s.migrateV6(); err != nil {
			return err
		}
		return s.migrateV7()
	}
	if version == 1 {
		if err := s.migrateV2(); err != nil {
			return err
		}
		if err := s.migrateV3(); err != nil {
			return err
		}
		if err := s.migrateV4(); err != nil {
			return err
		}
		if err := s.migrateV5(); err != nil {
			return err
		}
		if err := s.migrateV6(); err != nil {
			return err
		}
		return s.migrateV7()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS settings (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS catalog_cache (key TEXT PRIMARY KEY, body BLOB NOT NULL, fetched_at TEXT NOT NULL, expires_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS titles (
			id TEXT PRIMARY KEY, provider TEXT NOT NULL, provider_id TEXT NOT NULL,
			name TEXT NOT NULL, original_name TEXT NOT NULL DEFAULT '', overview TEXT NOT NULL DEFAULT '',
			poster_path TEXT NOT NULL DEFAULT '', backdrop_path TEXT NOT NULL DEFAULT '',
			first_air_date TEXT NOT NULL DEFAULT '', last_air_date TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '', countries TEXT NOT NULL DEFAULT '[]',
			genres TEXT NOT NULL DEFAULT '[]', adult INTEGER NOT NULL DEFAULT 0,
			vote_average REAL NOT NULL DEFAULT 0, vote_count INTEGER NOT NULL DEFAULT 0,
			seasons INTEGER NOT NULL DEFAULT 0, episodes INTEGER NOT NULL DEFAULT 0,
			updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS titles_name_idx ON titles(name)`,
		`CREATE INDEX IF NOT EXISTS titles_original_idx ON titles(original_name)`,
		`CREATE TABLE IF NOT EXISTS episode_progress (
			title_id TEXT NOT NULL, season INTEGER NOT NULL, episode INTEGER NOT NULL,
			watched INTEGER NOT NULL DEFAULT 0, position_ms INTEGER NOT NULL DEFAULT 0,
			duration_ms INTEGER NOT NULL DEFAULT 0, watched_at TEXT NOT NULL DEFAULT '',
			progress_updated_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY(title_id, season, episode))`,
		`CREATE TABLE IF NOT EXISTS collections (
			id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS collection_items (
			collection_id INTEGER NOT NULL, title_id TEXT NOT NULL, added_at TEXT NOT NULL,
			PRIMARY KEY(collection_id, title_id))`,
		`CREATE TABLE IF NOT EXISTS sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT, title_id TEXT NOT NULL,
			season INTEGER NOT NULL DEFAULT 0, episode INTEGER NOT NULL DEFAULT 0,
			kind TEXT NOT NULL DEFAULT 'voice', label TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL, priority INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL, last_ok_at TEXT NOT NULL DEFAULT '',
			fail_count INTEGER NOT NULL DEFAULT 0)`,
		`CREATE INDEX IF NOT EXISTS sources_ep_idx ON sources(title_id, season, episode)`,
		`CREATE TABLE IF NOT EXISTS download_jobs (
			id TEXT PRIMARY KEY, title_id TEXT NOT NULL DEFAULT '', title_name TEXT NOT NULL DEFAULT '',
			season INTEGER NOT NULL DEFAULT 0, episode INTEGER NOT NULL DEFAULT 0,
			label TEXT NOT NULL DEFAULT '', url TEXT NOT NULL, kind TEXT NOT NULL,
			variant_id TEXT NOT NULL DEFAULT '', variant_json TEXT NOT NULL DEFAULT '{}',
			status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '',
			bytes_done INTEGER NOT NULL DEFAULT 0, bytes_total INTEGER NOT NULL DEFAULT 0,
			speed_bps INTEGER NOT NULL DEFAULT 0, segments_done INTEGER NOT NULL DEFAULT 0,
			segments_total INTEGER NOT NULL DEFAULT 0, output_path TEXT NOT NULL DEFAULT '',
			tmp_dir TEXT NOT NULL DEFAULT '', source_id INTEGER NOT NULL DEFAULT 0,
			headers_json TEXT NOT NULL DEFAULT '{}', episode_id INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL, proxy TEXT NOT NULL DEFAULT '',
			translation TEXT NOT NULL DEFAULT '', conflict TEXT NOT NULL DEFAULT '')`,
		`CREATE TABLE IF NOT EXISTS download_segments (
			job_id TEXT NOT NULL, idx INTEGER NOT NULL, url TEXT NOT NULL,
			range_start INTEGER NOT NULL DEFAULT -1, range_end INTEGER NOT NULL DEFAULT -1,
			bytes INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL DEFAULT 'pending',
			PRIMARY KEY(job_id, idx))`,
		`CREATE TABLE IF NOT EXISTS local_files (
			id INTEGER PRIMARY KEY AUTOINCREMENT, path TEXT NOT NULL UNIQUE,
			title_id TEXT NOT NULL DEFAULT '', season INTEGER NOT NULL DEFAULT 0,
			episode INTEGER NOT NULL DEFAULT 0, size INTEGER NOT NULL DEFAULT 0,
			mtime INTEGER NOT NULL DEFAULT 0, duration_ms INTEGER NOT NULL DEFAULT 0,
			width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0,
			vcodec TEXT NOT NULL DEFAULT '', acodec TEXT NOT NULL DEFAULT '',
			container TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL,
			matched_by TEXT NOT NULL DEFAULT '')`,
		`CREATE INDEX IF NOT EXISTS local_files_title_idx ON local_files(title_id)`,
		`CREATE TABLE IF NOT EXISTS library_folders (
			path TEXT PRIMARY KEY, added_at TEXT NOT NULL)`,
		`PRAGMA user_version = 7`,
		`CREATE TABLE IF NOT EXISTS subscriptions (
			title_id TEXT PRIMARY KEY, title_name TEXT NOT NULL DEFAULT '',
			poster_path TEXT NOT NULL DEFAULT '', translation_id INTEGER NOT NULL DEFAULT 0,
			source_id INTEGER NOT NULL DEFAULT 0, season INTEGER NOT NULL DEFAULT 1,
			from_episode INTEGER NOT NULL DEFAULT 1, max_quality INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1, last_episode INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
			last_check_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("migration: %w: %s", err, firstLine(stmt))
		}
	}
	return tx.Commit()
}

func (s *Store) migrateV2() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS subscriptions (
			title_id TEXT PRIMARY KEY, title_name TEXT NOT NULL DEFAULT '',
			poster_path TEXT NOT NULL DEFAULT '', translation_id INTEGER NOT NULL DEFAULT 0,
			source_id INTEGER NOT NULL DEFAULT 0, season INTEGER NOT NULL DEFAULT 1,
			from_episode INTEGER NOT NULL DEFAULT 1, max_quality INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1, last_episode INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
			last_check_at TEXT NOT NULL DEFAULT '', last_error TEXT NOT NULL DEFAULT '')`,
		`ALTER TABLE download_jobs ADD COLUMN headers_json TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE download_jobs ADD COLUMN episode_id INTEGER NOT NULL DEFAULT 0`,
		`PRAGMA user_version = 2`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("migration: %w: %s", err, firstLine(stmt))
		}
	}
	return tx.Commit()
}

func (s *Store) migrateV3() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`ALTER TABLE download_jobs ADD COLUMN proxy TEXT NOT NULL DEFAULT ''`,
		`PRAGMA user_version = 3`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("migration: %w: %s", err, firstLine(stmt))
		}
	}
	return tx.Commit()
}

// migrateV5 repairs local_files rows whose mtime was written as a text
// timestamp instead of a Unix seconds integer (SetLocalFilePath used to write
// NowStamp()). Rows holding a number already are left untouched.
func (s *Store) migrateV5() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id, mtime FROM local_files WHERE typeof(mtime) = 'text'`)
	if err != nil {
		return err
	}
	type fix struct {
		id   int64
		unix int64
	}
	fixes := []fix{}
	for rows.Next() {
		var id int64
		var raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		var unix int64
		if t, err := time.Parse(stampLayout, raw); err == nil {
			unix = t.Unix()
		} else if n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil {
			unix = n
		}
		fixes = append(fixes, fix{id, unix})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(fixes) > 0 {
		stmt, err := tx.Prepare(`UPDATE local_files SET mtime=? WHERE id=?`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, f := range fixes {
			if _, err := stmt.Exec(f.unix, f.id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`PRAGMA user_version = 5`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateV6 adds episode_progress.progress_updated_at: the time playback was
// last saved for the episode. Resume picks the most recently touched one
// instead of merely the highest season and episode.
func (s *Store) migrateV6() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`ALTER TABLE episode_progress ADD COLUMN progress_updated_at TEXT NOT NULL DEFAULT ''`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		return fmt.Errorf("migration: %w", err)
	}
	if _, err := tx.Exec(`PRAGMA user_version = 6`); err != nil {
		return err
	}
	return tx.Commit()
}

// migrateV7 drops library_entries: the personal lists feature (status,
// rating, favorite, note) was removed, so the table is no longer needed.
func (s *Store) migrateV7() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DROP TABLE IF EXISTS library_entries`); err != nil {
		return fmt.Errorf("migration: %w", err)
	}
	if _, err := tx.Exec(`PRAGMA user_version = 7`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) migrateV4() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmts := []string{
		`ALTER TABLE download_jobs ADD COLUMN translation TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE download_jobs ADD COLUMN conflict TEXT NOT NULL DEFAULT ''`,
		`PRAGMA user_version = 4`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return fmt.Errorf("migration: %w: %s", err, firstLine(stmt))
		}
	}
	return tx.Commit()
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// Settings

func (s *Store) GetSettings() models.Settings {
	settings := models.DefaultSettings()
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key='settings'`).Scan(&raw)
	if err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &settings)
	}
	if settings.LibraryFolders == nil {
		settings.LibraryFolders = []string{}
	}
	if settings.DownloadDir == "" {
		settings.DownloadDir = models.DefaultDownloadDir()
	}
	return settings
}

func (s *Store) SaveSettings(settings models.Settings) error {
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO settings(key,value) VALUES('settings',?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(raw))
	return err
}

// Catalog cache

func (s *Store) CacheGet(key string) ([]byte, bool) {
	var body []byte
	var expires string
	err := s.db.QueryRow(`SELECT body, expires_at FROM catalog_cache WHERE key=?`, key).Scan(&body, &expires)
	if err != nil {
		return nil, false
	}
	if expires < NowStamp() {
		return nil, false
	}
	return body, true
}

func (s *Store) CachePut(key string, body []byte, ttl time.Duration) error {
	now := time.Now()
	_, err := s.db.Exec(`INSERT INTO catalog_cache(key,body,fetched_at,expires_at) VALUES(?,?,?,?)
		ON CONFLICT(key) DO UPDATE SET body=excluded.body, fetched_at=excluded.fetched_at, expires_at=excluded.expires_at`,
		key, body, now.Format(stampLayout), now.Add(ttl).Format(stampLayout))
	return err
}

// CachePurge deletes every cached response whose key starts with prefix and
// returns the deleted keys. The selection and the deletion run in one
// transaction, so the returned keys are exactly the ones that were dropped.
// An empty prefix clears the whole cache.
func (s *Store) CachePurge(prefix string) ([]string, error) {
	return s.cachePurge(`key LIKE ?`, prefix+"%")
}

// CachePurgeExcept deletes every cached response whose key does not start with
// prefix — the leftovers of another cache generation. It returns the deleted
// keys.
func (s *Store) CachePurgeExcept(prefix string) ([]string, error) {
	return s.cachePurge(`key NOT LIKE ?`, prefix+"%")
}

func (s *Store) cachePurge(cond, pattern string) ([]string, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT key FROM catalog_cache WHERE `+cond+` ORDER BY key`, pattern)
	if err != nil {
		return nil, err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(keys) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(`DELETE FROM catalog_cache WHERE `+cond, pattern); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return keys, nil
}

// Titles

const titleCols = `id, provider, provider_id, name, original_name, overview, poster_path, backdrop_path,
	first_air_date, last_air_date, status, countries, genres, adult, vote_average, vote_count,
	seasons, episodes, updated_at`

func (s *Store) UpsertTitle(t models.Title) error {
	countries, _ := json.Marshal(t.Countries)
	genres, _ := json.Marshal(t.Genres)
	if t.Countries == nil {
		countries = []byte("[]")
	}
	if t.Genres == nil {
		genres = []byte("[]")
	}
	_, err := s.db.Exec(`INSERT INTO titles(`+titleCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, original_name=excluded.original_name,
		overview=excluded.overview, poster_path=excluded.poster_path, backdrop_path=excluded.backdrop_path,
		first_air_date=excluded.first_air_date, last_air_date=excluded.last_air_date,
		status=excluded.status, countries=excluded.countries, genres=excluded.genres,
		adult=excluded.adult, vote_average=excluded.vote_average, vote_count=excluded.vote_count,
		seasons=excluded.seasons, episodes=excluded.episodes, updated_at=excluded.updated_at`,
		t.ID, t.Provider, providerID(t), t.Name, t.OriginalName, t.Overview, t.PosterPath, t.BackdropPath,
		t.FirstAirDate, t.LastAirDate, t.Status, string(countries), string(genres), boolInt(t.Adult),
		t.VoteAverage, t.VoteCount, t.Seasons, t.Episodes, NowStamp())
	return err
}

func providerID(t models.Title) string {
	if i := strings.LastIndexByte(t.ID, ':'); i >= 0 {
		return t.ID[i+1:]
	}
	return t.ID
}

func (s *Store) GetTitle(id string) (*models.Title, error) {
	row := s.db.QueryRow(`SELECT `+titleCols+` FROM titles WHERE id=?`, id)
	t, err := scanTitle(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

type rowScanner interface{ Scan(dest ...any) error }

func scanTitle(row rowScanner) (models.Title, error) {
	var t models.Title
	var countries, genres string
	var adult int
	err := row.Scan(&t.ID, &t.Provider, new(string), &t.Name, &t.OriginalName, &t.Overview,
		&t.PosterPath, &t.BackdropPath, &t.FirstAirDate, &t.LastAirDate, &t.Status,
		&countries, &genres, &adult, &t.VoteAverage, &t.VoteCount, &t.Seasons, &t.Episodes, new(string))
	if err != nil {
		return t, err
	}
	t.Adult = adult != 0
	_ = json.Unmarshal([]byte(countries), &t.Countries)
	_ = json.Unmarshal([]byte(genres), &t.Genres)
	if t.Countries == nil {
		t.Countries = []string{}
	}
	if t.Genres == nil {
		t.Genres = []models.Genre{}
	}
	return t, nil
}

func (s *Store) TitlesByIDs(ids []string) (map[string]models.Title, error) {
	out := make(map[string]models.Title, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT `+titleCols+` FROM titles WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		t, err := scanTitle(rows)
		if err != nil {
			return nil, err
		}
		out[t.ID] = t
	}
	return out, rows.Err()
}

func (s *Store) FindTitlesByName(name string, limit int) ([]models.Title, error) {
	if limit <= 0 {
		limit = 10
	}
	// SQLite folds case in LIKE for ASCII only and Cyrillic names are the norm
	// here, so the candidates are filtered in Go on normalized names. The table
	// holds thousands of rows at most, a full pass is cheap next to a scan.
	want := foldName(name)
	if want == "" {
		return []models.Title{}, nil
	}
	rows, err := s.db.Query(`SELECT ` + titleCols + ` FROM titles ORDER BY vote_count DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Title{}
	for rows.Next() && len(out) < limit {
		t, err := scanTitle(rows)
		if err != nil {
			return nil, err
		}
		if strings.Contains(foldName(t.Name), want) || strings.Contains(foldName(t.OriginalName), want) {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// AllTitles возвращает весь локальный снапшот тайтлов (самые голосуемые
// первыми). Используется автоподбором в библиотеке: нечёткое сравнение по
// всему снапшоту дешевле, чем сетевой поиск, и работает офлайн.
func (s *Store) AllTitles() ([]models.Title, error) {
	rows, err := s.db.Query(`SELECT ` + titleCols + ` FROM titles ORDER BY vote_count DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Title{}
	for rows.Next() {
		t, err := scanTitle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// foldName lowercases a name and keeps letters and digits only, every other
// run becoming a single space. It mirrors the scanner's normalize, so the
// candidate list agrees with the score the scanner computes afterwards.
func foldName(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(s) {
		if r == 'ё' {
			r = 'е'
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
			continue
		}
		if !space && b.Len() > 0 {
			b.WriteRune(' ')
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
