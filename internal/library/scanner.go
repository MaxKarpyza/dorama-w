package library

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"doramaw/internal/media"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

const (
	maxDepth        = 6
	workerCount     = 4
	attachThreshold = 0.8
	progressEvery   = 250 * time.Millisecond
)

var videoExts = map[string]bool{
	".mp4": true, ".mkv": true, ".avi": true, ".webm": true,
	".mov": true, ".m4v": true, ".ts": true,
}

// Scanner indexes local video files and tries to attach them to catalog titles.
type Scanner struct {
	Store *store.Store
	Tools *media.Tools
	Emit  func(models.ScanProgress) // может быть nil
}

type outcome int

const (
	outcomeSkipped outcome = iota
	outcomeAdded
	outcomeUpdated
)

// Scan walks every configured library folder plus the download folder. Files
// already indexed with an unchanged size are skipped; everything else is
// probed, upserted and matched.
func (s *Scanner) Scan(ctx context.Context) (models.ScanResult, error) {
	res := models.ScanResult{Files: []models.LocalFile{}}
	folders, err := s.Store.Folders()
	if err != nil {
		return res, err
	}
	// Папка загрузок сканируется всегда: серии скачиваются в неё, и часть
	// могла не индексироваться (старые версии приложения, перенос и
	// переименование файлов).
	if dl := strings.TrimSpace(s.Store.GetSettings().DownloadDir); dl != "" {
		folders = append(folders, dl)
	}
	paths := collectVideos(ctx, folders)
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if len(paths) == 0 {
		return res, nil
	}

	prog := &progress{total: len(paths), emit: s.Emit}

	var (
		mu       sync.Mutex
		firstErr error
	)
	jobs := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range jobs {
				f, out, matched, err := s.process(ctx, path)
				mu.Lock()
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
				} else if out != outcomeSkipped {
					if out == outcomeAdded {
						res.Added++
					} else {
						res.Updated++
					}
					if !matched {
						res.Unmatched++
					}
					res.Files = append(res.Files, f)
				}
				mu.Unlock()
				prog.step(filepath.Base(path))
			}
		}()
	}

	go func() {
		defer close(jobs)
		for _, path := range paths {
			select {
			case <-ctx.Done():
				return
			case jobs <- path:
			}
		}
	}()

	wg.Wait()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	return res, firstErr
}

func (s *Scanner) process(ctx context.Context, path string) (models.LocalFile, outcome, bool, error) {
	if err := ctx.Err(); err != nil {
		return models.LocalFile{}, outcomeSkipped, false, err
	}
	st, err := os.Stat(path)
	if err != nil {
		return models.LocalFile{}, outcomeSkipped, false, nil
	}
	existing, err := s.Store.LocalFileByPath(path)
	if err != nil {
		return models.LocalFile{}, outcomeSkipped, false, err
	}
	if existing != nil && existing.Size == st.Size() {
		return models.LocalFile{}, outcomeSkipped, false, nil
	}

	parsed := ParseFilename(filepath.Base(path))
	dir := filepath.Dir(path)
	// Папка сезона («S01», «Season 2») — не тайтл: название берётся из
	// родительской папки, а сезон — из ближайшей папки сезона, если в имени
	// файла его нет.
	folderSeason, inSeason := SeasonFolder(filepath.Base(dir))
	if inSeason && parsed.Episode > 0 && !parsed.seasonInName {
		parsed.Season = folderSeason
	}
	for inSeason {
		dir = filepath.Dir(dir)
		_, inSeason = SeasonFolder(filepath.Base(dir))
	}
	if parsed.Title == "" {
		// Files like "S01E02.mkv" or "Серия 7.mkv" get their title from the
		// containing folder, which is the usual layout for downloaded shows.
		if folder := cleanTitle(filepath.Base(dir)); folder != "" {
			parsed.Title = folder
		}
	}
	f := models.LocalFile{
		Path:    path,
		Size:    st.Size(),
		Season:  parsed.Season,
		Episode: parsed.Episode,
	}
	// A manual attach or a user detach is never re-evaluated nor overwritten by the scanner.
	by := s.matchedBy(path)
	detached := existing != nil && by == "detached"
	manual := !detached && existing != nil && existing.TitleID != "" && by != "auto"
	matched := false
	if manual {
		f.TitleID, f.Season, f.Episode = existing.TitleID, existing.Season, existing.Episode
		matched = true
	}
	if s.Tools != nil {
		// ffprobe failures are not fatal: the row keeps zeroed metadata.
		if info, err := s.Tools.Probe(ctx, path); err == nil {
			f.DurationMs = info.DurationMs
			f.Width = info.Width
			f.Height = info.Height
			f.VCodec = info.VCodec
			f.ACodec = info.ACodec
			f.Container = info.Container
		}
	}
	if !manual && !detached && parsed.Title != "" {
		if t, ok := s.match(parsed.Title); ok {
			f.TitleID, f.Season, f.Episode = t.ID, parsed.Season, parsed.Episode
			matched = true
		}
	}

	id, err := s.Store.UpsertLocalFile(f)
	if err != nil {
		return models.LocalFile{}, outcomeSkipped, false, err
	}
	if matched && !manual {
		if err := s.Store.AttachLocalFile(id, f.TitleID, f.Season, f.Episode, "auto"); err != nil {
			return models.LocalFile{}, outcomeSkipped, false, err
		}
	}
	f.ID = id
	f.ThumbURL = ""
	if existing != nil {
		return f, outcomeUpdated, matched, nil
	}
	return f, outcomeAdded, matched, nil
}

