//go:build windows

package recording

import (
	"os"
	"os/exec"
	"syscall"
)

// ffmpegOutput makes ffmpeg write the reserved path, because Windows cannot
// hand a child process extra file descriptors. The file was created
// exclusively just before, so the name is ours. It also keeps ffmpeg from
// opening a console window.
func ffmpegOutput(cmd *exec.Cmd, output *os.File, path string) {
	for i, arg := range cmd.Args {
		if arg == "pipe:3" {
			cmd.Args[i] = path
		}
	}
	cmd.Args = append(cmd.Args[:1], append([]string{"-y"}, cmd.Args[1:]...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
