package main

import (
	"context"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type modulationSetup struct {
	link                       any
	connectedAt                time.Time
	checked, visible, applying bool
	lan                        bool
	exchange                   civ.ModulationExchange
	changes                    []civ.ModulationChange
	detail                     string
	done                       <-chan modulationResult
	cancel                     context.CancelFunc
}

type modulationResult struct {
	changes []civ.ModulationChange
	err     error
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
	ready := online && state.TXKnown && !state.TX && !state.PowerPending && !state.PoweredOff && state.Tuner != 2
	switch a.settings.connection() {
	case connectionLocal:
		if a.ptt.Connected() {
			link = connectionLocal
			if session, ok := a.radio.session.(*civ.Session); ok {
				link, exchange = session, session.Exchange
			}
		}
	case connectionRemoteIP:
		if client := a.radio.remoteIP; client != nil {
			ip := client.Snapshot()
			link, exchange, lan = client, client.ModulationExchange, !ip.USBBridge
			ready = ready && ip.Ready && !ip.Tuning && !ip.ChangingMode && !ip.Standby
		}
	}
	if link != m.link {
		if m.cancel != nil {
			m.cancel()
		}
		*m = modulationSetup{link: link, connectedAt: time.Now()}
	}
	canReview := ready && !a.transmitting() && a.radio.swr.cancel == nil &&
		a.presetOverwrite < 0 && !a.radio.confirmVFOEqualize
	if link != nil && !m.checked {
		switch {
		case exchange == nil:
			m.checked, m.visible = true, true
			m.detail = "Activa CI-V o revisa DATA OFF MOD, DATA MOD y USB MOD Level en la emisora."
		case !a.settings.isRemote() && !online && !a.transmitting() && time.Since(m.connectedAt) >= 5*time.Second:
			m.checked, m.visible = true, true
			m.detail = "La emisora no responde por CI-V. Revisa DATA OFF MOD, DATA MOD y USB MOD Level en la emisora."
		case canReview:
			m.checked, m.exchange, m.lan = true, exchange, lan
			if !a.settings.isRemote() && !isConfiguredRadioOutput(deviceName(a.txView.outputs, a.txView.outIndex), a.settings.Output) {
				m.visible = true
				m.detail = "No se ha identificado la salida USB de la emisora. Selecciónala en Audio → TX y vuelve a conectar para comprobar MOD Input."
			} else {
				m.start(false)
			}
		}
	}
	var completed <-chan modulationResult
	if canReview || m.applying {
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
			m.changes = result.changes
			m.visible = len(m.changes) != 0 || result.err != nil
			m.detail = "La emisora recibirá los cambios indicados cuando pulses Aplicar."
			if result.err != nil {
				m.detail = result.err.Error()
				m.exchange = nil
			}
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
