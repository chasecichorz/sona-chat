//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "SonaChat.exe is the Windows window of Sona Chat. On Linux, use Barnard itself (the terminal client) or cmd/barnard-headless.")
	os.Exit(2)
}
