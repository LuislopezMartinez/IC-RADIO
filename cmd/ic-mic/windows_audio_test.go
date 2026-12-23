package main

import (
	"slices"
	"testing"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
)

func TestWindowsAudioRoutes(t *testing.T) {
	if !windowsAudioAvailable() {
		t.Skip("WASAPI requires a Windows build with cgo")
	}
	const speakers = "Altavoces Realtek"
	outputs := []audioio.Device{{Name: speakers}, {Name: "Altavoces (USB Audio CODEC)"}}
	a := app{mode: "tx", outputs: outputs}
	a.settings.WindowsTXOutput = speakers
	choices, selected := a.localAudioChoices(0)
	if len(choices) != 2 || selected != 1 || choices[selected].windowsOutput != speakers {
		t.Fatalf("local TX choices = %v, selected = %d", choices, selected)
	}

	a.rxView.outputs = outputs
	a.settings.ConnectionMode = connectionRemoteIP
	a.settings.RemoteIPWindowsTXOutput = speakers
	devices, saved := a.remoteAudioSelection(remoteInputMenu)
	if len(devices) != 2 || remoteDeviceIndex(devices, saved) != 1 || saved != windowsAudioPrefix+speakers {
		t.Fatalf("Remote-IP TX choices = %v, saved = %q", devices, saved)
	}
	a.settings.ConnectionMode = connectionRemoteUSB
	devices, _ = a.remoteAudioSelection(remoteInputMenu)
	if len(devices) != 0 {
		t.Fatalf("Remote-USB TX choices = %v", devices)
	}
}

func TestWindowsAudioBufferKeepsNewestSamplesAndPadsSilence(t *testing.T) {
	buffer := &windowsAudioBuffer{samples: make([]float32, 0, 4)}
	buffer.write([]float32{1, 2, 3})
	buffer.write([]float32{4, 5, 6})
	samples := make([]float32, 5)
	buffer.read(samples)
	if !slices.Equal(samples, []float32{3, 4, 5, 6, 0}) {
		t.Fatalf("samples = %v", samples)
	}
	buffer.read(samples)
	if !slices.Equal(samples, []float32{0, 0, 0, 0, 0}) {
		t.Fatalf("samples after draining = %v", samples)
	}
}
