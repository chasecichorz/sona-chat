//go:build !windows

package recording

import (
	"os"
	"os/exec"
)

func ffmpegOutput(cmd *exec.Cmd, output *os.File, path string) {
	cmd.ExtraFiles = []*os.File{output}
}
