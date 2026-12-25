package civ

import "time"

// LiveTXSweep reports whether the scope has produced a current CENTER sweep
// for this transmission.
func LiveTXSweep(state State, now time.Time) bool {
	sweep := state.TXSweep
	return state.TXKnown && state.TX && state.ScopeDuringTX &&
		!state.TXSince.IsZero() && sweep.At.After(state.TXSince) &&
		now.Sub(sweep.At) < 1500*time.Millisecond && sweep.Mode == 0 && sweep.Low < sweep.High
}

// TXScopeMode manages the temporary CENTER mode and its restoration.
type TXScopeMode struct {
	previous byte
	changed  bool
	wasTX    bool
	sent     time.Time
	verify   bool
}

func (c *TXScopeMode) Command(state State, now time.Time) []byte {
	if !state.TXKnown {
		return nil
	}
	if c.wasTX != state.TX {
		c.wasTX = state.TX
		c.sent, c.verify = time.Time{}, false
	}
	if !state.TX && !c.changed || state.TX && !state.ScopeDuringTX {
		return nil
	}
	if c.verify {
		c.verify = false
		return []byte{0x27, 0x14, 0}
	}
	if !state.TX && state.ScopeMode == c.previous && !c.sent.IsZero() && state.ScopeModeAt.After(c.sent) {
		*c = TXScopeMode{}
		return nil
	}
	if state.TX && state.ScopeMode == 0 && !state.ScopeModeAt.IsZero() && now.Sub(state.ScopeModeAt) < 3*time.Second {
		return nil
	}
	if now.Sub(c.sent) < 750*time.Millisecond {
		return nil
	}
	c.sent = now
	target := c.previous
	if state.TX {
		if state.ScopeModeAt.IsZero() || now.Sub(state.ScopeModeAt) >= 3*time.Second {
			return []byte{0x27, 0x14, 0}
		}
		if !c.changed {
			c.previous, c.changed = state.ScopeMode, true
		}
		target = 0
	}
	c.verify = true
	return []byte{0x27, 0x14, 0, target}
}

func (c *TXScopeMode) RestoreCommand() []byte {
	if !c.changed {
		return nil
	}
	return []byte{0x27, 0x14, 0, c.previous}
}
