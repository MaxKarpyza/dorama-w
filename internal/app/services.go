package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/media"
	"doramaw/internal/models"
)

const serviceTimeout = 45 * time.Second

func (a *App) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), serviceTimeout)
}

func (a *App) settingsView() models.Settings {
	return a.Settings()
}

// SettingsService

type SettingsService struct{ app *App }

func NewSettingsService(a *App) *SettingsService { return &SettingsService{app: a} }

func (s *SettingsService) ServiceName() string { return "Настройки" }

func (s *SettingsService) Get() models.Settings { return s.app.settingsView() }

func (s *SettingsService) Save(in models.Settings) (models.Settings, error) {
	cur := s.app.Settings()
	if in.Language != "ru-RU" && in.Language != "en-US" {
		in.Language = cur.Language
	}
	if in.Theme != "system" && in.Theme != "dark" && in.Theme != "light" {
		in.Theme = cur.Theme
	}
	in.MaxJobs = clamp(in.MaxJobs, 1, 6)
	in.SegmentsPerJob = clamp(in.SegmentsPerJob, 1, 16)
	in.SpeedLimitKBps = clamp(in.SpeedLimitKBps, 0, 1_000_000)
	in.MaxHeight = clamp(in.MaxHeight, 0, 2160)
	in.ImageCacheMB = clamp(in.ImageCacheMB, 64, 8192)
	if strings.TrimSpace(in.FFmpegPath) == "" {
		in.FFmpegPath = defaultFFmpegPath()
	}
	if strings.TrimSpace(in.FFprobePath) == "" {
		in.FFprobePath = defaultFFprobePath()
	}
	if in.DownloadDir == "" {
		in.DownloadDir = models.DefaultDownloadDir()
	}
	in.DownloadDir = filepath.Clean(in.DownloadDir)
	if err := os.MkdirAll(in.DownloadDir, 0o755); err != nil {
		return cur, fmt.Errorf("папка загрузок: %w", err)
	}
	folders := make([]string, 0, len(in.LibraryFolders))
	seen := map[string]bool{}
	for _, f := range in.LibraryFolders {
		f = filepath.Clean(strings.TrimSpace(f))
		if f == "" || seen[f] {
			continue
		}
		if info, err := os.Stat(f); err != nil || !info.IsDir() {
			continue
		}
		seen[f] = true
		folders = append(folders, f)
	}
	in.LibraryFolders = folders
	if err := s.app.Store.SaveSettings(in); err != nil {
		return cur, err
	}
	if err := s.app.Store.SetFolders(folders); err != nil {
		return cur, err
	}
	s.app.SetSettings(in)
	return s.app.settingsView(), nil
}

// SaveCatalogFilters persists catalog page filters without touching other settings.
func (s *SettingsService) SaveCatalogFilters(in models.CatalogFilters) (models.Settings, error) {
	cur := s.app.Settings()
	if in.Countries == nil {
		in.Countries = []string{}
	}
	cur.CatalogFilters = &in
	if err := s.app.Store.SaveSettings(cur); err != nil {
		return cur, err
	}
	s.app.SetSettings(cur)
	return s.app.settingsView(), nil
}

// TestProvider checks that the active catalog responds.
func (s *SettingsService) TestProvider() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	genres, err := s.app.Catalog.Genres(ctx)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("ADrama доступен: %d жанров", len(genres)), nil
}

// ClearCache drops cached catalog responses (not artwork).
func (s *SettingsService) ClearCache() error {
	s.app.Catalog.ClearCache()
	return nil
}

func (s *SettingsService) Provider() models.ProviderInfo { return s.app.Catalog.Info() }

func (s *SettingsService) Version() string { return s.app.Version }

func (s *SettingsService) PickFolder(title string) (string, error) {
	app := s.app.Wails
	if app == nil {
		return "", errors.New("приложение ещё не готово")
	}
	if title == "" {
		title = "Выберите папку"
	}
	return app.Dialog.OpenFile().SetTitle(title).CanChooseDirectories(true).CanChooseFiles(false).
		PromptForSingleSelection()
}

func (s *SettingsService) OpenDataDir() error {
	return openPath(s.app.DataDir)
}

// CatalogService

type CatalogService struct{ app *App }

func NewCatalogService(a *App) *CatalogService { return &CatalogService{app: a} }

func (c *CatalogService) ServiceName() string { return "Каталог" }

func (c *CatalogService) Home() (*models.Home, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Home(ctx)
}

func (c *CatalogService) Search(query string, page int) (models.Page, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Search(ctx, query, page)
}

func (c *CatalogService) Discover(q models.DiscoverQuery) (models.Page, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Discover(ctx, q)
}

func (c *CatalogService) Title(id string) (*models.TitleDetails, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Title(ctx, id)
}

func (c *CatalogService) Season(id string, season int) (*models.Season, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Season(ctx, id, season)
}

func (c *CatalogService) Person(id string) (*models.Person, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Person(ctx, id)
}

func (c *CatalogService) Genres() ([]models.Genre, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Genres(ctx)
}

