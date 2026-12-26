//go:build windows && cgo

package main

import "testing"

func TestCaptureRecorderMP3(t *testing.T) {
	testCaptureRecorder(t, ".mp3")
}
