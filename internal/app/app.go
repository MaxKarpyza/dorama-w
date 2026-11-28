package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/catalog"
	"doramaw/internal/download"
	"doramaw/internal/library"
	"doramaw/internal/logfile"
	"doramaw/internal/media"
	"doramaw/internal/models"
	"doramaw/internal/store"
)

// App wires the store, catalog, downloads, library scanner and media tools.
type App struct {
	Store     *store.Store
	Catalog   *catalog.Service
	Downloads *download.Manager
	Tools     *media.Tools
	Scanner   *library.Scanner

	DataDir  string
	CacheDir string
	Version  string

	Wails *application.App

	mu       sync.RWMutex
	settings models.Settings

	scanning sync.Mutex
}

func New(dataDir, version string) (*App, error) {
	a := &App{DataDir: dataDir, CacheDir: filepath.Join(dataDir, "cache"), Version: version}
	if err := os.MkdirAll(filepath.Join(dataDir, "cache", "images"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "cache", "thumbs"), 0o755); err != nil {
		return nil, err
	}
	if err := logfile.Init(dataDir); err != nil {
		return nil, err
	}
	st, err := store.Open(filepath.Join(dataDir, "db", "doramaw.db"))
	if err != nil {
		return nil, fmt.Errorf("база данных: %w", err)
	}
	a.Store = st
	a.settings = st.GetSettings()

	httpClient := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     true,
	}}

	a.Catalog = catalog.NewService(st, a.Settings, httpClient, filepath.Join(a.CacheDir, "images"))
	a.Tools = &media.Tools{FFmpeg: a.settings.FFmpegPath, FFprobe: a.settings.FFprobePath}
	a.Downloads = download.NewManager(st, a.Settings, a.emit)
	a.Downloads.SetProbe(func(ctx context.Context, path string) (download.FileInfo, error) {
		info, err := a.Tools.Probe(ctx, path)
		if err != nil {
			return download.FileInfo{}, err
		}
		return download.FileInfo{DurationMs: info.DurationMs, Width: info.Width, Height: info.Height,
			VCodec: info.VCodec, ACodec: info.ACodec, Container: info.Container}, nil
	})
	a.Scanner = &library.Scanner{Store: st, Tools: a.Tools, Emit: func(p models.ScanProgress) {
		a.emit("scan:progress", p)
	}}
	return a, nil
}

func (a *App) Close() {
	a.Downloads.Stop()
	a.Store.Close()
	logfile.Close()
}

func (a *App) Settings() models.Settings {
	a.mu.RLock()
	s := a.settings
	a.mu.RUnlock()
	if folders, err := a.Store.Folders(); err == nil {
		s.LibraryFolders = folders
	}
	if s.LibraryFolders == nil {
		s.LibraryFolders = []string{}
	}
	return s
}

func (a *App) SetSettings(s models.Settings) {
	a.mu.Lock()
	a.settings = s
	a.mu.Unlock()
	a.Tools.FFmpeg = s.FFmpegPath
	a.Tools.FFprobe = s.FFprobePath
	a.Downloads.ApplySettings()
}

func (a *App) emit(name string, payload any) {
	if a.Wails != nil && a.Wails.Event != nil {
		a.Wails.Event.Emit(name, payload)
	}
}

func (a *App) ScanAsync() error {
	if !a.scanning.TryLock() {
		return fmt.Errorf("сканирование уже идёт")
	}
	go func() {
		defer a.scanning.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		result, err := a.Scanner.Scan(ctx)
		if err != nil {
			logfile.Errorf("scan: %v", err)
			a.emit("scan:done", models.ScanResult{})
			return
		}
		logfile.Infof("scan: added=%d updated=%d unmatched=%d", result.Added, result.Updated, result.Unmatched)
		a.emit("scan:done", result)
	}()
	return nil
}
