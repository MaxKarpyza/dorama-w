package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/adrama"
	"doramaw/internal/alloha"
	"doramaw/internal/browser"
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
	Browser   *browser.Resolver
	Alloha    *alloha.Client

	DataDir  string
	CacheDir string
	Version  string

	Wails *application.App
	// MainWindow — главное окно: нужно дочернему окну встроенного плеера (HWND).
	MainWindow *application.WebviewWindow

	mu       sync.RWMutex
	settings models.Settings

	// fgMu/fgActive guard the Android foreground service state.
	fgMu     sync.Mutex
	fgActive bool

	scanning  sync.Mutex
	libSyncMu sync.Mutex // фоновая синхронизация библиотеки с каталогом

	subOnce   sync.Once
	subCancel context.CancelFunc
	subCtx    context.Context
	subWg     sync.WaitGroup
	subMu     sync.Mutex

	batchMu     sync.Mutex
	batchActive map[string]bool // titles with a DownloadEpisodes batch in flight

	proxyMu        sync.Mutex
	proxyByHost    map[string]string
	proxyFailedAt  map[string]time.Time
	preferredProxy string
	httpByProxy    map[string]*http.Client
	proxies        []adrama.VideoProxy
	proxiesAt      time.Time
	proxiesErrAt   time.Time // последний отказ сервера прокси, повтора 2 минуты нет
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

	// Версия и схема разбора входят в префикс ключей кэша: после обновления
	// старые ответы не находятся, а NewService вычищает их из таблицы.
	a.Catalog = catalog.NewService(st, a.Settings, httpClient, dataDir, filepath.Join(a.CacheDir, "images"), version)
	a.Tools = &media.Tools{}
	a.Tools.SetPaths(a.settings.FFmpegPath, a.settings.FFprobePath)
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
	a.Browser = browser.New(dataDir, func() string { return a.Settings().BrowserPath })
	a.Resolver.SetBrowser(a.Browser)
	a.Alloha = alloha.New()
	a.Resolver.SetAlloha(a.Alloha)
	a.Downloads.SetAllohaResolver(func(ctx context.Context, marker string) (download.AllohaSession, error) {
		playerURL, referer, season, episode, ok := alloha.ParseMarker(marker)
		if !ok {
			return nil, errors.New("некорректная ссылка Alloha")
		}
		maxHeight := a.Settings().MaxHeight
		stream, err := a.Alloha.Resolve(ctx, playerURL, referer, season, episode, maxHeight)
		if err != nil {
			return nil, err
		}
		return &allohaSession{
			client: a.Alloha, player: playerURL, referer: referer,
			season: season, episode: episode, maxHeight: maxHeight, cur: stream,
		}, nil
	})
	a.Downloads.SetBrowserResolver(func(ctx context.Context, marker string) (string, map[string]string, error) {
		pageURL, playerURL, season, episode, ok := resolve.ParseBrowserMarker(marker)
		if !ok {
			return "", nil, errors.New("некорректная браузерная ссылка")
		}
		link, err := a.Browser.StreamURL(ctx, pageURL, season, episode)
		if err != nil {
			return "", nil, err
		}
		origin := ""
		if u, perr := url.Parse(playerURL); perr == nil && u.Scheme != "" && u.Host != "" {
			origin = u.Scheme + "://" + u.Host
		}
		return link, map[string]string{
			"User-Agent": resolve.DefaultUA,
			"Origin":     origin,
			"Referer":    playerURL,
		}, nil
	})
	a.Scanner = &library.Scanner{Store: st, Tools: a.Tools, Emit: func(p models.ScanProgress) {
		a.emit("scan:progress", p)
	}}
	return a, nil
}

func (a *App) Close() {
	a.stopSubscriptions()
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
	a.Tools.SetPaths(s.FFmpegPath, s.FFprobePath)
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
		// Сторонние сериалы ищутся в каталоге после скана: нечёткое
		// совпадение ≥ порога, проверка серий, привязка файлов.
		a.runLibrarySync()
	}()
	return nil
}

// allohaSession — сессия Alloha для менеджера загрузок: держит текущий поток и
// открывает следующую сессию, когда серия исчерпала квоту 20% плейлиста.
type allohaSession struct {
	client    *alloha.Client
	player    string
	referer   string
	season    int
	episode   int
	maxHeight int

	mu  sync.Mutex
	cur *alloha.Stream
}

func (s *allohaSession) URL() string { return s.cur.URL }

func (s *allohaSession) Headers() map[string]string { return s.cur.Headers() }

func (s *allohaSession) Refresh(ctx context.Context) (string, map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stream, err := s.client.Resolve(ctx, s.player, s.referer, s.season, s.episode, s.maxHeight)
	if err != nil {
		return "", nil, err
	}
	s.cur.Close()
	s.cur = stream
	return stream.URL, stream.Headers(), nil
}

func (s *allohaSession) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur.Close()
}
