//go:build android && !server

package app

import (
	"errors"

	"doramaw/internal/models"
)

// На Android встроенного LibVLC в главном окне нет: плеер — отдельная
// PlayerActivity, которую JS открывает через wails.openNativePlayer. Методы
// оставлены заглушками, чтобы биндинги совпадали с десктопом.

// nativePlayer на Android не нужен: состояние живёт в Activity.
type nativePlayer struct{}

var errNativeActivity = errors.New("нативный плеер на Android запускается через Activity")

func (p *PlayerService) openNative(string) error { return errNativeActivity }

func (p *PlayerService) closeNative() error { return nil }

func (p *PlayerService) nativeCommand(string, float64) error { return errNativeActivity }

func (p *PlayerService) nativeState() (models.NativePlayerState, error) {
	return models.NativePlayerState{}, nil
}

func (p *PlayerService) setNativeRect(float64, float64, float64, float64) error {
	return errNativeActivity
}

func (p *PlayerService) setNativeFullscreen(bool) error { return errNativeActivity }
