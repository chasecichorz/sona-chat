//go:build windows

package core

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a notification program from opening a console window.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
