//go:build !android || server

package app

import (
	"fmt"
	"os/exec"
	"runtime"
)

// setupPlatform does nothing outside Android.
func (a *App) setupPlatform() error { return nil }

// openPath opens a file or a link with the system handler.
func openPath(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target)
	case "darwin":
		cmd = exec.Command("open", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	return cmd.Start()
}

// mediaURL returns the URL the webview uses to play a local file.
func mediaURL(fileID int64, absPath string) string {
	return fmt.Sprintf("/media/%d", fileID)
}
