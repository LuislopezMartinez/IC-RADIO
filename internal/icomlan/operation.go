package icomlan

import (
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

// Operation exposes the same controls used by the local console.
type Operation struct {
	*civ.NetworkControls
	client *Client
}

func (c *Client) Operation() Operation { return Operation{c.controls, c} }

func (o Operation) Tune(hz int64) bool     { return o.client.Tune(hz) }
func (o Operation) SetMode(mode byte) bool { return o.client.SetMode(mode) }

func (o Operation) Snapshot() civ.State {
	return o.liveState(o.NetworkControls.Snapshot())
}

func (o Operation) TakeDisplaySnapshot() (civ.State, [civ.Samples]byte) {
	state, peaks := o.NetworkControls.TakeDisplaySnapshot()
	return o.liveState(state), peaks
}

func (o Operation) liveState(state civ.State) civ.State {
	lan := o.client.Snapshot()
	if !lan.Ready {
		return civ.State{Error: lan.Message}
	}
	if lan.USBBridge {
		state.LastReply = bridgeCIVAt(state, lan)
	} else {
		state.LastReply = lan.FrequencyAt
	}
	state.PowerPending = lan.PowerPending
	state.TXKnown = lan.TXKnown && time.Since(state.TXAt) < time.Second
	return state
}

// Only decoded radio replies and spectrum frames count as CI-V activity.
// UDP keepalives and acknowledgements alone cannot keep the radio online.
func bridgeCIVAt(radio civ.State, lan State) time.Time {
	if lan.Sweep.At.After(radio.LastReply) {
		return lan.Sweep.At
	}
	return radio.LastReply
}

func (c *Client) queueControl(command []byte) bool {
	state := c.Snapshot()
	if !state.Ready || !state.TXKnown || state.TX || state.PowerPending {
		return false
	}
	select {
	case c.commands <- command:
		return true
	default:
		return false
	}
}

// One read per tick keeps RX values fresh without delaying PTT or flooding the
// CI-V channel while the scope is streaming.
var rxTelemetry = [...][]byte{
	{0x14, 0x0a}, {0x1c, 1}, {0x0f}, {0x21, 0}, {0x21, 1}, {0x21, 2},
	{0x1a, 3}, {0x14, 7}, {0x14, 8}, {0x14, 1}, {0x14, 2}, {0x14, 3},
	{0x11}, {0x16, 2}, {0x16, 0x12}, {0x16, 0x22}, {0x16, 0x40}, {0x16, 0x41},
	{0x14, 6},
	{0x27, 0x14, 0}, {0x27, 0x19, 0}, {0x27, 0x1b},
	{0x1a, 5, 0, 0x83}, {0x1a, 5, 0, 0x84}, {0x1a, 5, 0, 0x85},
	{0x1a, 5, 1, 9},
}

func bridgeTelemetryCommand(index int) []byte {
	// Reserve every third settings poll for RF power, tuner and split/RIT.
	const fastCount = 6
	if index%3 == 0 {
		return rxTelemetry[index/3%fastCount]
	}
	// The three LAN modulation registers are irrelevant on the USB bridge.
	const lanOnlyCount = 3
	slowCount := len(rxTelemetry) - fastCount - lanOnlyCount
	slowIndex := (index - index/3 - 1) % slowCount
	if slowIndex == slowCount-1 {
		return rxTelemetry[len(rxTelemetry)-1]
	}
	return rxTelemetry[fastCount+slowIndex]
}

var txTelemetry = [...]byte{0x12, 0x13, 0x14, 0x15, 0x16}
