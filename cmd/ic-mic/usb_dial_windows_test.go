package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
)

type backgroundDialTestRadio struct {
	remote.Radio
	state civ.State
	tunes []int64
}

func (r *backgroundDialTestRadio) Snapshot() civ.State { return r.state }

func (r *backgroundDialTestRadio) Tune(hz int64) bool {
	r.tunes = append(r.tunes, hz)
	return true
}

func TestBackgroundWinUSBTuning(t *testing.T) {
	tests := []struct {
		name       string
		configure  func(*app, *backgroundDialTestRadio)
		foreground bool
		wantTune   bool
	}{
		{name: "unfocused or minimized", wantTune: true},
		{name: "foreground", foreground: true},
		{name: "opted out", configure: func(a *app, _ *backgroundDialTestRadio) { a.settings.USBDial.Background = false }},
		{name: "HID mode", configure: func(a *app, _ *backgroundDialTestRadio) { a.settings.USBDial.WinUSB = false }},
		{name: "learning bindings", configure: func(a *app, _ *backgroundDialTestRadio) { a.usbDial.learning = 1 }},
		{name: "TX", configure: func(_ *app, r *backgroundDialTestRadio) { r.state.TX = true }},
		{name: "TX state unknown", configure: func(_ *app, r *backgroundDialTestRadio) { r.state.TXKnown = false }},
		{name: "disconnected", configure: func(_ *app, r *backgroundDialTestRadio) { r.state.LastReply = time.Time{} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			radio := &backgroundDialTestRadio{state: civ.State{
				Frequency: 14200000, FrequencyAt: now, LastReply: now, TXKnown: true,
			}}
			a := app{radio: radioPanel{session: radio, page: pageAudio}}
			a.settings.USBDial.WinUSB, a.settings.USBDial.Background = true, true
			a.settings.USBDial.WinUSBBindings = [3]usbEvent{
				{Path: winUSBDialPath, Code: "up"}, {Path: winUSBDialPath, Code: "down"}, {Path: winUSBDialPath, Code: "button"},
			}
			a.usbDial.winUSBStatus.connected = true
			a.usbDial.events = []usbInputEvent{
				{usbEvent: usbEvent{Path: winUSBDialPath, Code: "up"}},
				{usbEvent: usbEvent{Path: winUSBDialPath, Code: "up"}},
				{usbEvent: usbEvent{Path: winUSBDialPath, Code: "down"}},
				{usbEvent: usbEvent{Path: winUSBDialPath, Code: "button"}},
				{usbEvent: usbEvent{Path: "keyboard", Code: "up"}},
			}
			if tc.configure != nil {
				tc.configure(&a, radio)
			}
			a.updateBackgroundUSBDial(now, tc.foreground)
			a.usbDial.events = nil
			if len(radio.tunes) != 0 {
				t.Fatal("sent a command before the dial gesture settled")
			}
			a.updateBackgroundUSBDial(now.Add(wheelSettleDelay), tc.foreground)
			if tc.wantTune {
				if len(radio.tunes) != 1 || radio.tunes[0] != 14200100 {
					t.Fatalf("unexpected background frequency commands: %v", radio.tunes)
				}
			} else if len(radio.tunes) != 0 {
				t.Fatalf("background tuning should be blocked: %v", radio.tunes)
			}
			if a.radio.step != 0 || a.radio.wheel.target != 0 {
				t.Fatal("background events changed the foreground step or wheel")
			}
		})
	}
}

func TestVolumeMessageFilter(t *testing.T) {
	tests := []struct {
		name                    string
		message, wParam, lParam uintptr
		want                    bool
	}{
		{"keyboard volume up", 0x0319, 0, 10 << 16, true},
		{"HID volume down", 0x0319, 0, (0x8000 | 9) << 16, true},
		{"HID mute with key state", 0x0319, 0, (0x8000|8)<<16 | 4, true},
		{"next track", 0x0319, 0, 11 << 16, false},
		{"volume virtual key", 0x0100, 0xaf, 0, true},
		{"volume virtual key release", 0x0105, 0xae, 0, true},
		{"ordinary keyboard key", 0x0100, 0x41, 0, false},
		{"raw input", 0x00ff, 0xaf, 10 << 16, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isVolumeMessage(tc.message, tc.wParam, tc.lParam); got != tc.want {
				t.Fatalf("isVolumeMessage = %t, want %t", got, tc.want)
			}
		})
	}
}
