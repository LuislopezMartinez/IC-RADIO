package main

import (
	"fmt"
	"math"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	binCount    = 256
	historyRows = 72
	floorDB     = -120
	ceilingDB   = -40
	txViewHz    = 10000
)

type spectrum struct {
	trace    spectrumTrace
	pixels   []rl.Color
	texture  rl.Texture2D
	spanHz   int64
	sweepAt  time.Time
	lowHz    int64
	centerHz int64
}

type spectrumTrace struct {
	bins   [binCount]float32
	target [binCount]float32
}

func (t *spectrumTrace) advance(seconds float64) {
	// Match the attack and decay used by the desktop Remote-IP console.
	seconds = max(0, seconds)
	attack := float32(-math.Expm1(-seconds / 0.130))
	decay := float32(-math.Expm1(-seconds / 0.450))
	for i, target := range t.target {
		gain := decay
		if target > t.bins[i] {
			gain = attack
		}
		t.bins[i] += (target - t.bins[i]) * gain
	}
}

func (t *spectrumTrace) retune(previousLow, previousSpan, low, span int64) {
	if previousSpan == span && previousLow == low {
		return
	}
	offset := low - previousLow
	if previousSpan != span || offset >= span/2 || offset <= -span/2 {
		t.bins = t.target
		return
	}
	// Keep the envelope at the same RF frequencies as the viewport pans.
	previous := t.bins
	shift := float64(offset) * (binCount - 1) / float64(span)
	for i := range t.bins {
		position := float64(i) + shift
		if position < 0 || position > binCount-1 {
			t.bins[i] = t.target[i]
			continue
		}
		bin := int(position)
		fraction := float32(position - float64(bin))
		t.bins[i] = previous[bin] + (previous[min(bin+1, binCount-1)]-previous[bin])*fraction
	}
}

var (
	noiseColor = rl.NewColor(4, 10, 48, 255)
	traceColor = rl.NewColor(96, 182, 255, 255)
	gridColor  = rl.NewColor(45, 59, 91, 255)
)

func (s *spectrum) init() {
	// Keep the GPU upload buffer in its own pointer-free allocation for cgo.
	s.pixels = make([]rl.Color, binCount*historyRows)
	image := rl.GenImageColor(binCount, historyRows, noiseColor)
	s.texture = rl.LoadTextureFromImage(image)
	rl.UnloadImage(image)
}

func (s *spectrum) reset() {
	s.spanHz, s.lowHz, s.centerHz = 0, 0, 0
	s.sweepAt = time.Time{}
	s.trace = spectrumTrace{}
	if len(s.pixels) != 0 {
		s.clearHistory()
		rl.UpdateTexture(s.texture, s.pixels)
	}
}

func (s *spectrum) clearHistory() {
	for i := range s.pixels {
		s.pixels[i] = noiseColor
	}
}

func (s *spectrum) beginRow(low, span int64) {
	if low != s.lowHz || span != s.spanHz {
		s.clearHistory()
		return
	}
	copy(s.pixels[binCount:], s.pixels[:len(s.pixels)-binCount])
}

func (s *spectrum) finishRow(low, span int64) {
	s.trace.retune(s.lowHz, s.spanHz, low, span)
	s.lowHz, s.spanHz = low, span
	if len(s.pixels) != 0 {
		rl.UpdateTexture(s.texture, s.pixels)
	}
}

func (s *spectrum) updateLive(sweep civ.Sweep, now time.Time, maxSpan int64) {
	if sweep.At.IsZero() || now.Sub(sweep.At) > 2*time.Second || sweep.High <= sweep.Low {
		if s.spanHz != 0 {
			s.reset()
		}
		return
	}
	if !sweep.At.After(s.sweepAt) {
		return
	}
	s.sweepAt = sweep.At
	sourceSpan := sweep.High - sweep.Low
	center := sweep.Center
	if center <= sweep.Low || center >= sweep.High {
		center = sweep.Low + sourceSpan/2
	}
	low, span := sweep.Low, sourceSpan
	if maxSpan > 0 && maxSpan < sourceSpan {
		span = maxSpan
		low = min(max(center-span/2, sweep.Low), sweep.High-span)
	}
	s.centerHz = center
	hasWaterfall := len(s.pixels) != 0
	if hasWaterfall {
		s.beginRow(low, span)
	}
	rawBinHz := float64(sourceSpan) / float64(len(sweep.Levels)-1)
	for i := range s.trace.target {
		offset := float64(low-sweep.Low) + float64(i)*float64(span)/(binCount-1)
		position := min(max(offset/rawBinHz, 0), float64(len(sweep.Levels)-1))
		index := int(position)
		from := float32(sweep.Levels[index])
		to := float32(sweep.Levels[min(index+1, len(sweep.Levels)-1)])
		raw := from + (to-from)*float32(position-float64(index))
		relative := min(raw/160, 1)
		s.trace.target[i] = floorDB + relative*(ceilingDB-floorDB)
		if hasWaterfall {
			s.pixels[i] = waterfallColor(floorDB + relative*63)
		}
	}
	s.finishRow(low, span)
}

func (ui *console) showingTXSpectrum() bool {
	return ui.live.lan.Ready && ui.live.state.TXKnown && ui.live.state.TX
}

func (ui *console) displaySpectrum() *spectrum {
	if ui.showingTXSpectrum() {
		return &ui.txSpectrum
	}
	return &ui.spectrum
}

