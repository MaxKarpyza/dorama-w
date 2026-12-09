//go:build server

package instance

// Server-сборка запускается в контейнере/на сервере и не имеет окна; лок ей не нужен.

func Acquire(id string) bool { return true }

func Activate(id string) {}