func (c *CatalogService) Provider() models.ProviderInfo { return c.app.Catalog.Info() }

func (c *CatalogService) Countries() ([]models.Genre, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Countries(ctx)
}

func (c *CatalogService) Tags(group string) ([]models.Tag, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Tags(ctx, group)
}

func (c *CatalogService) Sorts() ([]models.SortOption, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Sorts(ctx)
}

func (c *CatalogService) Years() ([]int, error) {
	ctx, cancel := c.app.ctx()
	defer cancel()
	return c.app.Catalog.Years(ctx)
}

// LibraryService

type LibraryService struct{ app *App }

func NewLibraryService(a *App) *LibraryService { return &LibraryService{app: a} }

func (l *LibraryService) ServiceName() string { return "Библиотека" }

func (l *LibraryService) Entries() ([]models.LibraryEntry, error) { return l.app.Store.Entries() }

func (l *LibraryService) Entry(titleID string) (*models.LibraryEntry, error) {
	return l.app.Store.GetEntry(titleID)
}

func (l *LibraryService) SetStatus(titleID, status string) (*models.LibraryEntry, error) {
	switch status {
	case "planned", "watching", "completed", "paused", "dropped":
	default:
		return nil, errors.New("неизвестный статус")
	}
	return l.app.Store.SetStatus(titleID, status)
}

func (l *LibraryService) SetRating(titleID string, rating int) (*models.LibraryEntry, error) {
	return l.app.Store.SetRating(titleID, rating)
}

func (l *LibraryService) SetNote(titleID, note string) (*models.LibraryEntry, error) {
	return l.app.Store.SetNote(titleID, note)
}

func (l *LibraryService) ToggleFavorite(titleID string) (*models.LibraryEntry, error) {
	return l.app.Store.ToggleFavorite(titleID)
}

func (l *LibraryService) RemoveEntry(titleID string) error { return l.app.Store.RemoveEntry(titleID) }

func (l *LibraryService) MarkEpisode(titleID string, season, episode int, watched bool) error {
	return l.app.Store.MarkEpisode(titleID, season, episode, watched)
}

func (l *LibraryService) SetPosition(titleID string, season, episode int, positionMs, durationMs int64) error {
	return l.app.Store.SetPosition(titleID, season, episode, positionMs, durationMs)
}

func (l *LibraryService) Progress(titleID string) (models.Progress, error) {
	return l.app.Store.GetProgress(titleID)
}

func (l *LibraryService) WatchedEpisodes(titleID string) ([]string, error) {
	watched, err := l.app.Store.WatchedEpisodes(titleID)
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(watched))
	for k := range watched {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys, nil
}

func (l *LibraryService) Sources(titleID string, season, episode int) ([]models.Source, error) {
	return l.app.Store.Sources(titleID, season, episode)
}

func (l *LibraryService) SaveSource(in models.SourceInput) (*models.Source, error) {
	if strings.TrimSpace(in.URL) == "" {
		return nil, errors.New("укажите ссылку")
	}
	if in.Kind != "subs" {
		in.Kind = "voice"
	}
	return l.app.Store.SaveSource(in)
}

func (l *LibraryService) DeleteSource(id int64) error { return l.app.Store.DeleteSource(id) }

func (l *LibraryService) Files() ([]models.LocalFile, error) {
	files, err := l.app.Store.LocalFiles()
	if err != nil {
		return nil, err
	}
	// Files deleted outside the app are dropped from the list for good.
	for _, f := range files {
		if _, err := os.Stat(f.Path); os.IsNotExist(err) {
			_ = l.app.Store.DeleteLocalFile(f.ID)
		}
	}
	return l.app.Store.LocalFiles()
}

func (l *LibraryService) FilesForTitle(titleID string) ([]models.LocalFile, error) {
	return l.app.Store.LocalFilesForTitle(titleID)
}

func (l *LibraryService) Scan() error { return l.app.ScanAsync() }

func (l *LibraryService) AttachFile(fileID int64, titleID string, season, episode int) (models.LocalFile, error) {
	if err := l.app.Store.AttachLocalFile(fileID, titleID, season, episode, "manual"); err != nil {
		return models.LocalFile{}, err
	}
	if f, err := l.app.Store.LocalFile(fileID); err == nil && f != nil {
		return *f, nil
	}
	return models.LocalFile{}, errors.New("файл не найден")
}

func (l *LibraryService) DetachFile(fileID int64) (models.LocalFile, error) {
	if err := l.app.Store.AttachLocalFile(fileID, "", 0, 0, ""); err != nil {
		return models.LocalFile{}, err
	}
	if f, err := l.app.Store.LocalFile(fileID); err == nil && f != nil {
		return *f, nil
	}
	return models.LocalFile{}, errors.New("файл не найден")
}

