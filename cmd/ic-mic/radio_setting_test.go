package main

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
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

func TestFFTFilterRetainsWidthUntilFilterChanges(t *testing.T) {
	now := time.Now()
	old := now.Add(-8 * time.Second)
	controls := civ.NewNetworkControls(0xb6, nil)
	controls.Reply([]byte{0x26, 0, 1, 0, 2}, old)
	controls.Reply([]byte{0x1a, 3, 0x28}, old)
	if visible, delayed := fftFilterVisible(controls.Snapshot(), now, true); !visible || !delayed {
		t.Fatal("the last confirmed bridge width should be visible and dimmed")
	}
	if visible, _ := fftFilterVisible(controls.Snapshot(), now, false); visible {
		t.Fatal("the local and direct filter expiry changed")
	}
	controls.Reply([]byte{0x26, 0, 1, 0, 3}, now)
	if visible, _ := fftFilterVisible(controls.Snapshot(), now, true); visible {
		t.Fatal("the width of FIL2 is not valid for FIL3")
	}
	controls.Reply([]byte{0x1a, 3, 0x25}, now)
	if visible, delayed := fftFilterVisible(controls.Snapshot(), now, true); !visible || delayed {
		t.Fatal("the confirmed width of FIL3 should be visible at normal intensity")
	}
}
