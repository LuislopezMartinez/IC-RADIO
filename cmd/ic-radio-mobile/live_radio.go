package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
	"github.com/LuislopezMartinez/IC-RADIO/internal/rfband"
)

type connectionRequest struct {
	cfg     icomlan.Config
	attempt int64
}

var connectionRequests = make(chan connectionRequest, 1)

var civModes = [...]byte{0, 1, 3, 7, 4, 8, 2, 5}

type liveRadio struct {
	client       *icomlan.Client
	lan          icomlan.State
	state        civ.State
	scope        string
	targetHz     int64
	mode         int
	deadline     time.Time
	vfoChange    time.Time
	attempt      int64
	selectedBand [2]byte
	bandVFO      byte
	bandPending  bool
}

func (r liveRadio) currentMode() int {
	for i, mode := range civModes {
		if r.lan.ModeKnown && r.lan.Mode == mode {
			return i
		}
	}
	return -1
}

func (ui *console) disconnect() {
	ui.nr = nrLevelRequest{}
	ui.tx.stop()
	ui.rx.reset()
	ui.live.confirmAttempt(false)
	if client := ui.live.client; client != nil {
		go client.Close()
	}
	ui.live = liveRadio{}
	ui.dial.hz = 0
	ui.spectrum.reset()
	ui.txSpectrum.reset()
	ui.txSweepSince = time.Time{}
}

func (r *liveRadio) confirmAttempt(connected bool) {
	if r.attempt != 0 {
		finishConnection(r.attempt, connected)
		r.attempt = 0
	}
}

func (ui *console) toggleConnection() {
	r := &ui.live
	switch {
	case r.lan.PowerPending:
		return
	case r.lan.Connecting:
		ui.disconnect()
	case !r.lan.Ready:
		connectLastRadio()
	case ui.tx.done != nil || !r.canControl() || r.state.Tuner == 2:
		ui.showPowerNotice("Standby disponible en RX")
	case r.lan.USBBridge && !r.lan.BridgePower:
		ui.disconnect()
		ui.showPowerNotice("El puente USB no admite standby")
	default:
		if !r.client.RequestStandby() {
			msg := "Standby no disponible en este momento"
			if r.client.Snapshot().Message != "" {
				msg = "Comprueba Standby/Shutdown en el Icom"
			}
			ui.showPowerNotice(msg)
			return
		}
		ui.powerNotice = ""
		r.lan = r.client.Snapshot()
	}
}

func (ui *console) showPowerNotice(message string) {
	ui.powerNotice = message
	ui.powerNoticeUntil = time.Now().Add(5 * time.Second)
}

func (ui *console) updateRadio(now time.Time) {
	select {
	case request := <-connectionRequests:
		ui.disconnect()
		cfg := request.cfg
		cfg.WakeOnConnect = true
		ui.powerNotice = ""
		ui.live = liveRadio{
			client:  icomlan.Connect(cfg),
			scope:   fmt.Sprintf("%s:%d/%02x", strings.ToLower(cfg.Host), cfg.Port, cfg.Address),
			mode:    -1,
			attempt: request.attempt,
		}
		ui.rx.start(ui.live.client)
	default:
	}
	r := &ui.live
	if r.client == nil {
		return
	}
	wasPowerPending := r.lan.PowerPending
	r.lan = r.client.Snapshot()
	operation := r.client.Operation()
	r.state = operation.Snapshot()
	meter := byte(0)
	if r.state.TXKnown && r.state.TX {
		meter = 0x12
	}
	operation.SelectMeter(meter)
	if wasPowerPending && !r.lan.PowerPending && !r.lan.Standby {
		ui.showPowerNotice("La emisora no confirmo el standby")
	}
	if !r.lan.Ready {
		if !r.lan.Connecting {
			r.confirmAttempt(false)
			ui.dial.hz = 0
		}
		return
	}
	if civ.CanTune(r.lan.Frequency) {
		r.confirmAttempt(true)
	}
	if now.Before(r.vfoChange) {
		return
	}
	if !now.Before(r.deadline) {
		r.targetHz, r.mode = 0, -1
		r.bandPending = false
	}
	if r.bandPending && r.state.VFOKnown && r.state.VFO == r.bandVFO &&
		!r.lan.Tuning && r.lan.Frequency == r.targetHz {
		r.selectedBand[r.bandVFO] = rfband.CodeAt(r.targetHz)
		r.bandPending = false
	}
	if r.canControl() {
		switch {
		case r.targetHz != 0 && r.targetHz != r.lan.Frequency:
			r.client.Tune(r.targetHz)
		case !r.lan.Tuning && r.mode >= 0 && r.lan.Mode != civModes[r.mode]:
			r.client.SetMode(civModes[r.mode])
		case !r.lan.Tuning && !r.lan.ChangingMode:
			r.targetHz, r.mode = 0, -1
		}
	}
	if r.targetHz == 0 && civ.CanTune(r.lan.Frequency) {
		ui.dial.hz = r.lan.Frequency
		if mode := r.currentMode(); r.mode == -1 && mode >= 0 && r.state.VFOKnown {
			ui.memory.remember(r.scope, int(r.state.VFO&1), bandSetting{ui.dial.hz, mode})
		}
	}
}

func (r liveRadio) canControl() bool {
	return r.lan.Ready && r.state.TXKnown && !r.state.TX && !r.lan.PowerPending
}

func (ui *console) tuneLive(hz int64, mode int) {
	r := &ui.live
	if !r.canControl() {
		return
	}
	r.bandPending = false
	if civ.CanTune(hz) {
		r.targetHz = hz
	}
	r.mode = mode
	r.deadline = time.Now().Add(4 * time.Second)
}

func (ui *console) selectVFO(index int) {
	r := &ui.live
	if r.canControl() && !r.lan.Tuning && !r.lan.ChangingMode && r.client.Operation().SelectVFO(byte(index)) {
		r.mode, r.targetHz = -1, 0
		r.bandPending = false
		r.vfoChange = time.Now().Add(time.Second)
	}
}

func (ui *console) selectBand(index int) {
	r := &ui.live
	setting := ui.memory.recall(r.scope, int(r.state.VFO&1), index, r.currentMode())
	ui.tuneLive(setting.Frequency, setting.Mode)
	if r.canControl() && r.state.VFOKnown && r.state.VFO < 2 {
		r.bandVFO, r.bandPending = r.state.VFO, true
	}
}

func (ui *console) selectPower(index int) {
	r := ui.live
	if r.canControl() {
		r.client.Operation().SetPower((powerLevels[index]*255 + 50) / 100)
	}
}

func (ui *console) setTuner(startTune bool) {
	r := ui.live
	if !r.canControl() || r.state.TunerAt.IsZero() {
		return
	}
	var value byte
	switch {
	case startTune:
		value = 2
	case r.state.Tuner == 0:
		value = 1
	}
	r.client.Operation().SetTuner(value)
}
