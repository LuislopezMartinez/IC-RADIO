package main

import (
	"math"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestSpectrumTraceMovesBetweenSweeps(t *testing.T) {
	var trace spectrumTrace
	trace.bins[0], trace.target[0] = floorDB, ceilingDB
	trace.bins[1], trace.target[1] = ceilingDB, floorDB
	trace.advance(1.0 / 60)
	if trace.bins[0] <= floorDB || trace.bins[0] >= ceilingDB ||
		trace.bins[1] <= floorDB || trace.bins[1] >= ceilingDB {
		t.Fatalf("trace jumped or did not move: %v", trace.bins[:2])
	}
	if trace.bins[0]-floorDB <= ceilingDB-trace.bins[1] {
		t.Fatal("rising signal should respond faster than a falling signal")
	}
	inSteps, oneStep := trace, trace
	inSteps.advance(0.02)
	inSteps.advance(0.03)
	oneStep.advance(0.05)
	if math.Abs(float64(inSteps.bins[0]-oneStep.bins[0])) > 0.0001 {
		t.Fatal("smoothing changed with frame cadence")
	}
}

func TestSpectrumTraceFollowsRFOnPan(t *testing.T) {
	var trace spectrumTrace
	for i := range trace.target {
		trace.bins[i] = floorDB
		trace.target[i] = -100
	}
	trace.bins[42] = -50
	trace.retune(1000, binCount-1, 1002, binCount-1)
	if trace.bins[40] != -50 || trace.bins[binCount-1] != -100 {
		t.Fatal("pan did not keep the signal at its RF frequency or seed the new edge")
	}
	trace.retune(1002, binCount-1, 1500, binCount-1)
	if trace.bins != trace.target {
		t.Fatal("non-overlapping ranges should start from the new sweep")
	}
}

func TestSpectrumSwitchesToFreshTransmitSweep(t *testing.T) {
	now := time.Now()
	ui := console{}
	ui.live.lan.Ready = true
	radio := &ui.live.state
	radio.TXKnown = true
	radio.Sweep = civ.Sweep{Low: 14020000, High: 14070000, At: now}
	ui.updateSpectrum(now, 0)
	if got := ui.displaySpectrum(); got.lowHz != radio.Sweep.Low {
		t.Fatal("RX did not show the receive sweep")
	}

	radio.TX, radio.ScopeDuringTX = true, true
	radio.TXSince = now.Add(time.Millisecond)
	radio.TXSweep = civ.Sweep{Low: 14045000, High: 14055000, At: now}
	ui.updateSpectrum(radio.TXSince, 0)
	if got := ui.displaySpectrum(); got != &ui.txSpectrum || got.spanHz != 0 {
		t.Fatal("TX showed a sweep from before this transmission")
	}

	radio.TXSweep.At = radio.TXSince.Add(time.Millisecond)
	radio.TXSweep.Levels[0] = 160
	ui.updateSpectrum(radio.TXSweep.At, 0)
	if got := ui.displaySpectrum(); got.lowHz != radio.TXSweep.Low || got.trace.bins[0] != ceilingDB {
		t.Fatal("TX did not show the transmitted sweep")
	}

	ui.updateSpectrum(radio.TXSweep.At.Add(1500*time.Millisecond), 0)
	if got := ui.displaySpectrum(); got.spanHz != 0 {
		t.Fatal("expired TX sweep remained visible")
	}
	radio.TX = false
	radio.Sweep.At = now.Add(1600 * time.Millisecond)
	ui.updateSpectrum(radio.Sweep.At, 0)
	if got := ui.displaySpectrum(); got != &ui.spectrum || got.lowHz != radio.Sweep.Low {
		t.Fatal("RX did not resume after transmission")
	}
}

func TestTransmitZoomPreservesRFPeakPosition(t *testing.T) {
	const center = 14245000
	now := time.Now()
	sweep := civ.Sweep{Low: center - 23700, High: center + 23700, Center: center, At: now}
	sweep.Levels[257] = 160 // Original samples are spaced by 100 Hz, so this is +2 kHz.
	var view spectrum
	view.updateLive(sweep, now, txViewHz)
	if view.lowHz != center-5000 || view.spanHz != 10000 || view.centerHz != center {
		t.Fatalf("unexpected TX viewport: low %d, span %d, center %d", view.lowHz, view.spanHz, view.centerHz)
	}
	peak := 0
	for i, level := range view.trace.bins {
		if level > view.trace.bins[peak] {
			peak = i
		}
	}
	hz := view.lowHz + int64(peak)*view.spanHz/(binCount-1)
	if delta := hz - (center + 2000); delta < -40 || delta > 40 {
		t.Fatalf("peak moved to %d Hz after zoom", hz)
	}

	sweep.Low, sweep.High = center-2500, center+2500
	sweep.At = now.Add(time.Millisecond)
	view.updateLive(sweep, sweep.At, txViewHz)
	if view.lowHz != sweep.Low || view.spanHz != 5000 {
		t.Fatal("zoom extended past the available RF sweep")
	}
}