// matchedBy reads the attach source of an indexed file. The store does not
// expose it through models.LocalFile, so the scan uses a read-only query.
func (s *Scanner) matchedBy(path string) string {
	var by string
	if err := s.Store.DB().QueryRow(`SELECT matched_by FROM local_files WHERE path=?`, path).Scan(&by); err != nil {
		return ""
	}
	return by
}

func (s *Scanner) match(name string) (models.Title, bool) {
	norm := Normalize(name)
	if norm == "" {
		return models.Title{}, false
	}
	candidates, err := s.Store.FindTitlesByName(name, 10)
	if err != nil {
		return models.Title{}, false
	}
	best := 0.0
	var chosen models.Title
	for _, t := range candidates {
		if score := scoreTitle(t, norm); score > best {
			best = score
			chosen = t
		}
	}
	if best >= attachThreshold {
		return chosen, true
	}
	return models.Title{}, false
}

func scoreTitle(t models.Title, norm string) float64 {
	best := 0.0
	for _, name := range []string{t.Name, t.OriginalName} {
		cand := Normalize(name)
		if cand == "" {
			continue
		}
		switch {
		case cand == norm:
			return 1.0
		case len(cand) >= 3 && (strings.Contains(cand, norm) || strings.Contains(norm, cand)):
			if best < 0.7 {
				best = 0.7
			}
		}
	}
	return best
}

func collectVideos(ctx context.Context, roots []string) []string {
	seen := map[string]bool{}
	seenRoot := map[string]bool{}
	out := []string{}
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		cleanRoot := filepath.Clean(root)
		if seenRoot[cleanRoot] {
			continue
		}
		seenRoot[cleanRoot] = true
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != root && (skipName(d.Name()) || depthOf(root, path) > maxDepth) {
					return fs.SkipDir
				}
				return nil
			}
			if skipName(d.Name()) || !videoExts[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			if clean := filepath.Clean(path); !seen[clean] {
				seen[clean] = true
				out = append(out, clean)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

func skipName(name string) bool {
	return strings.HasPrefix(name, ".") || name == ".tmp" || name == "node_modules"
}

func depthOf(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(filepath.Separator))
}

// progress throttles ScanProgress emissions to 4 per second (last one always sent).
type progress struct {
	mu    sync.Mutex
	total int
	done  int
	last  time.Time
	emit  func(models.ScanProgress)
}

func (p *progress) step(name string) {
	p.mu.Lock()
	p.done++
	done := p.done
	send := done == p.total || time.Since(p.last) >= progressEvery
	if send {
		p.last = time.Now()
	}
	p.mu.Unlock()
	if send && p.emit != nil {
		p.emit(models.ScanProgress{Done: done, Total: p.total, File: name})
	}
}
