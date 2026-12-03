package main

import (
	"embed"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/app"
	"doramaw/internal/models"
)

//go:embed all:frontend/dist
var assets embed.FS

var version = "0.2.39"

// Android пересоздаёт активность и вызывает main повторно в том же процессе,
// поэтому регистрация событий и запуск GUI выполняются один раз на процесс.
var registerEventsOnce sync.Once
var runGUIOnce sync.Once

func init() {
	registerEventsOnce.Do(func() {
		application.RegisterEvent[models.DownloadProgress]("download:progress")
		application.RegisterEvent[models.DownloadState]("download:state")
		application.RegisterEvent[models.ScanProgress]("scan:progress")
		application.RegisterEvent[models.ScanResult]("scan:done")
		application.RegisterEvent[models.LibraryChanged]("library:changed")
	})
}

func main() {
	runGUIOnce.Do(func() {
		if err := runGUI(); err != nil {
			log.Fatal(err)
		}
	})
}

// runGUI создаёт приложение и запускает цикл событий Wails.
func runGUI() error {
	dataDir := resolveDataDir()
	a, err := app.New(dataDir, version)
	if err != nil {
		return err
	}
	defer a.Close()

	var mainWindow *application.WebviewWindow
	wailsApp := application.New(application.Options{
		Name:        "DoramaW",
		Description: "Каталог дорам с загрузками",
		Services: []application.Service{
			application.NewService(app.NewSettingsService(a)),
			application.NewService(app.NewCatalogService(a)),
			application.NewService(app.NewLibraryService(a)),
			application.NewService(app.NewDownloadService(a)),
			application.NewService(app.NewPlayerService(a)),
			application.NewService(app.NewEpisodeService(a)),
		},
		Assets: application.AssetOptions{Handler: a.AssetHandler(assets)},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "app.doramaw.desktop",
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				if mainWindow != nil {
					mainWindow.Restore()
					mainWindow.Focus()
				}
			},
		},
		Windows: application.WindowsOptions{
			WebviewUserDataPath: filepath.Join(dataDir, "webview"),
		},
	})
	a.Wails = wailsApp

	mainWindow = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "DoramaW",
		Width:            1360,
		Height:           860,
		MinWidth:         1024,
		MinHeight:        680,
		BackgroundColour: application.NewRGB(12, 12, 14),
		URL:              "/",
	})

	return wailsApp.Run()
}

// resolveDataDir: на Android — приватный каталог приложения, на десктопе —
// портативный каталог `data` рядом с exe (или %APPDATA%\DoramaW).
func resolveDataDir() string {
	if dir := os.Getenv("DORAMAW_DATA_DIR"); dir != "" {
		return dir
	}
	if storagePath := application.Mobile.StoragePath(); storagePath != "" {
		return storagePath
	}
	legacy := ""
	if appData := os.Getenv("APPDATA"); appData != "" {
		legacy = filepath.Join(appData, "DoramaW")
	}
	exe, err := os.Executable()
	base := "."
	if err == nil {
		base = filepath.Dir(exe)
	}
	portable := filepath.Join(base, "data")
	if _, err := os.Stat(filepath.Join(portable, "db", "doramaw.db")); err != nil {
		seedPortable(legacy, portable)
	}
	return portable
}

// seedPortable copies the essential data (database, device id) from the legacy
// install once, so a portable copy keeps the user's settings and library.
// Caches (images, thumbs, webview) are regenerated and are not copied.
func seedPortable(legacy, portable string) {
	if legacy == "" {
		return
	}
	legacyDB := filepath.Join(legacy, "db", "doramaw.db")
	if _, err := os.Stat(legacyDB); err != nil {
		return
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := legacyDB + suffix
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := copyFile(src, filepath.Join(portable, "db", "doramaw.db"+suffix)); err != nil {
			log.Printf("перенос данных: %v", err)
			return
		}
	}
	if err := copyFile(filepath.Join(legacy, "adrama-device"), filepath.Join(portable, "adrama-device")); err != nil && !os.IsNotExist(err) {
		log.Printf("перенос id устройства: %v", err)
	}
	log.Printf("данные перенесены из %s в %s", legacy, portable)
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}
