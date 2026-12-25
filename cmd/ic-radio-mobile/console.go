package main

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/assets/fonts"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	panelWidth = 360
	minHeight  = 640
	dialRadius = 115
)

var (
	panel = rl.NewColor(235, 234, 229, 255)
	navy  = rl.NewColor(9, 23, 54, 255)
	ink   = rl.NewColor(20, 29, 42, 255)
	slate = rl.NewColor(76, 89, 107, 255)
	amber = rl.NewColor(255, 169, 43, 255)
)

type console struct {
	dial             tuningDial
	spectrum         spectrum
	txSpectrum       spectrum
	txSweepSince     time.Time
	font             rl.Font
	waterfall        bool
	touchID          int32
	dragging         bool
	touched          bool
	closing          bool
	selector         selectorKind
	memory           bandMemory
	live             liveRadio
	rx               rxAudio
	tx               mobilePTT
	nr               nrLevelRequest
	powerNotice      string
	powerNoticeUntil time.Time
}

var liveHalfSpans = [...]int64{2500, 5000, 10000, 25000, 50000, 100000, 250000, 500000}

func runConsole() {
	rl.InitWindow(0, 0, "IC-RADIO")
	defer rl.CloseWindow()
	rl.SetTargetFPS(60)

	ui := console{
		dial:   tuningDial{step: 1000},
		font:   rl.GetFontDefault(),
		memory: loadBandMemory(filepath.Join(rl.HomeDir(), "mobile-bands.json")),
		tx:     mobilePTT{mode: loadPttMode(), gainDB: loadTxGain()},
	}
	defer func() {
		ui.tx.stop()
		ui.rx.reset()
		if ui.live.client != nil {
			ui.live.client.Close()
		}
		ui.saveBandMemory()
	}()
	font := rl.LoadFontFromMemory(".ttf", fonts.InterSemiBold, 72, nil)
	if font.Texture.ID != ui.font.Texture.ID && font.Texture.ID != 0 {
		rl.SetTextureFilter(font.Texture, rl.FilterBilinear)
		ui.font = font
		defer rl.UnloadFont(font)
	}
	ui.spectrum.init()
	defer rl.UnloadTexture(ui.spectrum.texture)

	for !ui.closing && !rl.WindowShouldClose() {
		if rl.IsKeyPressed(rl.KeyBack) {
			if ui.selector == noSelector {
				break
			}
			ui.selector = noSelector
		}
		width, height := float32(rl.GetScreenWidth()), float32(rl.GetScreenHeight())
		scale := min(width/panelWidth, height/minHeight)
		if scale <= 0 {
			continue
		}
		camera := rl.NewCamera2D(rl.NewVector2((width-panelWidth*scale)/2, 0), rl.Vector2{}, 0, scale)
		layout := consoleLayout{height: height / scale}
		now := time.Now()
		ui.updateRadio(now)
		ui.handleTouch(camera, layout)
		ui.updatePTT()
		ui.rx.setAudible(!ui.rx.muted && ui.tx.done == nil && ui.live.lan.Ready && !ui.live.lan.TX)
		if !ui.memory.due.IsZero() && now.After(ui.memory.due) {
			ui.saveBandMemory()
		}
		ui.updateSpectrum(now, float64(rl.GetFrameTime()))

		rl.BeginDrawing()
		rl.ClearBackground(panel)
		rl.BeginMode2D(camera)
		ui.draw(layout)
		rl.EndMode2D()
		rl.EndDrawing()
	}
}

func (ui *console) saveBandMemory() {
	if err := ui.memory.save(); err != nil {
		rl.TraceLog(rl.LogWarning, "Band memories: %v", err)
		ui.memory.due = time.Now().Add(5 * time.Second)
	}
}

type consoleLayout struct{ height float32 }

func (l consoleLayout) dialCenter() rl.Vector2 {
	return rl.NewVector2(panelWidth/2, l.height-150)
}

func (l consoleLayout) spectrumRect() rl.Rectangle {
	return rl.NewRectangle(42, 286, 306, l.height-585)
}

func (l consoleLayout) pttButton() rl.Rectangle {
	_, tuner, _, tune := l.dialControls()
	const gap = 7
	x := l.dialCenter().X + dialRadius + 3
	y := tuner.Y + tuner.Height + gap
	return rl.NewRectangle(x, y, tuner.X+tuner.Width-x, tune.Y-gap-y)
}

