package main

import (
	"math"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

func liveTXSweep(state civ.State, online bool, now time.Time) bool {
	sweep := state.TXSweep
	return online && state.TXKnown && state.TX && state.ScopeDuringTX &&
		!state.TXSince.IsZero() && sweep.At.After(state.TXSince) &&
		now.Sub(sweep.At) < 1500*time.Millisecond && sweep.Mode == 0 && sweep.Low < sweep.High
}

type txSpectrumTrace struct {
	since, at time.Time
	low, high int64
	levels    [civ.Samples]float32
}

func (t *txSpectrumTrace) update(sweep civ.Sweep, since, now time.Time) {
	if t.since != since || t.low != sweep.Low || t.high != sweep.High || t.at.IsZero() {
		*t = txSpectrumTrace{since: since, low: sweep.Low, high: sweep.High, at: now}
		return
	}
	dt := min(.05, max(0, now.Sub(t.at).Seconds()))
	attack := float32(-math.Expm1(-dt / .14))
	release := float32(-math.Expm1(-dt / .36))
	for i, raw := range sweep.Levels {
		delta := float32(raw) - t.levels[i]
		gain := release
		if delta > 0 {
			gain = attack
		}
		t.levels[i] += delta * gain
	}
	t.at = now
}

func (t *txSpectrumTrace) draw(state civ.State, online bool, now time.Time) {
	graph := rfGraph()
	rl.DrawRectangleGradientV(int32(graph.X), int32(graph.Y), int32(graph.Width), int32(graph.Height), rl.NewColor(8, 8, 10, 255), rl.NewColor(16, 16, 19, 255))
	rl.DrawRectangleLinesEx(graph, 1, consoleEdge)
	baseScale := rfVerticalZoom{}
	baseScale.drawGrid(graph)
	for i := 0; i <= 5; i++ {
		x := graph.X + float32(i)*graph.Width/5
		rl.DrawLineEx(rl.NewVector2(x, graph.Y), rl.NewVector2(x, graph.Y+graph.Height), 1, consoleEdge)
	}
	if !liveTXSweep(state, online, now) {
		t.at = time.Time{}
		message := "Waiting for a live TX sweep"
		if !state.ScopeDuringTXAt.IsZero() && !state.ScopeDuringTX {
			message = "Enable Scope during TX on the Icom"
		} else if !state.ScopeModeAt.IsZero() && state.ScopeMode != 0 {
			message = "Switching the Icom scope to CENTER…"
		}
		drawCenteredFitted(message, graph, 21, color.muted)
	} else {
		t.update(state.TXSweep, state.TXSince, now)
		var trace [civ.Samples]rl.Vector2
		for i, level := range t.levels {
			x := graph.X + float32(i)*graph.Width/(civ.Samples-1)
			y := graph.Y + graph.Height*(1-level/160)
			trace[i] = rl.NewVector2(x, y)
		}
		rl.DrawLineStrip(trace[:], color.amber)
	}
	tag := rl.NewRectangle(graph.X+graph.Width-178, graph.Y+8, 166, 28)
	drawCutPanel(tag, 4, color.panel2, color.amber, 1)
	drawConsoleText(semiboldFont, "TX SPECTRUM", tag, 17, color.amber)
}
