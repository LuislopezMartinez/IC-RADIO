package civ

import "time"

type txScopeMode struct {
	previous byte
	changed  bool
	wasTX    bool
	sent     time.Time
	verify   bool
}

func (c *txScopeMode) command(state State, now time.Time) []byte {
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
		*c = txScopeMode{}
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
