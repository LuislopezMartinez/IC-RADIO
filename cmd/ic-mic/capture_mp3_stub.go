//go:build !windows || !cgo

package main

import (
	"errors"
	"time"
)

func openMP3Capture(string) (captureSink, error) {
	return nil, errors.New("el codificador MP3 requiere la compilación Windows con CGO")
}

func captureMediaDuration(string) time.Duration { return -1 }
