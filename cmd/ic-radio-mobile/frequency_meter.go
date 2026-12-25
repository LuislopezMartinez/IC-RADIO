package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type frequencyMeter struct {
	label, reading string
	position       float32
	valid          bool
	tx             bool
}

func readFrequencyMeter(state civ.State, ready bool, now time.Time) frequencyMeter {
	meter := frequencyMeter{label: "S-METER", reading: "--"}
	if !ready || !state.TXKnown {
		return meter
	}
	if state.TX {
		meter.tx, meter.label = true, "ROE"
		if !swr.LiveMeterAvailable(state, now) {
			return meter
		}
		raw := state.Meters[0x12]
		ratio := swr.Ratio(raw)
		meter.valid, meter.position = true, float32((ratio-1)/2)
		meter.reading = strings.Replace(fmt.Sprintf("%.1f:1", ratio), ".", ",", 1)
		if raw > 120 {
			meter.reading = "3+:1"
		}
		return meter
	}
	at := state.MeterAt[0x02]
	if at.IsZero() || at.Before(state.TXSince) || now.Sub(at) >= time.Second {
		return meter
	}
	raw := state.Meters[0x02]
	meter.valid, meter.position = true, float32(raw)/255
	meter.reading = signalMeterReading(raw)
	return meter
}

func signalMeterReading(raw int) string {
	ticks := civ.SignalMeterTicks
	if raw < ticks[0].Raw {
		return "S0"
	}
	for i := 1; i < len(ticks); i++ {
		if raw > ticks[i].Raw {
			continue
		}
		fraction := float64(raw-ticks[i-1].Raw) / float64(ticks[i].Raw-ticks[i-1].Raw)
		if i <= 4 {
			return fmt.Sprintf("S%d", 2*i-1+int(math.Round(2*fraction)))
		}
		extra := (i-5)*20 + int(math.Round(20*fraction))
		if extra == 0 {
			return "S9"
		}
		return fmt.Sprintf("S9+%d", extra)
	}
	return "S9+60"
}

func (ui *console) drawFrequencyMeter() {
	meter := readFrequencyMeter(ui.live.state, ui.live.lan.Ready, time.Now())
	track := rl.NewRectangle(74, 98, 208, 9)
	valueBox := rl.NewRectangle(291, 94, 49, 23)
	muted := rl.NewColor(135, 146, 166, 255)
	ui.text(meter.label, 20, 98, 10, rl.RayWhite)
	rl.DrawRectangleRounded(track, 0.6, 8, rl.NewColor(49, 62, 84, 255))
	rl.DrawRectangleRoundedLinesEx(valueBox, 0.25, 8, 1, muted)
	readingColor := muted
	if meter.valid {
		readingColor = meter.colorAt(meter.position)
	}
	ui.center(meter.reading, valueBox, 13, readingColor)

	const segments = 26
	width := track.Width / segments
	for i := range segments {
		start := float32(i) / segments
		fill := min(max((meter.position-start)*segments, 0), 1)
		segment := rl.NewRectangle(track.X+float32(i)*width, track.Y, width*fill, track.Height)
		if meter.valid && fill > 0 {
			segment.Width = min(segment.Width, width-0.8)
			rl.DrawRectangleRec(segment, meter.colorAt(start+0.5/segments))
		}
		if i != 0 {
			x := track.X + float32(i)*width
			rl.DrawLineEx(rl.NewVector2(x, track.Y), rl.NewVector2(x, track.Y+track.Height), 0.65, navy)
		}
	}
	if meter.valid {
		x := track.X + track.Width*meter.position
		rl.DrawRectangleRec(rl.NewRectangle(x-0.8, track.Y-2, 1.6, track.Height+4), rl.RayWhite)
	}
	if meter.tx {
		for _, zone := range [...]struct{ left, right float32 }{{0, 0.25}, {0.25, 0.5}, {0.5, 1}} {
			left := track.X + track.Width*zone.left
			right := track.X + track.Width*zone.right
			rl.DrawLineEx(rl.NewVector2(left+1, 110), rl.NewVector2(right-1, 110), 1.5, meter.colorAt((zone.left+zone.right)/2))
		}
		for i, label := range []string{"1", "1,5", "2", "3"} {
			position := [...]float32{0, 0.25, 0.5, 1}[i]
			ui.drawFrequencyMeterTick(track, position, label)
		}
	} else {
		for _, tick := range civ.SignalMeterTicks {
			ui.drawFrequencyMeterTick(track, float32(tick.Raw)/255, tick.Label)
		}
	}
}

func (meter frequencyMeter) colorAt(position float32) rl.Color {
	if meter.tx {
		switch {
		case position >= 0.5:
			return rl.NewColor(247, 88, 85, 255)
		case position >= 0.25:
			return amber
		}
	}
	return rl.NewColor(126, 234, 84, 255)
}

func (ui *console) drawFrequencyMeterTick(track rl.Rectangle, position float32, label string) {
	x := track.X + track.Width*position
	rl.DrawLineEx(rl.NewVector2(x, 109), rl.NewVector2(x, 112), 0.7, rl.LightGray)
	ui.center(label, rl.NewRectangle(x-12, 113, 24, 9), 8, rl.RayWhite)
}
