package main

import (
	"encoding/binary"
	"testing"
)

func TestHoldPTTReleasesWithContact(t *testing.T) {
	stopped := false
	tx := mobilePTT{mode: pttHold, cancel: func() { stopped = true }}
	tx.releaseContact()
	if !stopped || tx.cancel != nil {
		t.Fatal("hold PTT remained active after release")
	}
}

func TestLatchedPTTReleasesOnSecondPress(t *testing.T) {
	stopped := false
	ui := console{tx: mobilePTT{
		mode: pttLatch, done: make(chan error, 1),
		cancel: func() { stopped = true },
	}}
	ui.tx.releaseContact()
	if stopped {
		t.Fatal("latched PTT released on finger lift")
	}
	ui.pressPTT()
	if !stopped || ui.tx.cancel != nil {
		t.Fatal("second press did not release latched PTT")
	}
}

func TestPTTButtonFitsBetweenTunerAndTune(t *testing.T) {
	layout := consoleLayout{height: 720}
	_, tuner, _, tune := layout.dialControls()
	ptt := layout.pttButton()
	if ptt.Y <= tuner.Y+tuner.Height || ptt.Y+ptt.Height >= tune.Y ||
		ptt.X <= layout.dialCenter().X+dialRadius || ptt.X+ptt.Width != tuner.X+tuner.Width ||
		ptt.Height <= 120 {
		t.Fatalf("PTT overlaps the dial controls or leaves space unused: %+v", ptt)
	}
}

func TestTXGainLimitsPeaks(t *testing.T) {
	tx := mobilePTT{gainDB: 6}
	quiet := tx.encodePCM([]int16{1000, -1000})
	if got := int16(binary.LittleEndian.Uint16(quiet)); got != 1995 {
		t.Fatalf("+6 dB output = %d, want 1995", got)
	}
	peaks := tx.encodePCM([]int16{-32768, 32767})
	if neg, pos := int16(binary.LittleEndian.Uint16(peaks)), int16(binary.LittleEndian.Uint16(peaks[2:])); neg != -31128 || pos != 31127 {
		t.Fatalf("limited peaks = %d, %d", neg, pos)
	}
	tx.gainDB = 0
	original := tx.encodePCM([]int16{-32768, 32767})
	if neg, pos := int16(binary.LittleEndian.Uint16(original)), int16(binary.LittleEndian.Uint16(original[2:])); neg != -32768 || pos != 32767 {
		t.Fatalf("0 dB changed PCM: %d, %d", neg, pos)
	}
}
