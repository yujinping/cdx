//go:build !windows

package kernel

import "os/exec"

func configureTerminalProcess(*exec.Cmd, bool) {}
