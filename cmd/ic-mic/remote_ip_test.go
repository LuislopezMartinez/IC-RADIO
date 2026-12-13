package main

import (
	"encoding/json"
	"testing"
)

func TestRemoteUSBSettingsSurviveNewConnectionMode(t *testing.T) {
	var saved settings
	err := json.Unmarshal([]byte(`{"remote_mode":true,"remote_host":"radio-pc","remote_port":"7310","remote_rx_output":"Headphones","remote_tx_input":"Mic","remote_monitor_enabled":true}`), &saved)
	if err != nil {
		t.Fatal(err)
	}
	if saved.connection() != connectionRemoteUSB {
		t.Fatalf("legacy remote mode opened as %q", saved.connection())
	}
	saved.ConnectionMode, saved.RemoteMode = connectionRemoteIP, false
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
