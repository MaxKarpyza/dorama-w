package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/app"
	"doramaw/internal/models"
)

//go:embed all:frontend/dist
var assets embed.FS

var version = "0.1.0"

func init() {
	application.RegisterEvent[models.DownloadProgress]("download:progress")
	application.RegisterEvent[models.DownloadState]("download:state")
	application.RegisterEvent[models.ScanProgress]("scan:progress")
	application.RegisterEvent[models.ScanResult]("scan:done")
	application.RegisterEvent[models.LibraryChanged]("library:changed")
}

func main() {
	dataDir := resolveDataDir()
	a, err := app.New(dataDir, version)
	if err != nil {
		log.Fatal(err)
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

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}

func resolveDataDir() string {
	if dir := os.Getenv("DORAMAW_DATA_DIR"); dir != "" {
		return dir
	}
	if exe, err := os.Executable(); err == nil {
		portable := filepath.Join(filepath.Dir(exe), "data")
		if info, err := os.Stat(portable); err == nil && info.IsDir() {
			return portable
		}
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "DoramaW")
	}
	return "data"
}
