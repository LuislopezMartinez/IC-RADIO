package main

import (
	"encoding/json"
	"testing"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
)

func TestRemoteIPAndroidSpeakerPreservesWindowsOutput(t *testing.T) {
	a := &app{}
	a.settings.ConnectionMode = connectionRemoteIP
	a.rxView.outputs = []audioio.Device{{Name: "Headphones"}}

	devices, selected := a.remoteAudioSelection(remoteOutputMenu)
	if len(devices) != 2 || devices[0].Name != androidSpeaker || selected != "Headphones" {
		t.Fatalf("Remote-IP output options: %v, selected %q", devices, selected)
	}
	a.settings.RemoteRXOutput = "Headphones"
	a.settings.RemoteIPMobileRX = true
	_, selected = a.remoteAudioSelection(remoteOutputMenu)
	if selected != androidSpeaker {
		t.Fatalf("selected %q, want Android", selected)
	}
	a.settings.ConnectionMode = connectionRemoteUSB
	devices, selected = a.remoteAudioSelection(remoteOutputMenu)
	if len(devices) != 1 || selected != "Headphones" || a.remoteIPUsesAndroidSpeaker() {
		t.Fatalf("Remote-USB output options: %v, selected %q", devices, selected)
	}
}

func TestRemoteUSBSettingsSurviveNewConnectionMode(t *testing.T) {
	var saved settings
	err := json.Unmarshal([]byte(`{"remote_mode":true,"remote_host":"radio-pc","remote_port":"7310","remote_rx_output":"Headphones","remote_tx_input":"Mic","remote_monitor_enabled":true}`), &saved)
	if err != nil {
		t.Fatal(err)
	}
	if saved.connection() != connectionRemoteUSB {
		t.Fatalf("legacy remote mode opened as %q", saved.connection())
	}
	if !saved.migrateConnectionMode() || saved.connection() != connectionRemoteIP || saved.RemoteMode {
		t.Fatal("legacy settings were not migrated to Remote-IP")
	}
	if saved.IcomLANHost != "" || saved.IcomLANPort != "" {
		t.Fatal("HTTP address or port was copied into Remote-IP settings")
	}
	saved.IcomLANHost, saved.IcomLANPort = "192.168.1.40", "50001"
	data, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded settings
	if err := json.Unmarshal(data, &reloaded); err != nil {
		t.Fatal(err)
	}
	if reloaded.connection() != connectionRemoteIP || reloaded.IcomLANHost != "192.168.1.40" ||
		reloaded.RemoteHost != "radio-pc" || reloaded.RemotePort != "7310" ||
		reloaded.RemoteRXOutput != "Headphones" || reloaded.RemoteTXInput != "Mic" || !reloaded.RemoteMonitor {
		t.Fatal("switching to Remote-IP changed the saved Remote-USB configuration")
	}
}
