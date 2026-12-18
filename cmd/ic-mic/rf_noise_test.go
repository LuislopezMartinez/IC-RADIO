package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestRFNoiseProfilesFollowConfirmedBandAndVFO(t *testing.T) {
	before := settings{RFNoiseFloor: map[byte][2]rfNoiseProfile{
		0x05: {{Enabled: true, ThresholdDB: -65}, {ThresholdDB: -75}},
		0x03: {{Enabled: true, ThresholdDB: -55}},
	}}
	data, err := json.Marshal(before)
	if err != nil {
		t.Fatal(err)
	}
	var a app
	if err := json.Unmarshal(data, &a.settings); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	state := civ.State{VFOKnown: true, Frequency: 14200000, FrequencyAt: now, VFOAt: now}
	check := func(db int, enabled bool) {
		t.Helper()
		a.updateNoiseProfile(state, true)
		if n := a.radio.noiseThreshold; n.thresholdDB() != db || n.enabled != enabled {
			t.Fatalf("VFO %d at %d: got %d dB, enabled=%v", state.VFO, state.Frequency, n.thresholdDB(), n.enabled)
		}
	}
	check(-65, true)
	state.VFO, state.VFOAt = 1, now.Add(time.Millisecond)
	check(-70, false)
	state.FrequencyAt = state.VFOAt
	check(-75, false)
	state.Frequency = 7100000
	check(-70, false)
	state.VFO = 0
	check(-55, true)
	state.Frequency = 14200000
	check(-65, true)
}

func TestRFNoiseThreshold(t *testing.T) {
	var noise rfNoiseThreshold
	if noise.thresholdDB() != -70 || noise.displayLevel(10) != 10 {
		t.Fatal("noise threshold should start disabled at −70 dB")
	}
	noise.enabled = true
	if got := noise.displayLevel(10); got != 2.5 {
		t.Fatalf("a −75 dB signal with a −70 dB threshold should display at −78.75 dB, got level %v", got)
	}
	if got := noise.displayLevel(18); got < 14.57 || got > 14.59 {
		t.Fatalf("a −71 dB signal just below the threshold should still be attenuated, got level %v", got)
	}
	for _, level := range []float32{20, 21, 160} {
		if got := noise.displayLevel(level); got != level {
			t.Fatalf("signal at or above threshold changed from %v to %v", level, got)
		}
	}
	noise.delta = rfNoiseMinDB - rfNoiseDefaultDB
	if got := noise.displayLevel(10); got != 10 {
		t.Fatalf("minimum threshold should leave the signal unchanged, got %v", got)
	}
}

func TestRemoteIPNoiseFloorWithoutConfirmedVFO(t *testing.T) {
	a := app{settings: settings{ConnectionMode: connectionRemoteIP, RFNoiseFloor: map[byte][2]rfNoiseProfile{
		0x05: {{Enabled: true, ThresholdDB: -65}},
	}}}
	now := time.Now()
	state := civ.State{Frequency: 14200000, FrequencyAt: now}
	a.updateNoiseProfile(state, true)
	if got := a.radio.noiseKey; got != (rfNoiseKey{0x05, rfNoiseUnknownVFO}) {
		t.Fatalf("unexpected noise profile for unknown VFO: %+v", got)
	}
	a.storeNoiseThreshold(a.radio.noiseKey, rfNoiseThreshold{enabled: true, delta: 35})
	state.VFOKnown, state.VFOAt = true, now.Add(time.Millisecond)
	a.updateNoiseProfile(state, true)
	if a.radio.noiseKey.band != 0 {
		t.Fatal("loaded profile before confirming frequency after VFO change")
	}
	state.FrequencyAt = state.VFOAt
	a.updateNoiseProfile(state, true)
	if got := a.radio.noiseThreshold.thresholdDB(); got != -65 {
		t.Fatalf("the band profile replaced the existing VFO A profile: %d", got)
	}
	state.VFO = 1
	a.updateNoiseProfile(state, true)
	n := a.radio.noiseThreshold
	if n.thresholdDB() != -35 || !n.enabled || n.displayLevel(70) >= 70 {
		t.Fatal("VFO without a saved profile did not inherit the working band threshold")
	}
}
