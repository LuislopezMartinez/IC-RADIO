package main

import (
	"context"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type modulationSetup struct {
	link                       any
	readySince                 time.Time
	powerPaused                bool
	nextRead                   time.Time
	status                     string
	checked, visible, applying bool
	lan                        bool
	exchange                   civ.ModulationExchange
	changes                    []civ.ModulationChange
	detail                     string
	done                       <-chan modulationResult
	cancel                     context.CancelFunc
}

const (
	modulationSettlingTime = 1200 * time.Millisecond
	modulationRetryDelay   = 5 * time.Second
)

func (m *modulationSetup) settled(now time.Time, ready bool) bool {
	if !ready {
		m.readySince = time.Time{}
		return false
	}
	if m.readySince.IsZero() {
		m.readySince = now
	}
	return now.Sub(m.readySince) >= modulationSettlingTime
}

type modulationResult struct {
	changes []civ.ModulationChange
	err     error
}

func (m *modulationSetup) finishRead(result modulationResult, now time.Time) {
	if result.err != nil {
		m.status = "Modulación TX pendiente de verificar · reintento automático"
		m.nextRead = now.Add(modulationRetryDelay)
		return
	}
	m.checked = true
	m.status = ""
	m.changes = result.changes
	m.visible = len(m.changes) != 0
	m.detail = "La emisora recibirá los cambios indicados cuando pulses Aplicar."
}

var (
	modulationDismiss = rl.NewRectangle(440, 585, 275, 48)
	modulationApply   = rl.NewRectangle(860, 585, 300, 48)
)

func (a *app) updateModulationSetup(mouse rl.Vector2) bool {
	m := &a.radio.modulation
	state, online := a.radio.snapshot()
	var link any
	var exchange civ.ModulationExchange
	var lan bool
	powerPaused := state.PowerPending || state.PoweredOff
	ready := online && state.ModeKnown && state.TXKnown && !state.TX && !powerPaused && state.Tuner != 2
	switch a.settings.connection() {
	case connectionLocal:
		if a.ptt.Connected() {
			if session, ok := a.radio.session.(*civ.Session); ok {
				link, exchange = session, session.Exchange
			}
		}
	case connectionRemoteIP:
		if client := a.radio.remoteIP; client != nil {
			ip := client.Snapshot()
			link, exchange, lan = client, client.ModulationExchange, !ip.USBBridge
			powerPaused = powerPaused || ip.Connecting || ip.PowerPending || ip.Standby
			ready = ready && ip.Ready && !powerPaused && !ip.Tuning && !ip.ChangingMode
		}
	}
	powerPaused = powerPaused || !online
	if link != m.link || powerPaused && !m.powerPaused {
		if m.cancel != nil {
			m.cancel()
		}
		*m = modulationSetup{link: link}
	}
	m.powerPaused = powerPaused
	canReview := ready && !a.transmitting() && a.openDeviceMenu < 0 && a.radio.swr.cancel == nil &&
		a.presetOverwrite < 0 && !a.radio.confirmVFOEqualize
	now := time.Now()
	settled := m.settled(now, canReview)
	if !canReview && m.done != nil && !m.applying {
		m.cancel()
		m.done, m.cancel = nil, nil
		m.nextRead = time.Time{}
	}
	if link != nil && !m.checked && !m.applying {
		switch {
		case !online || powerPaused:
			m.status = "Esperando respuesta de la emisora"
		case settled && m.done == nil && !now.Before(m.nextRead):
			m.nextRead = now.Add(modulationRetryDelay)
			if a.settings.connection() == connectionLocal && !a.prepareModulationUSB() {
				m.status = "Esperando la salida USB de la emisora en Audio TX"
				break
			}
			m.exchange, m.lan = exchange, lan
			m.status = "Comprobando la modulación TX"
			m.start(false)
		}
	}
	var completed <-chan modulationResult
	if settled || m.applying {
		completed = m.done
	}
	select {
	case result := <-completed:
		m.done, m.cancel = nil, nil
		if m.applying {
			m.applying = false
			m.changes = nil
			if result.err == nil {
				m.visible = false
				a.message = "Ajustes de modulación verificados en la emisora"
			} else {
				m.detail = result.err.Error()
			}
		} else {
			m.finishRead(result, now)
		}
	default:
	}
	if !m.visible {
		return false
	}
	if !m.applying {
		if clicked(mouse, modulationDismiss) || rl.IsKeyPressed(rl.KeyEscape) && !a.transmitting() && !state.TX {
			m.visible = false
			return true
		}
		if canReview && m.exchange != nil && len(m.changes) != 0 && clicked(mouse, modulationApply) {
			m.start(true)
		}
	}
	// Preserve Escape's normal TX-stop behavior if transmission is already active.
	return !rl.IsKeyPressed(rl.KeyEscape) || !a.transmitting()
}

func modulationUSBOutput(outputs []audioio.Device, saved string) int {
	match := -1
	for index, output := range outputs {
		if saved != "" {
			if strings.EqualFold(output.Name, saved) && isConfiguredRadioOutput(output.Name, saved) {
				return index
			}
		} else if isRadioUSBCodec(output.Name) {
			if match >= 0 {
				return -1
			}
			match = index
		}
	}
	return match
}

func (a *app) prepareModulationUSB() bool {
	if a.mode == "tx" {
		a.txView = a.snapshotView()
	}
	view := &a.txView
	if view.engine == nil {
		return false
	}
	selected := deviceName(view.outputs, view.outIndex)
	input := deviceName(view.inputs, view.inIndex)
	if err := view.engine.RefreshDeviceList(); err != nil {
		return false
	}
	view.inputs, view.outputs = view.engine.Inputs(), view.engine.Outputs()
	if input == "No devices" {
		input = a.settings.Input
	}
	view.inIndex = namedDevice(view.inputs, input)
	view.outIndex = modulationUSBOutput(view.outputs, a.settings.Output)
	if view.outIndex < 0 {
		for i, output := range view.outputs {
			if output.Name == selected {
				view.outIndex = i
				break
			}
		}
	}
	if a.mode == "tx" {
		a.inputs, a.outputs = view.inputs, view.outputs
		a.inIndex, a.outIndex = view.inIndex, view.outIndex
	}
	output := deviceName(view.outputs, view.outIndex)
	if !isConfiguredRadioOutput(output, a.settings.Output) {
		return false
	}
	if output == selected && input == deviceName(view.inputs, view.inIndex) && view.engine.Status().Running {
		return true
	}
	return a.startLocalTXAudio(view.engine, view.outputs, view.inIndex, view.outIndex) == nil
}

func (m *modulationSetup) start(apply bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	done := make(chan modulationResult, 1)
	m.cancel, m.done, m.applying = cancel, done, apply
	exchange, lan, changes := m.exchange, m.lan, m.changes
	go func() {
		defer cancel()
		if apply {
			done <- modulationResult{err: civ.ApplyModulation(ctx, exchange, lan, changes)}
			return
		}
		changes, err := civ.ReadModulation(ctx, exchange, lan)
		done <- modulationResult{changes, err}
	}()
}

func (a *app) drawModulationSetup(mouse rl.Vector2) {
	m := &a.radio.modulation
	if !m.visible {
		return
	}
	configMouse = mouse
	rl.DrawRectangle(0, 0, viewW, viewH, rl.NewColor(0, 0, 0, 185))
	drawConfigCard(rl.NewRectangle(400, 250, 800, 420))
	drawText("Ajustes de modulación", 440, 281, 31, configText)
	for i, change := range m.changes {
		y := int32(342 + 64*i)
		drawText(change.Label, 440, y, 22, configText)
		drawText(change.Before+"  →  "+change.After, 790, y, 22, configAccent)
		rl.DrawLine(440, y+37, 1160, y+37, configEdge)
	}
	detail := m.detail
	if m.applying {
		detail = "Aplicando y verificando los valores en la emisora…"
	}
	drawWrappedText(detail, 440, 491, 710, 20, 26, configMuted)
	dismiss := "Ahora no"
	if len(m.changes) == 0 || m.exchange == nil {
		dismiss = "Cerrar"
	}
	drawConfigButton(modulationDismiss, dismiss, false, !m.applying, false)
	if len(m.changes) != 0 && m.exchange != nil {
		state, online := a.radio.snapshot()
		ready := online && state.TXKnown && !state.TX && !state.PowerPending && !state.PoweredOff &&
			state.Tuner != 2 && !a.transmitting() && a.radio.swr.cancel == nil
		drawConfigButton(modulationApply, "Aplicar", false, ready && !m.applying, true)
	}
}
