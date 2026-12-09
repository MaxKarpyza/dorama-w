package app

import "doramaw/internal/models"

// Публичные методы плеера одинаковы на всех платформах: биндинги фронтенда
// не должны зависеть от того, чем открывается видео. Реализация — в
// native_player_desktop.go (встроенный LibVLC) и native_player_android.go
// (Activity).

// OpenNative открывает встроенный плеер с плейлистом серий.
func (p *PlayerService) OpenNative(playlistJSON string) error { return p.openNative(playlistJSON) }

// CloseNative закрывает встроенный плеер и возвращает сохранённые позиции.
func (p *PlayerService) CloseNative() error { return p.closeNative() }

// NativeCommand выполняет команду управления: toggle, play, pause, seek,
// next, prev, rate, volume, subtitle_next, subtitle_off, audio_next.
func (p *PlayerService) NativeCommand(action string, value float64) error {
	return p.nativeCommand(action, value)
}

// NativeState возвращает текущее состояние встроенного плеера.
func (p *PlayerService) NativeState() (models.NativePlayerState, error) { return p.nativeState() }

// SetNativeRect задаёт положение и размер видео в CSS-пикселях окна.
func (p *PlayerService) SetNativeRect(x, y, w, h float64) error { return p.setNativeRect(x, y, w, h) }

// SetNativeFullscreen переключает полноэкранный режим главного окна.
func (p *PlayerService) SetNativeFullscreen(on bool) error { return p.setNativeFullscreen(on) }
