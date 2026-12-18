//go:build !windows

package web

import "os/exec"

func configureTerminalProcess(*exec.Cmd, bool) {}
