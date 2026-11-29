package civ

import (
	"bytes"
	"testing"
	"time"
)

func TestTXScopeRestoresPreviousMode(t *testing.T) {
	for _, previous := range []byte{1, 2, 3} {
		now := time.Now()
		state := State{TXKnown: true, ScopeDuringTX: true, ScopeMode: previous, ScopeModeAt: now}
		var controller txScopeMode
		check := func(want []byte) {
			t.Helper()
			now = now.Add(100 * time.Millisecond)
			if got := controller.command(state, now); !bytes.Equal(got, want) {
				t.Fatalf("mode %d: got %x, want %x", previous, got, want)
			}
		}
		check(nil)
		state.TX = true
		check([]byte{0x27, 0x14, 0, 0})
		check([]byte{0x27, 0x14, 0})
		state.ScopeMode, state.ScopeModeAt = 0, now
		check(nil)
		state.TX = false
		check([]byte{0x27, 0x14, 0, previous})
		check([]byte{0x27, 0x14, 0})
		state.ScopeMode, state.ScopeModeAt = previous, now
		check(nil)
		if controller.changed {
			t.Fatal("restore remained pending after confirmation")
		}
	}
}
