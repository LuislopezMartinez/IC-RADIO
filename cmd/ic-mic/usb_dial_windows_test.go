package main

import "testing"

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
