//go:build !windows

package download

import "os/exec"

func applyHidden(cmd *exec.Cmd) {}
