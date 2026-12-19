package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
)

func TestTXTelemetryCalibratesAndRejectsStaleReadings(t *testing.T) {
	now := time.Now()
	state := civ.State{TX: true, TXSince: now.Add(-time.Second)}
	for code, value := range map[byte]int{0x11: 143, 0x12: 48, 0x13: 60, 0x14: 130, 0x15: 13, 0x16: 146} {
		state.Meters[code], state.MeterAt[code] = value, now
	}
	readings := txReadings(state, true, now)
	for i, want := range []float64{50, 1.5, 50, 10, 15, 15} {
		if !readings[i].available || readings[i].value != want {
			t.Fatalf("%s: got %v, want %v", readings[i].label, readings[i], want)
		}
	}
	state.Meters[0x11] = 0
	state.MeterAt[0x16] = state.TXSince.Add(-time.Millisecond)
	readings = txReadings(state, true, now)
	if readings[1].available || readings[4].available {
		t.Fatal("displayed SWR with no RF or reused a previous TX reading")
	}
}

func TestRemotePTTUsesConfirmedRadioState(t *testing.T) {
	state := icomlan.State{Ready: true, TXKnown: true}
	if got := remotePTTStatus(state, true, false); got != remotePTTStarting {
		t.Fatal(got)
	}
	state.TX = true
	if got := remotePTTStatus(state, true, false); got != remotePTTTX {
		t.Fatal(got)
	}
	if got := remotePTTStatus(state, true, true); got != remotePTTReleasing {
		t.Fatal(got)
	}
	state.TX = false
	if got := remotePTTStatus(state, false, false); got != remotePTTRX {
		t.Fatal(got)
	}
	state.TXKnown = false
	if got := remotePTTStatus(state, false, false); got != remotePTTUnknown {
		t.Fatal(got)
	}
}

func TestRemotePowerDisplayStabilizesSmallChangesAndExpires(t *testing.T) {
	now := time.Now()
	var usb, remote txMeterDisplay
	var meters [6]txReading
	meters[0] = txReading{code: 0x11, value: 17, limit: 100, available: true}
	usb.update(meters, now, now, false)
	remote.update(meters, now, now, true)
	for step := 1; step <= 60; step++ {
		usb.update(meters, now, now.Add(time.Duration(step)*16*time.Millisecond), false)
		remote.update(meters, now, now.Add(time.Duration(step)*16*time.Millisecond), true)
	}
	meters[0].value = 12
	at := now.Add(1100 * time.Millisecond)
	local := usb.update(meters, now, at, false)
	lan := remote.update(meters, now, at, true)
	if lan[0].value <= local[0].value || lan[0].value > 17 {
		t.Fatalf("Po USB = %.2f, Remote-IP = %.2f", local[0].value, lan[0].value)
	}
	meters[0].available = false
	missing := remote.update(meters, now, at.Add(100*time.Millisecond), true)
	if missing[0].available || remote.position[0] != 0 {
		t.Fatal("retained expired Po")
	}
}

func TestTXMeterDisplayRespondsQuicklyAndLetsPowerFallGradually(t *testing.T) {
	start := time.Now()
	var display txMeterDisplay
	readings := [6]txReading{
		{code: 0x11, value: 100, limit: 100, available: true},
		{code: 0x12, value: 2.5, limit: 3, available: true},
	}
	display.update(readings, start, start, false)
	peak := display.update(readings, start, start.Add(90*time.Millisecond), false)
	if peak[0].value < 60 || peak[0].value > 65 || peak[1].value != 2.5 {
		t.Fatalf("unexpected attack or SWR reading: %+v", peak)
	}

	readings[0].value = 0
	falling := display.update(readings, start, start.Add(180*time.Millisecond), false)
	if falling[0].value < 45 || falling[0].value >= peak[0].value {
		t.Fatalf("power should fall gradually, got %.1f after %.1f", falling[0].value, peak[0].value)
	}

	readings[0].available = false
	missing := display.update(readings, start, start.Add(270*time.Millisecond), false)
	if missing[0].available || display.position[0] != 0 {
		t.Fatal("display retained unavailable power")
	}
}
