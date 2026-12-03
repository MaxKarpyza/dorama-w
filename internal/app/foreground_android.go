//go:build android && !server

package app

import (
	"github.com/wailsapp/wails/v3/pkg/application"
)

// foregroundServicePayload is the ongoing notification of the foreground
// service that keeps the process alive while downloads run.
const foregroundServicePayload = `{"title":"DoramaW","text":"Идут загрузки"}`

// syncForeground starts the foreground service while the queue holds active
// downloads and stops it afterwards. The bridge call is made only when the
// state changes.
func (a *App) syncForeground() {
	active := a.activeDownloads()
	a.fgMu.Lock()
	defer a.fgMu.Unlock()
	if active == a.fgActive {
		return
	}
	a.fgActive = active
	if active {
		application.Android.StartForegroundService(foregroundServicePayload)
		return
	}
	application.Android.StopForegroundService()
}

// activeDownloads reports whether the queue holds pending or running jobs.
func (a *App) activeDownloads() bool {
	jobs, err := a.Store.UnfinishedJobs()
	if err != nil {
		return false
	}
	return len(jobs) > 0
}
