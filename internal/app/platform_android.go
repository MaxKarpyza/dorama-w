//go:build android && !server

package app

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"doramaw/internal/media"
)

// setupPlatform prepares the Android specifics: a writable temporary
// directory for ffmpeg/ffprobe and the paths of the bundled binaries.
func (a *App) setupPlatform() error {
	tmpDir := filepath.Join(a.CacheDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	media.SetTempDir(tmpDir)
	a.normalizeToolPaths()
	return nil
}

// normalizeToolPaths points ffmpeg/ffprobe at the binaries bundled with the
// app: on Android there is no "ffmpeg" in PATH, and the path of a previous
// install becomes invalid after a reinstall.
func (a *App) normalizeToolPaths() {
	changed := false
	if isBundledTool(a.settings.FFmpegPath, "libffmpeg.so") {
		if path := media.DefaultFFmpeg(); path != "" {
			a.settings.FFmpegPath = path
			changed = true
		}
	}
	if isBundledTool(a.settings.FFprobePath, "libffprobe.so") {
		if path := media.DefaultFFprobe(); path != "" {
			a.settings.FFprobePath = path
			changed = true
		}
	}
	if changed {
		_ = a.Store.SaveSettings(a.settings)
	}
}

// isBundledTool reports whether the tool path has to point at the bundled
// binary: it is empty, the desktop default, or a stale path of an earlier
// install.
func isBundledTool(path, base string) bool {
	if path == "" || path == "ffmpeg" || path == "ffprobe" {
		return true
	}
	if filepath.Base(path) != base {
		return false
	}
	// Stale only when the binary is really missing: os.Stat on the native lib
	// dir may be denied by SELinux even though exec works, so prefer the
	// current dir when it matches.
	return !media.Exists(path)
}

// openPath opens a link in the system browser. Local files and folders cannot
// be opened on Android, so the user is pointed to a file manager instead.
func openPath(target string) error {
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		application.Mobile.OpenURL(target)
		return nil
	}
	return errors.New("на Android откройте папку в проводнике: " + target)
}

// mediaURL returns the URL the webview uses to play a local file. The Java
// bridge serves it from disk with HTTP Range support, while the Go asset
// handler would load the whole file into memory.
func mediaURL(fileID int64, absPath string) string {
	return "/__file/" + base64.RawURLEncoding.EncodeToString([]byte(absPath))
}
