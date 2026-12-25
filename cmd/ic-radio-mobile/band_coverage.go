package main

import (
	"fmt"
	"math"

	"github.com/LuislopezMartinez/IC-RADIO/internal/rfband"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const bandBarHeight = 26

var (
	bandOutside = rl.NewColor(32, 32, 36, 255)
	bandInside  = rl.NewColor(204, 205, 208, 255)
	bandHatch   = rl.NewColor(58, 58, 63, 255)
	bandBorder  = rl.NewColor(75, 75, 82, 255)
	bandText    = rl.NewColor(246, 248, 248, 255)
	bandDark    = rl.NewColor(8, 8, 9, 255)
	bandMarker  = rl.NewColor(110, 242, 74, 255)
	bandPending = rl.NewColor(169, 170, 175, 255)
)

func (r liveRadio) coverageCode(frequency int64) byte {
	if r.state.VFOKnown && r.state.VFO < 2 {
		if r.state.FrequencyAt.Before(r.state.VFOAt) {
			return 0
		}
		if selected := r.selectedBand[r.state.VFO]; selected != 0 {
			return selected
		}
	}
	return rfband.CodeAt(frequency)
}

func sweepX(bar rl.Rectangle, sweep *spectrum, frequency int64) float32 {
	return bar.X + bar.Width*float32(float64(frequency-sweep.lowHz)/float64(sweep.spanHz))
}

func (ui *console) drawBandCoverage(bar rl.Rectangle, sweep *spectrum, marker int64, tx bool) {
	rl.DrawRectangleRec(bar, bandOutside)
	left, right := bar.X, bar.X+bar.Width
	sweepHigh := sweep.lowHz + sweep.spanHz
	bandFrequency := ui.live.lan.Frequency
	if tx {
		bandFrequency = marker
	}
	limits, hasBand := rfband.Limits(ui.live.coverageCode(bandFrequency))
	var marks []float32
	if hasBand {
		low, high := limits[0], limits[1]
		start := sweepX(bar, sweep, min(max(low, sweep.lowHz), sweepHigh))
		end := sweepX(bar, sweep, min(max(high, sweep.lowHz), sweepHigh))
		if start < end {
			rl.DrawRectangleRec(rl.NewRectangle(start, bar.Y, end-start, bar.Height), bandInside)
		}
		drawBandHatch(bar, left, start)
		drawBandHatch(bar, end, right)

		centerY := bar.Y + bar.Height/2
		if low < sweep.lowHz {
			drawBandArrow(left+4, centerY, -1, high < sweep.lowHz)
			marks = append(marks, left+8)
		} else if low <= sweepHigh {
			ui.drawBandEdge(bar, start, low, -1)
			marks = append(marks, start)
		}
		if high > sweepHigh {
			drawBandArrow(right-4, centerY, 1, low > sweepHigh)
			marks = append(marks, right-8)
		} else if high >= sweep.lowHz {
			ui.drawBandEdge(bar, end, high, 1)
			marks = append(marks, end)
		}
	}

	markerX := sweepX(bar, sweep, marker)
	hasMarker := marker >= sweep.lowHz && marker <= sweepHigh
	if hasMarker {
		marks = append(marks, markerX)
	}
	for i := range 6 {
		hz := sweep.lowHz + sweep.spanHz*int64(i)/5
		x := sweepX(bar, sweep, hz)
		label := bandScaleLabel(bar, x)
		overlap := false
		for _, mark := range marks {
			if math.Abs(float64(label.X+label.Width/2-mark)) < 32 {
				overlap = true
			}
		}
		if overlap {
			continue
		}
		shade := bandText
		if hasBand && hz >= limits[0] && hz <= limits[1] {
			shade = bandDark
		}
		ui.center(fmt.Sprintf("%.3f", float64(hz)/1e6), label, 10, shade)
	}
	rl.DrawRectangleLinesEx(bar, 1, bandBorder)
	if hasMarker {
		color := ui.bandMarkerColor(tx)
		rl.DrawLineEx(rl.NewVector2(markerX, bar.Y), rl.NewVector2(markerX, bar.Y+bar.Height), 1.4, color)
		label := bandScaleLabel(bar, markerX)
		rl.DrawRectangleRounded(label, 0.25, 6, bandDark)
		ui.center(fmt.Sprintf("%.3f", float64(marker)/1e6), label, 11, color)
	}
}

func (ui *console) bandMarkerColor(tx bool) rl.Color {
	if tx {
		return amber
	}
	if ui.dial.hz == ui.live.lan.Frequency {
		return bandMarker
	}
	return bandPending
}

func bandScaleLabel(bar rl.Rectangle, x float32) rl.Rectangle {
	const width = 46
	return rl.NewRectangle(min(max(x-width/2, bar.X+3), bar.X+bar.Width-width-3), bar.Y+7, width, 16)
}

func drawBandHatch(bar rl.Rectangle, left, right float32) {
	if right <= left {
		return
	}
	for x := left - bar.Height; x < right; x += 8 {
		from := max(0, left-x)
		to := min(bar.Height, right-x)
		if to > from {
			rl.DrawLineEx(rl.NewVector2(x+from, bar.Y+bar.Height-from),
				rl.NewVector2(x+to, bar.Y+bar.Height-to), 1, bandHatch)
		}
	}
}

func drawBandArrow(edge, y, direction float32, outside bool) {
	shade := bandDark
	if outside {
		shade = bandText
	}
	tip := rl.NewVector2(edge, y)
	base := edge - direction*7
	rl.DrawLineEx(rl.NewVector2(base, y-4), tip, 1.6, shade)
	rl.DrawLineEx(tip, rl.NewVector2(base, y+4), 1.6, shade)
}

func (ui *console) drawBandEdge(bar rl.Rectangle, x float32, frequency int64, direction float32) {
	rl.DrawLineEx(rl.NewVector2(x, bar.Y), rl.NewVector2(x, bar.Y+7), 1.6, rl.White)
	rl.DrawLineEx(rl.NewVector2(x, bar.Y+bar.Height-6), rl.NewVector2(x, bar.Y+bar.Height), 1.6, rl.White)
	const width = 43
	labelX := max(bar.X, min(bar.X+bar.Width-width, x-width/2+direction*28))
	label := rl.NewRectangle(labelX, bar.Y, width, 11)
	rl.DrawRectangleRec(label, rl.NewColor(23, 23, 26, 255))
	ui.center(fmt.Sprintf("%.3f", float64(frequency)/1e6), label, 9, bandText)
}