func (l *LibraryService) DeleteFile(fileID int64, deleteFromDisk bool) error {
	f, err := l.app.Store.LocalFile(fileID)
	if err != nil {
		return err
	}
	if f == nil {
		return nil
	}
	if deleteFromDisk {
		if err := os.Remove(f.Path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return l.app.Store.DeleteLocalFile(fileID)
}

func (l *LibraryService) Folders() ([]string, error) { return l.app.Store.Folders() }

func (l *LibraryService) AddFolder() ([]string, error) {
	path, err := pickFolder(l.app, "Папка с видео")
	if err != nil || path == "" {
		return l.app.Store.Folders()
	}
	if err := l.app.Store.AddFolder(path); err != nil {
		return nil, err
	}
	return l.app.Store.Folders()
}

func (l *LibraryService) RemoveFolder(path string) ([]string, error) {
	if err := l.app.Store.RemoveFolder(path); err != nil {
		return nil, err
	}
	return l.app.Store.Folders()
}

// DownloadService

type DownloadService struct{ app *App }

func NewDownloadService(a *App) *DownloadService { return &DownloadService{app: a} }

func (d *DownloadService) ServiceName() string { return "Загрузки" }

func (d *DownloadService) ServiceStartup(ctx context.Context, options application.ServiceOptions) error {
	d.app.Downloads.Start(ctx)
	d.app.startSubscriptions(ctx)
	return nil
}

func (d *DownloadService) ServiceShutdown() error {
	d.app.stopSubscriptions()
	d.app.Downloads.Stop()
	d.app.syncForeground()
	return nil
}

func (d *DownloadService) Probe(url string) (*models.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return d.app.Downloads.Probe(ctx, url)
}

func (d *DownloadService) Add(req models.AddDownload) (*models.Job, error) {
	if movingDir.Load() {
		return nil, errors.New("идёт перенос папки загрузок, подождите")
	}
	job, err := d.app.Downloads.Add(req)
	d.app.syncForeground()
	return job, err
}

func (d *DownloadService) Jobs() ([]models.Job, error) { return d.app.Downloads.Jobs() }

func (d *DownloadService) Pause(id string) error {
	err := d.app.Downloads.Pause(id)
	d.app.syncForeground()
	return err
}

func (d *DownloadService) Resume(id string) error {
	err := d.app.Downloads.Resume(id)
	d.app.syncForeground()
	return err
}

func (d *DownloadService) Cancel(id string) error {
	err := d.app.Downloads.Cancel(id)
	d.app.syncForeground()
	return err
}

func (d *DownloadService) Remove(id string, deleteFile bool) error {
	err := d.app.Downloads.Remove(id, deleteFile)
	d.app.syncForeground()
	return err
}

func (d *DownloadService) Clear() error {
	err := d.app.Downloads.Clear()
	d.app.syncForeground()
	return err
}

func (d *DownloadService) Reveal(id string) error { return d.app.Downloads.Reveal(id) }

func (d *DownloadService) PickDownloadDir() (string, error) {
	path, err := pickFolder(d.app, "Папка загрузок")
	if err != nil || path == "" {
		return "", err
	}
	settings := d.app.Settings()
	settings.DownloadDir = path
	saved, err := NewSettingsService(d.app).Save(settings)
	if err != nil {
		return "", err
	}
	return saved.DownloadDir, nil
}

func (d *DownloadService) OpenDownloadsFolder() error {
	return openPath(d.app.Settings().DownloadDir)
}

// PlayerService

type PlayerService struct{ app *App }

func NewPlayerService(a *App) *PlayerService { return &PlayerService{app: a} }

func (p *PlayerService) ServiceName() string { return "Плеер" }

func (p *PlayerService) MediaURL(fileID int64) (string, error) {
	f, err := p.app.Store.LocalFile(fileID)
	if err != nil {
		return "", err
	}
	if f == nil {
		return "", errors.New("файл не найден")
	}
	if _, err := os.Stat(f.Path); err != nil {
		return "", errors.New("файл недоступен на диске")
	}
	abs, err := filepath.Abs(f.Path)
	if err != nil {
		abs = f.Path
	}
	return mediaURL(fileID, abs), nil
}

func (p *PlayerService) PlayExternal(fileID int64) error {
	f, err := p.app.Store.LocalFile(fileID)
	if err != nil {
		return err
	}
	if f == nil {
		return errors.New("файл не найден")
	}
	return openPath(f.Path)
}

func (p *PlayerService) OpenURL(url string) error { return openPath(url) }

// helpers

func pickFolder(a *App, title string) (string, error) {
	if a.Wails == nil {
		return "", errors.New("приложение ещё не готово")
	}
	return a.Wails.Dialog.OpenFile().SetTitle(title).CanChooseDirectories(true).CanChooseFiles(false).
		PromptForSingleSelection()
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// defaultFFmpegPath returns the ffmpeg binary to use when the setting is
// empty: the bundled one on Android, the PATH lookup on the desktop.
func defaultFFmpegPath() string {
	if p := media.DefaultFFmpeg(); p != "" {
		return p
	}
	return "ffmpeg"
}

// defaultFFprobePath returns the ffprobe binary to use when the setting is
// empty.
func defaultFFprobePath() string {
	if p := media.DefaultFFprobe(); p != "" {
		return p
	}
	return "ffprobe"
}
