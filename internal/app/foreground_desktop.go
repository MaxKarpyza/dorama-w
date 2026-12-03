//go:build !android || server

package app

// syncForeground is a no-op outside Android: there is no foreground service.
func (a *App) syncForeground() {}
