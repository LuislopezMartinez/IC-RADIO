package main

import "testing"

func TestExternalDialUsesOperationStep(t *testing.T) {
	a := &app{}
	const frequency int64 = 7100000

	a.applyDialAction(usbRaise, frequency, true)
	if got := a.radio.wheel.target; got != frequency+100 {
		t.Fatalf("initial dial target = %d, want %d", got, frequency+100)
	}

	a.radio.digitStep = 1
	a.applyDialAction(usbToggle, 0, false)
	if a.radio.step != tuningFineIndex || a.radio.digitStep != 0 {
		t.Fatal("first press should select 10 Hz and clear the selected digit")
	}

	a.applyDialAction(usbToggle, 0, false)
	if a.radio.step != tuningCoarseIndex {
		t.Fatal("second press should select 1 kHz")
	}
	a.applyDialAction(usbLower, frequency, true)
	if got := a.radio.wheel.step; got != 1000 {
		t.Fatalf("dial step = %d, want 1000", got)
	}
}
