package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestNRArrowsSendRadioStepCenters(t *testing.T) {
	for _, step := range []byte{0, 1, 6, 15} {
		want := map[byte]byte{0: 8, 1: 24, 6: 104, 15: 248}[step]
		if got := nrRadioValue(step); got != want || got/nrStepSize != step {
			t.Errorf("NR step %d: CI-V value %d, want %d", step, got, want)
		}
	}
}

func TestNRArrowWaitsForRequestedReadback(t *testing.T) {
	now := time.Now()
	request := nrLevelRequest{step: 7, sentAt: now}
	level := civ.RXValue{Value: nrRadioValue(6), At: now.Add(time.Millisecond)}
	if got := request.currentStep(level, level.At); got != 7 || request.sentAt.IsZero() {
		t.Fatal("an intermediate readback discarded the requested step")
	}
	level.Value = nrRadioValue(7)
	if got := request.currentStep(level, level.At); got != 7 || !request.sentAt.IsZero() {
		t.Fatal("the requested readback was not confirmed")
	}
}