func (ui *console) updateSpectrum(now time.Time, frameSeconds float64) {
	state := ui.live.state
	if ui.showingTXSpectrum() {
		if ui.txSweepSince != state.TXSince {
			ui.txSpectrum.reset()
			ui.txSweepSince = state.TXSince
		}
		if !civ.LiveTXSweep(state, now) {
			ui.txSpectrum.reset()
			return
		}
		ui.txSpectrum.updateLive(state.TXSweep, now, txViewHz)
		ui.txSpectrum.trace.advance(frameSeconds)
		return
	}
	ui.txSweepSince = time.Time{}
	ui.spectrum.updateLive(state.Sweep, now, 0)
	ui.spectrum.trace.advance(frameSeconds)
}

func waterfallColor(db float32) rl.Color {
	colors := [...]rl.Color{
		noiseColor, {R: 12, G: 38, B: 179, A: 255},
		{R: 20, G: 182, B: 251, A: 255}, {R: 98, G: 255, B: 205, A: 255},
		{R: 255, G: 219, B: 62, A: 255},
	}
	value := min(max((db+120)/63*4, 0), 3.999)
	index := int(value)
	return rl.ColorLerp(colors[index], colors[index+1], value-float32(index))
}

func (ui *console) drawSpectrum(bounds rl.Rectangle) {
	tx := ui.showingTXSpectrum()
	view := ui.displaySpectrum()
	background := rl.NewRectangle(12, bounds.Y-8, 336, bounds.Height+36)
	rl.DrawRectangleRec(background, navy)
	if tx {
		defer ui.drawTXSpectrumTag(bounds)
	}
	if view.spanHz == 0 {
		status := "Sin datos de espectro"
		if tx {
			status = "Esperando espectro TX..."
			state := ui.live.state
			if !state.ScopeDuringTXAt.IsZero() && !state.ScopeDuringTX {
				status = "Activa Scope during TX en el Icom"
			} else if !state.ScopeModeAt.IsZero() && state.ScopeMode != 0 {
				status = "Cambiando el espectro TX a CENTER..."
			}
		} else if ui.live.client == nil {
			status = "Emisora desconectada"
		} else if ui.live.lan.Connecting {
			status = "Conectando por Icom LAN..."
		} else if ui.live.lan.Standby {
			status = "Emisora en standby"
		} else if !ui.live.lan.Ready {
			status = "Sin enlace. Revisa la configuracion."
		}
		ui.center(status, background, 14, rl.RayWhite)
		return
	}
	height := bounds.Height
	if ui.waterfall && !tx {
		height = bounds.Height * 0.60
		cascade := rl.NewRectangle(bounds.X, bounds.Y+height+bandBarHeight+1, bounds.Width, bounds.Height-height)
		rl.DrawTexturePro(view.texture, rl.NewRectangle(0, 0, binCount, historyRows), cascade,
			rl.Vector2{}, 0, rl.White)
	}
	for i := range 5 {
		y := bounds.Y + height*float32(i)/4
		rl.DrawLineEx(rl.NewVector2(bounds.X, y), rl.NewVector2(bounds.X+bounds.Width, y), 1, gridColor)
		level := 100 - 25*i
		ui.text(fmt.Sprint(level), 15, y-5, 10, rl.LightGray)
	}

	for i := range 6 {
		fraction := float32(i) / 5
		x := bounds.X + bounds.Width*fraction
		rl.DrawLineEx(rl.NewVector2(x, bounds.Y), rl.NewVector2(x, bounds.Y+height), 1, gridColor)
	}
	bar := rl.NewRectangle(bounds.X, bounds.Y+height+1, bounds.Width, bandBarHeight)
	ui.text("%", 15, bar.Y+10, 9, rl.LightGray)

	var trace [binCount]rl.Vector2
	var fill [binCount * 2]rl.Vector2
	for i, level := range view.trace.bins {
		x := bounds.X + bounds.Width*float32(i)/(binCount-1)
		unit := min(max((level-floorDB)/(ceilingDB-floorDB), 0), 1)
		trace[i] = rl.NewVector2(x, bounds.Y+height*(1-unit))
		fill[i*2] = trace[i]
		fill[i*2+1] = rl.NewVector2(x, bounds.Y+height)
	}
	fillColor, lineColor := rl.NewColor(18, 54, 137, 255), traceColor
	marker := ui.dial.hz
	if tx {
		fillColor, lineColor = rl.NewColor(112, 62, 33, 255), amber
		marker = view.centerHz
	}
	rl.DrawTriangleStrip(fill[:], fillColor)
	if tx {
		for i := 1; i < len(trace); i++ {
			rl.DrawLineEx(trace[i-1], trace[i], 1.6, lineColor)
		}
	} else {
		rl.DrawLineStrip(trace[:], lineColor)
	}
	if marker >= view.lowHz && marker <= view.lowHz+view.spanHz {
		x := sweepX(bounds, view, marker)
		color := ui.bandMarkerColor(tx)
		if tx {
			color = rl.Fade(color, 0.50)
		}
		rl.DrawLineEx(rl.NewVector2(x, bounds.Y), rl.NewVector2(x, bar.Y), 1.4, color)
	}
	ui.drawBandCoverage(bar, view, marker, tx)
}

func (ui *console) drawTXSpectrumTag(bounds rl.Rectangle) {
	tag := rl.NewRectangle(bounds.X+bounds.Width-98, bounds.Y+5, 93, 18)
	rl.DrawRectangleRounded(tag, 0.30, 8, navy)
	rl.DrawRectangleRoundedLinesEx(tag, 0.30, 8, 1, amber)
	ui.center("ESPECTRO TX", tag, 10, amber)
}
