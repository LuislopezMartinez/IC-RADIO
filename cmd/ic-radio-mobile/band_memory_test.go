package main

import (
	"path/filepath"
	"testing"
)

func TestBandMemorySurvivesRestartByRadioAndVFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bands.json")
	m := loadBandMemory(path)
	a := bandSetting{Frequency: 14123000, Mode: 2}
	b := bandSetting{Frequency: 14020000, Mode: 3}
	m.remember("radio", 0, a)
	m.remember("radio", 1, b)
	if err := m.save(); err != nil {
		t.Fatal(err)
	}
	reloaded := loadBandMemory(path)
	band := bandIndex(a.Frequency)
	if reloaded.recall("radio", 0, band, 1) != a || reloaded.recall("radio", 1, band, 1) != b {
		t.Fatal("VFO band memories did not survive reload")
	}
	if got := reloaded.recall("another-radio", 0, band, 1); got.Frequency != bandPresets[band].hz || got.Mode != 1 {
		t.Fatalf("radio memory leaked into another profile: %+v", got)
	}
}
