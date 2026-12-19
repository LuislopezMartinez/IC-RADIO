package main

import (
	"fmt"
	"math"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type txReading struct {
	label, unit  string
	code         byte
	value, limit float64
	available    bool
}

func interpolateMeter(raw int, points ...[2]float64) float64 {
	for i := 1; i < len(points); i++ {
		lo, hi := points[i-1], points[i]
		if float64(raw) <= hi[0] {
			return lo[1] + (hi[1]-lo[1])*(float64(raw)-lo[0])/(hi[0]-lo[0])
		}
	}
	return points[len(points)-1][1]
}

func txPowerPercent(raw int) float64 {
	return interpolateMeter(raw, [2]float64{0, 0}, [2]float64{143, 50}, [2]float64{213, 100})
}

func (a *app) remoteIPModulationStatus(state civ.State, ip icomlan.State) string {
	if !state.TX || !a.radio.txAudio.active.Load() {
		return ""
	}
	if warning := ip.ModulationWarning(); warning != "" {
		return warning
	}
	now := time.Now()
	if state.TXSince.IsZero() || now.Sub(state.TXSince) < 500*time.Millisecond {
		return ""
	}
	if now.Sub(ip.TXAudioAt) >= 500*time.Millisecond {
		return "TX confirmado · esperando audio por Ethernet"
	}
	at := state.MeterAt[0x11]
	if at.Before(state.TXSince) || now.Sub(at) >= 1500*time.Millisecond {
		return "Audio enviado por Ethernet · sin lectura de Po de la emisora"
	}
	if state.Meters[0x11] == 0 && a.radio.txAudio.meter.snapshot().OutputRMSDBFS > -50 {
		return "Audio enviado por Ethernet · la emisora mide Po 0 %"
	}
	return ""
}

func txReadings(state civ.State, online bool, now time.Time) [6]txReading {
	raw := state.Meters
	po := txPowerPercent(raw[0x11])
	volts := interpolateMeter(raw[0x15], [2]float64{0, 0}, [2]float64{13, 10}, [2]float64{241, 16})
	amps := interpolateMeter(raw[0x16], [2]float64{0, 0}, [2]float64{97, 10}, [2]float64{146, 15}, [2]float64{241, 25})
	comp := interpolateMeter(raw[0x14], [2]float64{0, 0}, [2]float64{130, 15}, [2]float64{241, 30})
	readings := [6]txReading{
		{label: "Po", unit: "%", code: 0x11, value: po, limit: 100},
		{label: "ROE", unit: ":1", code: 0x12, value: swr.Ratio(raw[0x12]), limit: 3},
		{label: "ALC", unit: "%", code: 0x13, value: min(100, 100*float64(raw[0x13])/120), limit: 100},
		{label: "Vd", unit: "V", code: 0x15, value: volts, limit: 16},
		{label: "Id", unit: "A", code: 0x16, value: amps, limit: 25},
		{label: "COMP", unit: "dB", code: 0x14, value: comp, limit: 30},
	}
	for i := range readings {
		r := &readings[i]
		at := state.MeterAt[r.code]
		r.available = online && state.TX && !state.TXSince.IsZero() && !at.Before(state.TXSince) && now.Sub(at) < 1500*time.Millisecond
		if r.code == 0x12 {
			r.available = r.available && !state.MeterAt[0x11].Before(state.TXSince) &&
				now.Sub(state.MeterAt[0x11]) < 1500*time.Millisecond && raw[0x11] > 0
			if raw[r.code] > 120 {
				r.unit = "+:1"
			}
		}
	}
	return readings
}

func (r txReading) text() string {
	if !r.available {
		return "--"
	}
	switch r.code {
	case 0x12:
		return fmt.Sprintf("%.1f%s", r.value, r.unit)
	case 0x11, 0x13:
		return fmt.Sprintf("%.0f %s", r.value, r.unit)
	default:
		return fmt.Sprintf("%.1f %s", r.value, r.unit)
	}
}

func (r txReading) fraction() float64 {
	if r.code == 0x12 {
		return (r.value - 1) / 2
	}
	return r.value / r.limit
}

type txMeterDisplay struct {
	position       [6]float64
	since, drawnAt time.Time
}

func (d *txMeterDisplay) update(readings [6]txReading, since, now time.Time, remoteIP bool) [6]txReading {
	if d.since != since || now.Sub(d.drawnAt) > time.Second {
		*d = txMeterDisplay{since: since, drawnAt: now}
	}
	elapsed := now.Sub(d.drawnAt).Seconds()
	for i, reading := range readings {
		if !reading.available {
			d.position[i] = 0
			continue
		}
		target := min(1, max(0, reading.fraction()))
		seconds := .16
		if reading.code == 0x11 {
			// Respond promptly to voice peaks and let the power indication fall more slowly.
			seconds = .09
			if target < d.position[i] {
				seconds = .38
			}
			if remoteIP {
				seconds = .14
				if target < d.position[i] {
					seconds = .60
				}
			}
		}
		gain := -math.Expm1(-elapsed / seconds)
		d.position[i] += (target - d.position[i]) * gain
		if reading.code != 0x12 {
			readings[i].value = d.position[i] * reading.limit
		}
	}
	d.drawnAt = now
	return readings
}

func txScalePoint(center rl.Vector2, radius float32, fraction float64) rl.Vector2 {
	theta := (213 + 114*fraction) * math.Pi / 180
	return rl.NewVector2(center.X+radius*float32(math.Cos(theta)), center.Y+radius*float32(math.Sin(theta)))
}

func drawTXGauge(rect rl.Rectangle, reading txReading, position float64) {
	scale := rect.Height / 292
	drawConsolePanel(rect, consoleEdge)
	drawConsoleText(semiboldFont, reading.label, rl.NewRectangle(rect.X+10, rect.Y+3, rect.Width-20, 30*scale), 32*scale, color.text)
	center := rl.NewVector2(rect.X+rect.Width/2, rect.Y+217*scale)
	radius := 151 * scale
	rl.DrawRing(center, radius-9, radius, 213, 327, 64, rl.NewColor(47, 47, 52, 255))
	if reading.code == 0x12 {
		rl.DrawRing(center, radius-9, radius, 213, 241.5, 16, swrZoneColors[0])
		rl.DrawRing(center, radius-9, radius, 241.5, 270, 16, swrZoneColors[1])
		rl.DrawRing(center, radius-9, radius, 270, 327, 28, swrZoneColors[2])
	} else if reading.available && position > .001 {
		shade := color.signal
		if reading.code == 0x13 {
			shade = color.amber
		}
		rl.DrawRing(center, radius-9, radius, 213, 213+float32(114*position), 48, shade)
	}
	ticks := [...]string{"0", "25", "50", "75", "100 %"}
	if reading.code == 0x12 {
		ticks = [...]string{"1.0", "1.5", "2.0", "2.5", "3.0+"}
	}
	for i := 0; i <= 20; i++ {
		position := float64(i) / 20
		major := i%5 == 0
		in, out := txScalePoint(center, radius-10, position), txScalePoint(center, radius+1, position)
		if major {
			out = txScalePoint(center, radius+8, position)
		}
		rl.DrawLineEx(in, out, 1.1, color.text)
		if major {
			label := txScalePoint(center, radius+21, position)
			drawConsoleText(semiboldFont, ticks[i/5], rl.NewRectangle(label.X-38, label.Y-10, 76, 20), 17*scale, color.text)
		}
	}
	if reading.available {
		tip := txScalePoint(center, radius-2, position)
		rl.DrawLineEx(center, tip, 3, rl.NewColor(246, 246, 247, 255))
		rl.DrawCircleV(center, 8, rl.NewColor(184, 184, 190, 255))
	}
	rl.DrawLineEx(rl.NewVector2(rect.X+36, center.Y+17*scale), rl.NewVector2(rect.X+rect.Width-36, center.Y+17*scale), 1, consoleEdge)
	drawConsoleText(displayFont, reading.text(), rl.NewRectangle(rect.X+15, center.Y+20*scale, rect.Width-30, 49*scale), 48*scale, color.text)
}

func txSegmentColor(reading txReading, index, count int) rl.Color {
	background := rl.NewColor(45, 45, 50, 255)
	if !reading.available {
		return background
	}
	fill := min(1, max(0, reading.fraction()*float64(count)-float64(index)))
	return rl.ColorLerp(background, color.signal, float32(fill))
}

func drawTXReadout(rect rl.Rectangle, reading txReading) {
	drawText(reading.label, int32(rect.X), int32(rect.Y+4), 18, color.muted)
	drawConsoleText(displayFont, reading.text(), rl.NewRectangle(rect.X+57, rect.Y, rect.Width-57, 30), 26, color.text)
	const segments = 20
	x, y, w := rect.X, rect.Y+33, rect.Width
	for i := 0; i < segments; i++ {
		shade := txSegmentColor(reading, i, segments)
		rl.DrawRectangleRec(rl.NewRectangle(x+float32(i)*w/segments, y, w/segments-2, 6), shade)
	}
}

func (r *radioPanel) drawTXTelemetry(readings [6]txReading, state civ.State, online bool, now time.Time) {
	r.txSpectrum.draw(state, online, now)
	waterfall := rfWaterfall()
	const gap, auxiliaryWidth = 10, 334
	gaugeWidth := (waterfall.Width - auxiliaryWidth - 3*gap) / 3
	for i := range 3 {
		rect := rl.NewRectangle(waterfall.X+float32(i)*(gaugeWidth+gap), waterfall.Y, gaugeWidth, waterfall.Height)
		drawTXGauge(rect, readings[i], r.txMeters.position[i])
	}
	aux := rl.NewRectangle(waterfall.X+waterfall.Width-auxiliaryWidth, waterfall.Y, auxiliaryWidth, waterfall.Height)
	drawConsolePanel(aux, consoleEdge)
	for i := range 3 {
		rect := rl.NewRectangle(aux.X+18, aux.Y+10+float32(i)*53, aux.Width-36, 44)
		drawTXReadout(rect, readings[i+3])
	}
}
