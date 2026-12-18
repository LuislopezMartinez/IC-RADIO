package civ

import "time"

// NetworkControls shares CI-V command encoding and readback state with the
// serial session. The network transport owns command scheduling and deadlines.
type NetworkControls struct {
	*Session
}

func NewNetworkControls(address byte, send func([]byte) bool) *NetworkControls {
	return &NetworkControls{Session: &Session{address: address, sendCommand: send}}
}

func (c *NetworkControls) Reply(data []byte, now time.Time) {
	frame := append([]byte{0xe0, c.address}, data...)
	c.receive(frame, &assembler{}, now)
}

func (c *NetworkControls) Sweep(sweep Sweep) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeSweep(sweep, sweep.At)
}

func (c *NetworkControls) Confirm(command []byte, now time.Time) {
	c.confirmVFOCommand(command, now)
}

func (c *NetworkControls) ObserveVFOSwap() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.VFO ^= 1
	c.state.VFOAt = c.state.FrequencyAt
	c.state.IF = FilterState{}
}

func NetworkReadback(command []byte) []byte {
	return commandReadback(command)
}

func (c *NetworkControls) MeterCommand(transmitting bool) []byte {
	return c.pollCommand(pollMeter, transmitting)
}
