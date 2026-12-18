package main

import (
	"bytes"
	"testing"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
)

func TestRemoteIPAndroidIsSelectableWithoutChangingWindowsDefault(t *testing.T) {
	a := app{settings: settings{ConnectionMode: connectionRemoteIP}}
	a.txView.inputs = []audioio.Device{{Name: "Windows mic", IsDefault: true}}
	devices, saved := a.remoteAudioSelection(remoteInputMenu)
	if len(devices) != 2 || devices[0].Name != androidMicrophone || saved != "Windows mic" {
		t.Fatal("Android must appear without taking over the existing TX route")
	}
	a.settings.RemoteIPMobileTX = true
	devices, saved = a.remoteAudioSelection(remoteInputMenu)
	if remoteDeviceIndex(devices, saved) != 0 {
		t.Fatal("Android selection was not restored")
	}
	a.settings.ConnectionMode = connectionRemoteUSB
	devices, _ = a.remoteAudioSelection(remoteInputMenu)
	if len(devices) != 1 || devices[0].Name != "Windows mic" {
		t.Fatal("Remote-IP changed the Remote-USB microphone route")
	}
}

func TestRemotePCMEncodesLatestMicrophoneBlock(t *testing.T) {
	blocks := make(chan []byte, 1)
	queueRemotePCM(blocks, []float32{0})
	queueRemotePCM(blocks, []float32{.5, -.5})
	if got := <-blocks; !bytes.Equal(got, []byte{0, 64, 0, 192}) {
		t.Fatalf("unexpected PCM block: %v", got)
	}
}