var (
	backButton    = rl.NewRectangle(0, 0, 37, 42)
	connectButton = rl.NewRectangle(227, 5, 96, 32)
	menuButton    = rl.NewRectangle(325, 0, 35, 42)
	spanButton    = rl.NewRectangle(12, 184, 144, 40)
	cascadeButton = rl.NewRectangle(188, 184, 160, 40)
)

func (ui *console) handleTouch(camera rl.Camera2D, layout consoleLayout) {
	count := rl.GetTouchPointCount()
	if !rl.IsWindowFocused() || count > 1 {
		ui.tx.stop()
		ui.dragging = false
		ui.touched = count > 0
		return
	}
	if count == 0 {
		ui.tx.releaseContact()
		ui.dragging, ui.touched = false, false
		return
	}

	id := rl.GetTouchPointId(0)
	point := rl.GetScreenToWorld2D(rl.GetTouchPosition(0), camera)
	center := layout.dialCenter()
	dx, dy := float64(point.X-center.X), float64(point.Y-center.Y)
	radius, angle := math.Hypot(dx, dy), math.Atan2(dy, dx)

	if ui.touched {
		if id != ui.touchID || !rl.CheckCollisionPointRec(point, layout.pttButton()) {
			ui.tx.releaseContact()
		}
		if ui.dragging && id == ui.touchID {
			if radius < 20 {
				ui.dial.hasAngle = false
			} else if ui.tx.done == nil && ui.live.canControl() {
				before := ui.dial.hz
				ui.dial.drag(angle)
				if ui.dial.hz != before {
					ui.dial.hz = min(max(ui.dial.hz, 30000), 74800000)
					ui.tuneLive(ui.dial.hz, -1)
				}
			}
		} else if id != ui.touchID {
			ui.dragging = false
		}
		return
	}

	ui.touched = true
	ui.touchID = id
	if ui.selector != noSelector {
		ui.tapSelector(point, layout)
		return
	}
	switch {
	case rl.CheckCollisionPointRec(point, backButton):
		ui.closing = true
	case rl.CheckCollisionPointRec(point, menuButton):
		ui.tx.stop()
		ui.selector = mainMenu
	case rl.CheckCollisionPointRec(point, connectButton):
		ui.toggleConnection()
	case rl.CheckCollisionPointRec(point, cascadeButton):
		if !ui.showingTXSpectrum() {
			ui.waterfall = !ui.waterfall
		}
	case rl.CheckCollisionPointRec(point, spanButton):
		ui.changeSpan()
	case rl.CheckCollisionPointRec(point, layout.pttButton()):
		ui.pressPTT()
	case ui.tapNoiseControl(point):
	case ui.tapRadioControl(point, layout):
	case ui.tx.done == nil && ui.live.canControl() && radius >= 20 && radius <= dialRadius+8:
		ui.dragging = true
		ui.dial.begin(angle)
	case ui.dial.hz > 0:
		ui.frequency(&point)
	}
}

