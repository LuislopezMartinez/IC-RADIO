package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/rfband"
)

func TestCoverageUsesWindowsBandForTuningBeyondEdge(t *testing.T) {
	radio := liveRadio{}
	limits, ok := rfband.Limits(radio.coverageCode(7230000))
	if !ok || limits != [2]int64{7000000, 7200000} {
		t.Fatalf("40 m coverage beyond the band edge: got %v, registered=%v", limits, ok)
	}
	if _, ok := rfband.Limits(radio.coverageCode(5357000)); ok {
		t.Fatal("added coverage for a band without a Windows display reference")
	}
}

func TestCoverageRetainsSelectedBandPerVFO(t *testing.T) {
	now := time.Now()
	radio := liveRadio{selectedBand: [2]byte{0x06}}
	radio.state.VFOKnown = true
	radio.state.VFOAt, radio.state.FrequencyAt = now, now
	if got := radio.coverageCode(21050000); got != 0x06 {
		t.Fatalf("VFO A lost its selected band: %x", got)
	}
	radio.state.VFO = 1
	if got := radio.coverageCode(21050000); got != 0x07 {
		t.Fatalf("VFO B inherited the wrong band: %x", got)
	}
	radio.state.VFOAt = now.Add(time.Second)
	if got := radio.coverageCode(21050000); got != 0 {
		t.Fatalf("stale frequency reported coverage for VFO B: %x", got)
	}
}
