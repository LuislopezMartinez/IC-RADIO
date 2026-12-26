package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	rl "github.com/gen2brain/raylib-go/raylib"
)

func TestCaptureRecorderWAV(t *testing.T) {
	testCaptureRecorder(t, ".wav")
}

func TestCaptureNameEditing(t *testing.T) {
	var field captureTextField
	field.set("qso_20m_001", true)
	field.key(rl.KeyEnd, false, false)
	field.key(rl.KeyLeft, false, false)
	field.key(rl.KeyLeft, false, true)
	start, end := field.selection()
	field.replace(start, end, []rune("7"))
	name, err := captureFilename(string(field.text)+".wav", ".mp3")
	if err != nil || name != "qso_20m_071.mp3" {
		t.Fatalf("edited name = %q, err = %v", name, err)
	}
	if _, err := captureFilename("../otro", ".mp3"); err == nil {
		t.Fatal("accepted a path outside the captures folder")
	}
}

func TestCaptureDefaultNameDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 26, 18, 42, 5, 0, time.Local)
	first := filepath.Join(dir, "qso_20m_2026-12-26_184205_001.wav")
	if err := os.WriteFile(first, []byte("first"), 0600); err != nil {
		t.Fatal(err)
	}
	temp := filepath.Join(dir, "recording.tmp")
	if err := os.WriteFile(temp, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	second, err := saveCaptureDefault(temp, ".wav", "20m", at)
	if err != nil || !strings.HasSuffix(second, "_002.wav") {
		t.Fatalf("second path = %q, err = %v", second, err)
	}
}

func testCaptureRecorder(t *testing.T, extension string) {
	t.Helper()
	var recorder captureRecorder
	session, err := recorder.start(t.TempDir(), extension, 14265000)
	if err != nil {
		t.Fatal(err)
	}
	rx := make([]float32, captureRate/4)
	tx := make([]float32, captureRate/4)
	for i := range rx {
		rx[i], tx[i] = .25, -.25
	}
	recorder.add(rx, false)
	recorder.add(tx, true)
	recorder.stop()
	result := <-session.done
	if result.err != nil {
		t.Fatal(result.err)
	}
	if name := filepath.Base(result.path); !strings.HasPrefix(name, "qso_20m_") || !strings.HasSuffix(name, "_001"+extension) {
		t.Fatalf("unexpected capture name %q", name)
	}
	data, err := os.ReadFile(result.path)
	if err != nil {
		t.Fatal(err)
	}
	if extension == ".wav" {
		if got := captureWAVDuration(result.path); got != time.Second/2 {
			t.Fatalf("duration = %v", got)
		}
		if data[45] != 0x1f || data[45+len(rx)*2] != 0xe0 {
			t.Fatal("expected RX followed by TX in one WAV")
		}
	} else if duration := captureMediaDuration(result.path); duration < 450*time.Millisecond || duration > 750*time.Millisecond {
		t.Fatalf("Windows could not read the generated MP3 duration: %v (%d bytes)", duration, len(data))
	}
}
