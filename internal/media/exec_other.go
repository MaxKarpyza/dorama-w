//go:build !windows

package media

import "syscall"

func sysProcAttr() *syscall.SysProcAttr { return nil }
