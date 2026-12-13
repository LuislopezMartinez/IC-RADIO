package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestAndroidPTTConfirmationDistinguishesRXFromDelayedTelemetry(t *testing.T) {
	now := time.Now()
	start := now.Add(-time.Second)
	pending := mobileMic{started: start}
	if got := pending.txConfirmationError(civ.State{}, now); got != "" {
		t.Fatal(got)
	}
	if got := pending.txConfirmationError(civ.State{}, now.Add(time.Second)); got == "" {
		t.Fatal("unconfirmed PTT was allowed to continue")
	}
	active := mobileMic{started: start, confirmedTXAt: now.Add(-time.Second)}
	if got := active.txConfirmationError(civ.State{TX: true, TXAt: active.confirmedTXAt}, now); got != "" {
		t.Fatal(got)
	}
	if got := active.txConfirmationError(civ.State{TXAt: now}, now); got == "" {
		t.Fatal("a fresh RX report did not stop TX")
	}
}
