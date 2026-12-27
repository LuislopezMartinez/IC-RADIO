package main

import (
	"errors"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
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

func TestModulationReadOnlyOpensDialogForConfirmedChanges(t *testing.T) {
	now := time.Now()
	change := civ.ModulationChange{Label: "USB MOD Level", Before: "0 %", After: "50 %"}
	var setup modulationSetup
	setup.finishRead(modulationResult{changes: []civ.ModulationChange{change}, err: errors.New("CI-V timeout")}, now)
	if setup.visible || setup.checked || !setup.nextRead.Equal(now.Add(modulationRetryDelay)) {
		t.Fatal("incomplete read must stay in the background and retry")
	}
	setup.finishRead(modulationResult{changes: []civ.ModulationChange{change}}, setup.nextRead)
	if !setup.visible || !setup.checked || len(setup.changes) != 1 {
		t.Fatal("confirmed modulation problem must open the dialog")
	}
	setup = modulationSetup{}
	setup.finishRead(modulationResult{}, now)
	if setup.visible || !setup.checked {
		t.Fatal("valid modulation must finish without opening the dialog")
	}
}

func TestModulationUSBOutputWaitsForSavedDevice(t *testing.T) {
	const saved = "Altavoces (USB Audio Device)"
	outputs := []audioio.Device{{Name: "Realtek", IsDefault: true}, {Name: "USB Audio CODEC"}}
	if index := modulationUSBOutput(outputs, saved); index != -1 {
		t.Fatalf("selected a substitute while the saved output was absent: %d", index)
	}
	outputs = append(outputs, audioio.Device{Name: saved})
	if index := modulationUSBOutput(outputs, saved); index != 2 {
		t.Fatalf("did not find the saved output after it appeared: %d", index)
	}
}