func (ui *console) draw(layout consoleLayout) {
	rl.DrawLineEx(rl.NewVector2(26, 13), rl.NewVector2(18, 21), 2, ink)
	rl.DrawLineEx(rl.NewVector2(18, 21), rl.NewVector2(26, 29), 2, ink)
	ui.text("IC-RADIO", 37, 10, 20, ink)
	status, action := "", "CONECTAR"
	switch {
	case ui.live.lan.PowerPending:
		status, action = "...", "APAGANDO"
	case ui.live.lan.Ready:
		status, action = "CI-V", "DESCONECTAR"
		if ui.live.state.TXKnown {
			status = "RX"
			if ui.live.state.TX {
				status = "TX"
			}
		}
	case ui.live.lan.Connecting:
		status, action = "...", "CANCELAR"
	}
	ui.center(status, rl.NewRectangle(192, 7, 32, 26), 11, slate)
	ui.drawRXIndicator()
	ui.button(connectButton, action, action == "CONECTAR")
	for i := range 3 {
		rl.DrawCircleV(rl.NewVector2(343, 13+8*float32(i)), 2, ink)
	}
	frequencyPanel := rl.NewRectangle(12, 42, 336, 84)
	rl.DrawRectangleRounded(frequencyPanel, 0.16, 10, navy)
	rl.DrawRectangleRoundedLinesEx(frequencyPanel, 0.16, 10, 1, rl.NewColor(128, 125, 122, 255))
	if ui.dial.hz > 0 {
		ui.frequency(nil)
		rl.DrawLineEx(rl.NewVector2(268, 53), rl.NewVector2(268, 85), 1, rl.NewColor(135, 146, 166, 255))
		ui.center("PASO", rl.NewRectangle(273, 53, 67, 13), 10, rl.RayWhite)
		ui.center(strings.TrimPrefix(ui.dial.stepLabel(), "PASO "), rl.NewRectangle(273, 66, 67, 19), 16, rl.RayWhite)
	} else {
		ui.center("--.---.---", rl.NewRectangle(17, 47, 248, 43), 38, rl.RayWhite)
	}
	ui.drawFrequencyMeter()
	ui.drawRadioControls()

	span := "SPAN"
	if spectrum := ui.displaySpectrum(); spectrum.spanHz > 0 {
		label := "SPAN"
		if ui.showingTXSpectrum() {
			label = "ZOOM TX"
		}
		span = fmt.Sprintf("%s  %g kHz", label, float64(spectrum.spanHz)/1000)
	}
	ui.button(spanButton, span, false)
	cascadeLabel, showWaterfall := "CASCADA", ui.waterfall && !ui.showingTXSpectrum()
	if ui.showingTXSpectrum() {
		cascadeLabel = "CASCADA RX"
	}
	ui.button(cascadeButton, cascadeLabel, showWaterfall)
	track := rl.NewRectangle(300, cascadeButton.Y+12, 37, 16)
	trackColor, thumbX := slate, track.X+8
	if showWaterfall {
		trackColor, thumbX = navy, track.X+29
	}
	rl.DrawRectangleRounded(track, 1, 10, trackColor)
	rl.DrawCircleV(rl.NewVector2(thumbX, track.Y+8), 6, rl.White)

	ui.drawNoiseControls()
	spectrumBounds := layout.spectrumRect()
	ui.drawSpectrum(spectrumBounds)
	if ui.powerNotice != "" && time.Now().Before(ui.powerNoticeUntil) {
		notice := rl.NewRectangle(22, spectrumBounds.Y+2, 316, 25)
		rl.DrawRectangleRounded(notice, 0.25, 8, navy)
		rl.DrawRectangleRoundedLinesEx(notice, 0.25, 8, 1, amber)
		ui.center(ui.powerNotice, notice, 12, amber)
	}
	ui.drawDial(layout.dialCenter())
	ui.drawDialControls(layout)
	ui.drawPTT(layout)
	if ui.selector != noSelector {
		ui.drawSelector(layout)
	}
}

func (ui *console) drawPTT(layout consoleLayout) {
	bounds := layout.pttButton()
	label, background, foreground := "PTT", rl.RayWhite, slate
	switch {
	case ui.tx.done != nil && ui.live.state.TXKnown && ui.live.state.TX:
		background, foreground = rl.NewColor(190, 31, 40, 255), rl.RayWhite
	case ui.tx.done != nil:
		label, background, foreground = "PTT...", amber, ink
	case time.Now().Before(ui.tx.failed):
		label = "NO TX"
	case ui.live.canControl() && ui.live.lan.AudioReady:
		foreground = ink
	}
	rl.DrawRectangleRounded(bounds, 0.26, 8, background)
	rl.DrawRectangleRoundedLinesEx(bounds, 0.26, 8, 1, rl.NewColor(163, 165, 165, 255))
	ui.center(label, bounds, 15, foreground)
}

