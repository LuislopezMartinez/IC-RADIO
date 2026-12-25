package main

import (
	"fmt"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const nrMaxLevel = 15
const nrStepSize = 16

var (
	noisePanel   = rl.NewRectangle(12, 231, 336, 44)
	nbButton     = rl.NewRectangle(16, 236, 58, 34)
	nrButton     = rl.NewRectangle(80, 236, 58, 34)
	nrDownButton = rl.NewRectangle(207, 236, 37, 34)
	nrValueBox   = rl.NewRectangle(248, 236, 54, 34)
	nrUpButton   = rl.NewRectangle(306, 236, 37, 34)
)

type nrLevelRequest struct {
	step   int
	sentAt time.Time
}

func (request *nrLevelRequest) currentStep(level civ.RXValue, now time.Time) int {
	confirmed := int(level.Value) / nrStepSize
	if now.Sub(request.sentAt) >= 1500*time.Millisecond || (level.At.After(request.sentAt) && confirmed == request.step) {
		request.sentAt = time.Time{}
		return confirmed
	}
	return request.step
}

func nrRadioValue(step byte) byte {
	// Use the midpoint of each CI-V step, which the radio reads back unchanged.
	return step*nrStepSize + nrStepSize/2
}

func (ui *console) canAdjustNoise() bool {
	return ui.tx.done == nil && ui.live.canControl() && !ui.live.lan.ChangingMode && !ui.live.lan.Tuning && ui.live.state.Tuner != 2
}

func (ui *console) canAdjustNRLevel() bool {
	nr, level := ui.live.state.RX[civ.NoiseReduction], ui.live.state.RX[civ.NoiseReductionLevel]
	return ui.canAdjustNoise() && !nr.At.IsZero() && nr.Value != 0 && !level.At.IsZero()
}

func (ui *console) tapNoiseControl(point rl.Vector2) bool {
	if !rl.CheckCollisionPointRec(point, noisePanel) {
		return false
	}
	if !ui.canAdjustNoise() {
		return true
	}
	switch {
	case rl.CheckCollisionPointRec(point, nbButton):
		ui.toggleNoise(civ.NoiseBlanker)
	case rl.CheckCollisionPointRec(point, nrButton):
		ui.toggleNoise(civ.NoiseReduction)
	case rl.CheckCollisionPointRec(point, nrDownButton):
		ui.adjustNRLevel(-1)
	case rl.CheckCollisionPointRec(point, nrUpButton):
		ui.adjustNRLevel(1)
	}
	return true
}

func (ui *console) toggleNoise(control civ.RXControl) {
	value := ui.live.state.RX[control]
	if value.At.IsZero() {
		return
	}
	next := byte(0)
	if value.Value == 0 {
		next = 1
	}
	ui.live.client.Operation().SetRXControl(control, next)
}

func (ui *console) adjustNRLevel(direction int) {
	if !ui.canAdjustNRLevel() {
		return
	}
	now := time.Now()
	current := ui.nr.currentStep(ui.live.state.RX[civ.NoiseReductionLevel], now)
	next := min(max(current+direction, 0), nrMaxLevel)
	if next != current && ui.live.client.Operation().SetRXControl(civ.NoiseReductionLevel, nrRadioValue(byte(next))) {
		ui.nr = nrLevelRequest{step: next, sentAt: now}
	}
}

func (ui *console) drawNoiseControls() {
	border := rl.NewColor(128, 125, 122, 255)
	rl.DrawRectangleRounded(noisePanel, 0.22, 10, rl.NewColor(228, 226, 221, 255))
	rl.DrawRectangleRoundedLinesEx(noisePanel, 0.22, 10, 1, border)
	ui.drawNoiseButton(nbButton, "NB", ui.live.state.RX[civ.NoiseBlanker], border)
	ui.drawNoiseButton(nrButton, "NR", ui.live.state.RX[civ.NoiseReduction], border)
	rl.DrawLineEx(rl.NewVector2(146, 242), rl.NewVector2(146, 264), 1, border)

	level := ui.live.state.RX[civ.NoiseReductionLevel]
	step := ui.nr.currentStep(level, time.Now())
	adjustable := ui.canAdjustNRLevel()
	shade := slate
	if adjustable {
		shade = ink
	}
	ui.center("NIVEL NR", rl.NewRectangle(149, 238, 55, 30), 10, shade)
	drawNRArrow(nrDownButton, -1, adjustable && step > 0, border)
	drawNRArrow(nrUpButton, 1, adjustable && step < nrMaxLevel, border)
	rl.DrawRectangleRounded(nrValueBox, 0.28, 8, rl.RayWhite)
	rl.DrawRectangleRoundedLinesEx(nrValueBox, 0.28, 8, 1, border)
	label := "--"
	if !level.At.IsZero() {
		label = fmt.Sprint(step)
	}
	if !ui.nr.sentAt.IsZero() {
		shade = rl.NewColor(151, 81, 5, 255)
	}
	ui.center(label, nrValueBox, 18, shade)
}

func drawNRArrow(box rl.Rectangle, direction float32, enabled bool, border rl.Color) {
	background, foreground := rl.NewColor(215, 213, 208, 255), rl.NewColor(149, 146, 140, 255)
	if enabled {
		background, foreground = rl.RayWhite, navy
	}
	rl.DrawRectangleRounded(box, 0.24, 8, background)
	rl.DrawRectangleRoundedLinesEx(box, 0.24, 8, 1, border)
	x, y := box.X+box.Width/2, box.Y+box.Height/2
	tip := rl.NewVector2(x+direction*3, y)
	rl.DrawLineEx(rl.NewVector2(x-direction*3, y-5), tip, 2, foreground)
	rl.DrawLineEx(tip, rl.NewVector2(x-direction*3, y+5), 2, foreground)
}

func (ui *console) drawNoiseButton(box rl.Rectangle, name string, value civ.RXValue, border rl.Color) {
	label, background, foreground := "--", rl.NewColor(211, 210, 207, 255), slate
	if !value.At.IsZero() {
		label, foreground = "OFF", ink
		if value.Value != 0 {
			label, background, foreground = "ON", navy, rl.RayWhite
		}
	}
	rl.DrawRectangleRounded(box, 0.25, 10, background)
	rl.DrawRectangleRoundedLinesEx(box, 0.25, 10, 1, border)
	ui.center(name, rl.NewRectangle(box.X+2, box.Y, 29, box.Height), 15, foreground)
	ui.center(label, rl.NewRectangle(box.X+30, box.Y, 25, box.Height), 10, foreground)
}
