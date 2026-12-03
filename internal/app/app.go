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

	"doramaw/internal/adrama"
	"doramaw/internal/catalog"
	"doramaw/internal/download"
	"doramaw/internal/library"
	"doramaw/internal/logfile"
	"doramaw/internal/media"
	"doramaw/internal/models"
	"doramaw/internal/resolve"
	"doramaw/internal/store"
)

// App wires the store, catalog, downloads, library scanner and media tools.
type App struct {
	Store     *store.Store
	Catalog   *catalog.Service
	Downloads *download.Manager
	Tools     *media.Tools
	Scanner   *library.Scanner
	Resolver  *resolve.Resolver

	DataDir  string
	CacheDir string
	Version  string

	Wails *application.App

	mu       sync.RWMutex
	settings models.Settings

	// fgMu/fgActive guard the Android foreground service state.
	fgMu     sync.Mutex
	fgActive bool

	scanning sync.Mutex

	subOnce   sync.Once
	subCancel context.CancelFunc
	subCtx    context.Context
	subWg     sync.WaitGroup
	subMu     sync.Mutex

	proxyMu        sync.Mutex
	proxyByHost    map[string]string
	proxyFailedAt  map[string]time.Time
	preferredProxy string
	httpByProxy    map[string]*http.Client
	proxies        []adrama.VideoProxy
	proxiesAt      time.Time
}

func New(dataDir, version string) (*App, error) {
	a := &App{DataDir: dataDir, CacheDir: filepath.Join(dataDir, "cache"), Version: version,
		proxyByHost: map[string]string{}, proxyFailedAt: map[string]time.Time{}, httpByProxy: map[string]*http.Client{}}
	if err := os.MkdirAll(filepath.Join(dataDir, "cache", "images"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "cache", "thumbs"), 0o755); err != nil {
		return nil, err
	}
	if err := logfile.Init(dataDir); err != nil {
		return nil, err
	}
	logfile.RedirectPanicLog(dataDir)
	st, err := store.Open(filepath.Join(dataDir, "db", "doramaw.db"))
	if err != nil {
		return nil, fmt.Errorf("база данных: %w", err)
	}
	a.Store = st
	a.settings = st.GetSettings()
	if err := a.setupPlatform(); err != nil {
		return nil, err
	}

	httpClient := &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   20 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		ForceAttemptHTTP2:     true,
	}}

	a.Catalog = catalog.NewService(st, a.Settings, httpClient, dataDir, filepath.Join(a.CacheDir, "images"))
	// Метаданные лежат в кэше до суток, а разбор ответов сервера между
	// сборками меняется: при смене версии или схемы разбора кэш сбрасываем,
	// иначе битые данные (пустые карточки, потерянные поля) висят до
	// истечения срока.
	marker := version + "/" + catalog.CacheSchema
	if st.CacheVersion() != marker {
		a.Catalog.ClearCache()
		_ = st.SetCacheVersion(marker)
	}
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
	a.Downloads.OnState = a.syncForeground
	a.Resolver = resolve.New(a.Catalog.Client(), httpClient)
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
