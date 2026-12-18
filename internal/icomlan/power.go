package icomlan

import (
	"errors"
	"time"
)

var errStandby = errors.New("standby solicitado")

func (c *Client) RequestStandby() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.state
	if !s.Ready || !s.TXKnown || s.TX || s.PowerPending || s.Tuning || s.ChangingMode {
		return false
	}
	if time.Since(s.standbyAllowedAt) >= 4*time.Second {
		s.Message = "Comprueba Standby/Shutdown en SET → Network → Remote Settings de la MK2"
		return false
	}
	s.PowerPending, s.Message = true, ""
	c.standby <- struct{}{}
	return true
}

func (c *Client) finishStandby(message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.PowerPending, c.state.Message = false, message
}
