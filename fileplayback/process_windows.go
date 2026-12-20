//go:build windows

package fileplayback

import (
	"os/exec"
	"syscall"
)

// createNoWindow keeps ffmpeg from opening a console window over the
// program the person is using.
const createNoWindow = 0x08000000

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

func terminateProcessGroup(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
