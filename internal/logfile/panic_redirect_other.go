//go:build !android

package logfile

// RedirectPanicLog: вне Android падение Go-runtime видно в консоли и в
// системном журнале, отдельный файл не нужен.
func RedirectPanicLog(dataDir string) {}
