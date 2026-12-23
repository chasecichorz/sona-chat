//go:build windows

package main

import "errors"

func startFIFO(path string, commands chan<- string) error {
	return errors.New("the command pipe needs Linux")
}
