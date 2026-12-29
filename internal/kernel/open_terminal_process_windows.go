//go:build windows

package kernel

import (
	"os/exec"
	"syscall"
)

func configureTerminalProcess(cmd *exec.Cmd, newConsole bool) {
	if newConsole {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x00000010}
	}
}
