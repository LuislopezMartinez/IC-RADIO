//go:build !windows

package main

import (
	"os"
	"os/exec"
	"runtime"
)

func moveCapture(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}

func openCapturePath(path string) error {
	tool := "xdg-open"
	if runtime.GOOS == "darwin" {
		tool = "open"
	}
	return exec.Command(tool, path).Run()
}
