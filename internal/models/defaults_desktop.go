//go:build !android

package models

import (
	"os"
	"path/filepath"
)

// DefaultDownloadDir returns ~/Videos/DoramaW.
func DefaultDownloadDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "Downloads"
	}
	return filepath.Join(home, "Videos", "DoramaW")
}
