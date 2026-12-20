package main

import (
	"testing"
	"time"
)

func TestModulationCheckWaitsForContinuousReadiness(t *testing.T) {
	var setup modulationSetup
	start := time.Now()
	if setup.settled(start, true) ||
		setup.settled(start.Add(modulationSettlingTime-time.Millisecond), true) {
		t.Fatal("started modulation check without a stable link")
	}
	if setup.settled(start.Add(modulationSettlingTime), false) {
		t.Fatal("a standby or interrupted link was considered ready")
	}
	recovered := start.Add(9 * time.Second)
	if setup.settled(recovered, true) ||
		!setup.settled(recovered.Add(modulationSettlingTime), true) {
		t.Fatal("modulation check did not wait again after reconnecting")
	}
}
