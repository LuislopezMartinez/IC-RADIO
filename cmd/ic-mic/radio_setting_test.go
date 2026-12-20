package main

import (
	"testing"
	"time"
)

func TestBridgeSettingsStayVisibleBetweenReplies(t *testing.T) {
	stale := time.Now().Add(-6 * time.Second)
	if !showRadioSetting(stale, 5*time.Second, true) {
		t.Fatal("a delayed bridge reading hid the last confirmed value")
	}
	if showRadioSetting(stale, 5*time.Second, false) {
		t.Fatal("the local and direct connection expiry changed")
	}
	if showRadioSetting(time.Time{}, 5*time.Second, true) {
		t.Fatal("a bridge value without any confirmed reading became visible")
	}
}
