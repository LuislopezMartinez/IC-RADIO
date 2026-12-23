package main

import (
	"strings"
	"testing"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
)

func TestAndroidAudioChoicesFollowTheProfile(t *testing.T) {
	a := &app{
		mode:    "tx",
		inputs:  []audioio.Device{{Name: "Micrófono PC"}},
		outputs: []audioio.Device{{Name: "Altavoces PC", IsDefault: true}},
	}
	a.settings.MobileTXInput = true
	a.settings.RXFollowDefault = true
	tx, selected := a.localAudioChoices(0)
	wantTX := 2
	if windowsAudioAvailable() {
		wantTX++
	}
	if len(tx) != wantTX || !tx[selected].mobile || !strings.Contains(tx[selected].label, "DESCONECTADO") {
		t.Fatalf("TX choices = %v, selected = %d", tx, selected)
	}
	if tx[1].mobile || tx[1].index != 0 {
		t.Fatalf("physical input moved to the wrong device: %v", tx[1])
	}
	outputs, _ := a.localAudioChoices(1)
	if len(outputs) != 1 || outputs[0].mobile {
		t.Fatalf("TX output choices = %v", outputs)
	}

	a.mode = "rx"
	rx, selected := a.localAudioChoices(1)
	if len(rx) != 3 || !rx[selected].followWindows || !rx[1].mobile || rx[2].index != 0 {
		t.Fatalf("RX choices = %v, selected = %d", rx, selected)
	}
	a.settings.MobileRXOutput = true
	rx, selected = a.localAudioChoices(1)
	if !rx[selected].mobile {
		t.Fatalf("saved mobile speaker was not selected: %v", rx)
	}
	inputs, _ := a.localAudioChoices(0)
	if len(inputs) != 1 || inputs[0].mobile {
		t.Fatalf("RX input choices = %v", inputs)
	}
}
