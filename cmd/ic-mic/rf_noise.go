package main

import (
	"fmt"
	"math"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const rfNoiseMinDB, rfNoiseDefaultDB, rfNoiseMaxDB = -80, -70, -1
const rfNoiseUnknownVFO = 2

type rfNoiseThreshold struct {
	enabled, dragging bool
	// Offset from the default threshold.
	delta int
}

type rfNoiseProfile struct {
	Enabled     bool `json:"enabled"`
	ThresholdDB int  `json:"threshold_db"`
}

type rfNoiseKey struct {
	band, vfo byte
}

func noiseKey(state civ.State, online, allowUnknownVFO bool) rfNoiseKey {
	if !online || state.FrequencyAt.IsZero() || state.FrequencyAt.Before(state.VFOAt) {
		return rfNoiseKey{}
	}
	vfo := state.VFO
	if !state.VFOKnown || vfo > 1 {
		if !allowUnknownVFO {
			return rfNoiseKey{}
		}
		vfo = rfNoiseUnknownVFO
	}
	if band := bandAtFrequency(state.Frequency); band >= 0 {
		return rfNoiseKey{radioBands[band].code, vfo}
	}
	return rfNoiseKey{}
}

func (a *app) updateNoiseProfile(state civ.State, online bool) {
	r := &a.radio
	key := noiseKey(state, online && !r.initialVFOPending, a.settings.connection() == connectionRemoteIP)
	if key == r.noiseKey {
		return
	}
	if r.noiseThreshold.dragging {
		a.save()
	}
	r.noiseKey = key
	r.noiseThreshold = rfNoiseThreshold{}
	if key.band == 0 {
		return
	}
	var profile rfNoiseProfile
	if a.settings.connection() == connectionRemoteIP {
		profile = a.settings.RFNoiseByBand[key.band]
	}
	if key.vfo != rfNoiseUnknownVFO {
		vfoProfile := a.settings.RFNoiseFloor[key.band][key.vfo]
		if vfoProfile.ThresholdDB != 0 {
			profile = vfoProfile
		}
	}
	if profile.ThresholdDB >= rfNoiseMinDB && profile.ThresholdDB <= rfNoiseMaxDB {
		r.noiseThreshold.enabled = profile.Enabled
		r.noiseThreshold.delta = profile.ThresholdDB - rfNoiseDefaultDB
	}
}

func (a *app) updateNoiseControl(mouse rl.Vector2) bool {
	r := &a.radio
	if r.noiseKey.band == 0 || !r.noiseThreshold.update(mouse) {
		return false
	}
	key, noise := r.noiseKey, r.noiseThreshold
	a.storeNoiseThreshold(key, noise)
	if !noise.dragging {
		a.save()
	}
	return true
}

func (a *app) storeNoiseThreshold(key rfNoiseKey, noise rfNoiseThreshold) {
	profile := rfNoiseProfile{Enabled: noise.enabled, ThresholdDB: noise.thresholdDB()}
	if key.vfo == rfNoiseUnknownVFO {
		if a.settings.RFNoiseByBand == nil {
			a.settings.RFNoiseByBand = make(map[byte]rfNoiseProfile)
		}
		a.settings.RFNoiseByBand[key.band] = profile
		return
	}
	if a.settings.RFNoiseFloor == nil {
		a.settings.RFNoiseFloor = make(map[byte][2]rfNoiseProfile)
	}
	profiles := a.settings.RFNoiseFloor[key.band]
	profiles[key.vfo] = profile
	a.settings.RFNoiseFloor[key.band] = profiles
}

func (n rfNoiseThreshold) thresholdDB() int { return rfNoiseDefaultDB + n.delta }

func (n rfNoiseThreshold) displayLevel(level float32) float32 {
	threshold := float32(2 * (n.thresholdDB() - rfNoiseMinDB))
	if !n.enabled || level >= threshold || level <= 0 {
		return level
	}
	fraction := level / threshold
	return level * fraction * fraction
}

func rfNoiseControls() (button, slider rl.Rectangle) {
	waterfall := rfWaterfall()
	band := rfBandBar(rfGraph(), waterfall)
	return rl.NewRectangle(14, band.Y, 77, band.Height), rl.NewRectangle(22, waterfall.Y+12, 61, waterfall.Height-45)
}

func (n *rfNoiseThreshold) update(mouse rl.Vector2) bool {
	button, slider := rfNoiseControls()
	if !rl.IsWindowFocused() {
		n.dragging = false
		return false
	}
	if n.dragging && !rl.IsMouseButtonDown(rl.MouseLeftButton) {
		n.dragging = false
		return true
	}
	if !n.dragging && clicked(mouse, button) {
		n.enabled = !n.enabled
		return true
	}
	if !n.dragging && !clicked(mouse, slider) {
		return false
	}
	n.dragging = true
	fraction := max(0, min(1, (slider.Y+slider.Height-mouse.Y)/slider.Height))
	thresholdDB := rfNoiseMinDB + int(math.Round(float64(fraction*(rfNoiseMaxDB-rfNoiseMinDB))))
	n.delta = thresholdDB - rfNoiseDefaultDB
	return true
}

func (n rfNoiseThreshold) draw() {
	button, slider := rfNoiseControls()
	fraction := float32(n.thresholdDB()-rfNoiseMinDB) / (rfNoiseMaxDB - rfNoiseMinDB)
	accent := mix(color.green, color.amber, fraction)
	edge, shade := consoleEdge, color.muted
	buttonFill, buttonText := color.panel2, color.text
	if n.enabled {
		edge, shade = accent, accent
		buttonFill, buttonText = accent, color.bg
	}
	drawCutPanel(button, 5, buttonFill, edge, 1.5)
	drawConsoleText(semiboldFont, "NOISE FLOOR", button, 12, buttonText)

	waterfall := rfWaterfall()
	panel := rl.NewRectangle(button.X, waterfall.Y, button.Width, waterfall.Height)
	drawCutPanel(panel, 7, color.panel2, edge, 1.5)
	x := slider.X + slider.Width/2
	bottom := slider.Y + slider.Height
	y := bottom - slider.Height*fraction
	track := rl.NewRectangle(x-6, slider.Y, 12, slider.Height)
	rl.DrawRectangleRec(track, color.bg)
	if n.enabled {
		rl.DrawRectangleGradientV(int32(x-4), int32(y), 8, int32(bottom-y), accent, mix(color.bg, accent, .35))
	} else {
		for stripe := slider.Y + 12; stripe <= bottom; stripe += 7 {
			rl.DrawLineEx(rl.NewVector2(x-5, stripe), rl.NewVector2(x+5, stripe-10), 1, consoleEdge)
		}
	}
	for i := 0; i <= 6; i++ {
		tickY := slider.Y + float32(i)*slider.Height/6
		rl.DrawLineEx(rl.NewVector2(x+13, tickY), rl.NewVector2(x+19, tickY), 1, consoleEdge)
	}
	drawCutPanel(rl.NewRectangle(x-12, y-5, 24, 10), 3, shade, color.bg, 1)
	drawConsoleText(semiboldFont, fmt.Sprintf("%d dB", n.thresholdDB()),
		rl.NewRectangle(panel.X, bottom+10, panel.Width, 20), 15, shade)
}
