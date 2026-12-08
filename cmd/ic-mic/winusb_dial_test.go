package main

import "testing"

func TestWinUSBReportMatchesLiebeWHRawInput(t *testing.T) {
	tests := []struct {
		packet []byte
		code   string
	}{
		{[]byte{0x80, 0, 0, 0}, "HID 0080000000"},
		{[]byte{0, 0x01, 0, 0}, "HID 0000010000"},
		{[]byte{0x10, 0, 0, 0}, "HID 0010000000"},
		{[]byte{0, 0, 0, 0}, ""},
		{[]byte{0x80}, ""},
	}
	for _, test := range tests {
		if got := winUSBReport(test.packet); got != test.code {
			t.Errorf("packet % X: got %q, want %q", test.packet, got, test.code)
		}
	}
}
