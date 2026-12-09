//go:build android && !server

package instance

// Android держит один экземпляр активностью (launch mode) и sync.Once в main.go.

func Acquire(id string) bool { return true }

func Activate(id string) {}
