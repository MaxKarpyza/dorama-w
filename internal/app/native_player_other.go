//go:build !windows && (!android || server)

package app

import "errors"

// Встроенный плеер собран только для Windows: на остальных платформах
// LibVLC в главное окно не встраивается.

var errNativeUnsupported = errors.New("встроенный плеер доступен только на Windows")

func loadSharedLibrary(string) (uintptr, error) { return 0, errNativeUnsupported }

func createChildWindow(uintptr, nativeRect) (uintptr, error) { return 0, errNativeUnsupported }

func moveChildWindow(uintptr, nativeRect) {}

func destroyChildWindow(uintptr) {}

func hideChildWindow(uintptr) {}

func nativeWindowScale(uintptr) float64 { return 1 }
