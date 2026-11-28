//go:build windows

package download

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

func applyHidden(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
