//go:build windows

package media

import "syscall"

// sysProcAttr hides the console window of child processes (CREATE_NO_WINDOW).
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
