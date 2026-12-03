//go:build android

package models

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DefaultDownloadDir returns the app-specific external files directory:
// /storage/emulated/0/Android/data/<pkg>/files/Downloads. It is writable
// without any runtime permission.
func DefaultDownloadDir() string {
	return filepath.Join(externalFilesDir(), "Downloads")
}

// externalFilesDir returns /storage/emulated/0/Android/data/<pkg>/files.
func externalFilesDir() string {
	root := os.Getenv("EXTERNAL_STORAGE")
	if root == "" {
		root = "/storage/emulated/0"
	}
	return filepath.Join(root, "Android", "data", androidPackage(), "files")
}

// androidPackage reads the package name from /proc/self/cmdline.
func androidPackage() string {
	return androidPackageOnce()
}

var androidPackageOnce = sync.OnceValue(func() string {
	const fallback = "ru.doramaw.app"
	raw, err := os.ReadFile("/proc/self/cmdline")
	if err != nil {
		return fallback
	}
	name := strings.TrimSpace(strings.SplitN(string(raw), "\x00", 2)[0])
	if name == "" {
		return fallback
	}
	return name
})
