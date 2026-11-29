package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestTXSpectrumSmoothsWithoutChangingAdjacentBins(t *testing.T) {
	now := time.Now()
	var trace txSpectrumTrace
	sweep := civ.Sweep{Low: 14000000, High: 14100000}
	sweep.Levels[42] = 160
	trace.update(sweep, now, now)
	trace.update(sweep, now, now.Add(16*time.Millisecond))
	rise := trace.levels[42]
	if rise <= 0 || rise >= 160 || trace.levels[41] != 0 || trace.levels[43] != 0 {
		t.Fatalf("unexpected attack %v or energy in adjacent bins", rise)
	}
	sweep.Levels[42] = 0
	trace.update(sweep, now, now.Add(32*time.Millisecond))
	if fall := trace.levels[42]; fall >= rise || fall < .9*rise {
		t.Fatalf("unexpected release from %v to %v", rise, fall)
	}
}
