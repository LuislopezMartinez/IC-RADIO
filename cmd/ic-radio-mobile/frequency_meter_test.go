package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestFrequencyMeterUsesCurrentRadioReadings(t *testing.T) {
	now := time.Now()
	state := civ.State{TXKnown: true}
	state.Meters[0x02], state.MeterAt[0x02] = 95, now
	rx := readFrequencyMeter(state, true, now)
	if !rx.valid || rx.tx || rx.reading != "S7" {
		t.Fatalf("RX: %+v", rx)
	}

	state.TX, state.TXSince = true, now.Add(100*time.Millisecond)
	at := now.Add(200 * time.Millisecond)
	state.Meters[0x12], state.MeterAt[0x12] = 38, at
	if tx := readFrequencyMeter(state, true, at); tx.valid || tx.label != "ROE" {
		t.Fatalf("ROE available without forward power: %+v", tx)
	}
	state.Meters[0x11], state.MeterAt[0x11] = 30, at
	if tx := readFrequencyMeter(state, true, at); !tx.valid || tx.reading != "1,4:1" {
		t.Fatalf("TX: %+v", tx)
	}
	if tx := readFrequencyMeter(state, true, at.Add(1500*time.Millisecond)); tx.valid {
		t.Fatalf("stale ROE remained available: %+v", tx)
	}
	state.TX = false
	if rx := readFrequencyMeter(state, true, at); rx.valid || rx.tx {
		t.Fatalf("old RX sample remained available after TX: %+v", rx)
	}
}