func (ui *console) drawRXIndicator() {
	active, level := ui.rx.meter(time.Now())
	color := slate
	if active {
		color = rl.NewColor(22, 111, 77, 255)
	}
	rl.DrawCircleV(rl.NewVector2(142, 15), 3, color)
	ui.text("RX AUDIO", 149, 9, 8, color)
	track := rl.NewRectangle(140, 24, 48, 4)
	rl.DrawRectangleRounded(track, 1, 8, rl.NewColor(198, 208, 212, 255))
	if active && level > 0 {
		track.Width *= level
		rl.DrawRectangleRounded(track, 1, 8, color)
	}
}
func (ui *console) changeSpan() {
	if ui.tx.done != nil || !ui.live.canControl() || ui.spectrum.spanHz == 0 {
		return
	}
	if mode := ui.live.state.Sweep.Mode; mode == 1 || mode == 3 {
		ui.live.client.Operation().SetScopeCenter()
		return
	}
	next := liveHalfSpans[0]
	for _, span := range liveHalfSpans {
		if span > ui.spectrum.spanHz/2 {
			next = span
			break
		}
	}
	ui.live.client.Operation().SetSpan(next)
}

func (ui *console) frequency(touch *rl.Vector2) {
	const digitWidth, separatorWidth = 28, 10
	x := float32(19)
	step := int64(10000000)
	for _, glyph := range ui.dial.display() {
		if glyph == '.' {
			if touch == nil {
				ui.center(".", rl.NewRectangle(x, 47, separatorWidth, 44), 38, rl.RayWhite)
			}
			x += separatorWidth
			continue
		}
		cell := rl.NewRectangle(x, 47, digitWidth, 44)
		if touch != nil {
			if rl.CheckCollisionPointRec(*touch, cell) {
				ui.dial.step = step
				return
			}
		} else {
			shade := rl.RayWhite
			if step == ui.dial.step {
				shade = amber
				rl.DrawRectangleRoundedLinesEx(cell, 0.21, 8, 2, amber)
			}
			ui.center(string(glyph), cell, 38, shade)
		}
		x += digitWidth
		step /= 10
	}
}

func (ui *console) button(bounds rl.Rectangle, title string, active bool) {
	background, foreground := rl.RayWhite, ink
	if active {
		background, foreground = navy, rl.RayWhite
	}
	rl.DrawRectangleRounded(bounds, 0.24, 8, background)
	rl.DrawRectangleRoundedLinesEx(bounds, 0.24, 8, 1, rl.NewColor(163, 165, 165, 255))
	if bounds == cascadeButton {
		bounds.Width -= 54
	}
	size := float32(16)
	if width := rl.MeasureTextEx(ui.font, title, size, 1).X; width > bounds.Width-8 {
		size *= (bounds.Width - 8) / width
	}
	ui.center(title, bounds, size, foreground)
}

func (ui *console) drawDial(center rl.Vector2) {
	shadow := rl.NewVector2(center.X, center.Y+4)
	rl.DrawCircleV(shadow, dialRadius+1, rl.NewColor(177, 174, 167, 255))
	rl.DrawCircleV(center, dialRadius, ink)
	rl.DrawCircleGradient(center, dialRadius-2, slate, rl.NewColor(172, 176, 176, 255))
	rl.DrawCircleGradient(center, dialRadius-5, rl.NewColor(53, 61, 70, 255), rl.NewColor(26, 31, 39, 255))
	for i := range 36 {
		angle := float64(i)*detentAngle + ui.dial.rotation - math.Pi/2
		x, y := float32(math.Cos(angle)), float32(math.Sin(angle))
		length, shade := float32(6), rl.RayWhite
		if i%3 == 0 {
			length = 10
		}
		if i == 0 {
			length, shade = 14, amber
		}
		outer, inner := float32(dialRadius-11), float32(dialRadius-11)-length
		rl.DrawLineEx(rl.NewVector2(center.X+x*inner, center.Y+y*inner),
			rl.NewVector2(center.X+x*outer, center.Y+y*outer), 2, shade)
	}
	rl.DrawCircleV(center, 74, ink)
	rl.DrawCircleGradient(center, 72, rl.NewColor(55, 62, 70, 255), rl.NewColor(33, 39, 46, 255))
}

func (ui *console) text(value string, x, y, size float32, color rl.Color) {
	rl.DrawTextEx(ui.font, value, rl.NewVector2(x, y), size, 1, color)
}

func (ui *console) center(value string, bounds rl.Rectangle, size float32, color rl.Color) {
	dim := rl.MeasureTextEx(ui.font, value, size, 1)
	ui.text(value, bounds.X+(bounds.Width-dim.X)/2, bounds.Y+(bounds.Height-dim.Y)/2, size, color)
}
