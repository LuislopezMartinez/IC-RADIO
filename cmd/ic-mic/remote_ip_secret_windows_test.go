package main

import (
	"bytes"
	"testing"
)

func TestRemoteIPPasswordRoundTrip(t *testing.T) {
	a := app{settings: settings{IcomLANHost: "radio.local", IcomLANUser: "test"}}
	const password = "test-password"
	var err error
	a.settings.IcomLANSecret, err = protectRemoteIPPassword(password, a.remoteIPSecretScope())
	if err != nil || bytes.Contains(a.settings.IcomLANSecret, []byte(password)) {
		t.Fatalf("password protection failed: %v", err)
	}
	a.loadRemoteIPPassword()
	if a.radio.remoteIPPassword != password {
		t.Fatal("saved password was not recovered")
	}
	a.settings.IcomLANUser = "different"
	a.loadRemoteIPPassword()
	if a.radio.remoteIPPassword != "" {
		t.Fatal("saved password leaked to a different radio account")
	}
}
