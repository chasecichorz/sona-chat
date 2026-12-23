//go:build !windows

package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"syscall"
)

// startFIFO makes the command pipe (a FIFO only you may write to) and sends
// each line written to it as a command. It stays open for the next writer.
func startFIFO(path string, commands chan<- string) error {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeNamedPipe == 0 {
			return fmt.Errorf("%s exists and is not a command pipe", path)
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := syscall.Mkfifo(path, 0600); err != nil {
		return err
	}
	// Opened for reading and writing, so it never reaches its end when a
	// writer goes away.
	file, err := os.OpenFile(path, os.O_RDWR, os.ModeNamedPipe)
	if err != nil {
		return err
	}
	go func() {
		reader := bufio.NewReader(file)
		for {
			line, err := reader.ReadString('\n')
			if line = strings.TrimSpace(line); line != "" {
				commands <- line
			}
			if err != nil {
				return
			}
		}
	}()
	return nil
}
