package main

import (
	"fmt"

	rl "github.com/gen2brain/raylib-go/raylib"
)

type bandPreset struct {
	label         string
	hz, low, high int64
}

var bandPresets = [...]bandPreset{
	{"160 m", 1840000, 1800000, 2000000},
	{"80 m", 3573000, 3500000, 4000000},
	{"60 m", 5357000, 5250000, 5450000},
	{"40 m", 7074000, 7000000, 7300000},
	{"30 m", 10136000, 10100000, 10150000},
	{"20 m", 14074000, 14000000, 14350000},
	{"17 m", 18100000, 18068000, 18168000},
	{"15 m", 21074000, 21000000, 21450000},
	{"12 m", 24915000, 24890000, 24990000},
	{"10 m", 28074000, 28000000, 29700000},
	{"6 m", 50313000, 50000000, 54000000},
}

var (
	modes       = []string{"LSB", "USB", "CW", "CW-R", "RTTY", "RTTY-R", "AM", "FM"}
	powerLevels = [...]int{5, 10, 25, 50, 75, 100}
)

func bandIndex(hz int64) int {
	for i, band := range bandPresets {
		if hz >= band.low && hz <= band.high {
			return i
		}
	}
	return -1
}

type selectorKind int

const (
	noSelector selectorKind = iota
	bandSelector
	modeSelector
	powerSelector
	mainMenu
	pttSelector
	txGainSelector
)

var (
	bandButton = rl.NewRectangle(12, 134, 101, 42)
	modeButton = rl.NewRectangle(120, 134, 92, 42)
	vfoButtons = [...]rl.Rectangle{
		rl.NewRectangle(219, 134, 64, 42),
		rl.NewRectangle(284, 134, 64, 42),
	}
)

func (l consoleLayout) dialControls() (power, tuner, mute, tune rl.Rectangle) {
	const margin, width, height = 12, 74, 40
	center := l.dialCenter()
	left, right := float32(margin), float32(panelWidth-margin-width)
	top, bottom := center.Y-dialRadius, center.Y+dialRadius-height
	return rl.NewRectangle(left, top, width, height), rl.NewRectangle(right, top, width, height),
		rl.NewRectangle(left, bottom, width, height), rl.NewRectangle(right, bottom, width, height)
}

func dialControlHit(point, center rl.Vector2, bounds rl.Rectangle) bool {
	if rl.CheckCollisionPointCircle(point, center, dialRadius) {
		return false
	}
	// Expand into the corner's free space while keeping the circular gesture area clear.
	bounds.Y -= 7
	bounds.Height += 14
	return rl.CheckCollisionPointRec(point, bounds)
}

func (ui *console) tapRadioControl(point rl.Vector2, layout consoleLayout) bool {
	power, tuner, mute, tune := layout.dialControls()
	center := layout.dialCenter()
	if dialControlHit(point, center, mute) {
		ui.rx.muted = !ui.rx.muted
		if ui.rx.muted {
			ui.rx.stop()
		}
		return true
	}
	if ui.tx.done != nil || !ui.live.canControl() {
		return false
	}
	switch {
	case rl.CheckCollisionPointRec(point, bandButton):
		ui.selector = bandSelector
	case rl.CheckCollisionPointRec(point, modeButton):
		ui.selector = modeSelector
	case rl.CheckCollisionPointRec(point, vfoButtons[0]):
		ui.selectVFO(0)
	case rl.CheckCollisionPointRec(point, vfoButtons[1]):
		ui.selectVFO(1)
	case dialControlHit(point, center, power):
		ui.selector = powerSelector
	case dialControlHit(point, center, tuner):
		ui.setTuner(false)
	case dialControlHit(point, center, tune):
		ui.setTuner(true)
	default:
		return false
	}
	return true
}

func (ui *console) drawRadioControls() {
	band := "GEN"
	if ui.dial.hz == 0 {
		band = "--"
	} else if index := bandIndex(ui.dial.hz); index >= 0 {
		band = bandPresets[index].label
	}
	ui.button(bandButton, "BANDA "+band, false)
	mode := "--"
	if index := ui.live.currentMode(); index >= 0 {
		mode = modes[index]
	}
	ui.button(modeButton, "MODO "+mode, false)
	vfoKnown := ui.live.state.VFOKnown
	ui.button(vfoButtons[0], "VFO A", vfoKnown && ui.live.state.VFO == 0)
	ui.button(vfoButtons[1], "VFO B", vfoKnown && ui.live.state.VFO == 1)
}

func (ui *console) drawDialControls(layout consoleLayout) {
	power, tuner, mute, tune := layout.dialControls()
	powerLabel, state := "--", "--"
	if !ui.live.state.PowerAt.IsZero() {
		powerLabel = fmt.Sprintf("%d%%", (ui.live.state.PowerSetting*100+127)/255)
	}
	tunerOn := ui.live.state.Tuner == 1
	tuning := ui.live.state.Tuner == 2
	if !ui.live.state.TunerAt.IsZero() {
		state = "OFF"
		if tunerOn {
			state = "ON"
		}
	}
	ui.dialButton(power, "POTENCIA", powerLabel, false)
	ui.dialButton(tuner, "TUNER", state, tunerOn)
	tuneLabel := "TUNE"
	if tuning {
		tuneLabel = "TUNE..."
	}
	ui.dialButton(tune, tuneLabel, "", tuning)
	ui.dialButton(mute, "SILENCIO", "", ui.rx.muted)
}

func (ui *console) dialButton(bounds rl.Rectangle, label, value string, active bool) {
	background, foreground := rl.RayWhite, ink
	if active {
		background, foreground = navy, rl.RayWhite
	}
	rl.DrawRectangleRounded(bounds, 0.30, 8, background)
	rl.DrawRectangleRoundedLinesEx(bounds, 0.30, 8, 1, rl.NewColor(163, 165, 165, 255))
	if value == "" {
		ui.center(label, bounds, 12, foreground)
		return
	}
	line := rl.NewRectangle(bounds.X, bounds.Y+4, bounds.Width, 15)
	ui.center(label, line, 10, foreground)
	line.Y += 15
	ui.center(value, line, 14, foreground)
}

type selectorOptions struct {
	title   string
	labels  []string
	current int
}

func (ui *console) options() selectorOptions {
	switch ui.selector {
	case bandSelector:
		labels := make([]string, len(bandPresets))
		for i, band := range bandPresets {
			labels[i] = band.label
		}
		return selectorOptions{"BANDA", labels, bandIndex(ui.dial.hz)}
	case modeSelector:
		return selectorOptions{"MODO", modes, ui.live.currentMode()}
	case mainMenu:
		return selectorOptions{"IC-RADIO", []string{"Configurar enlace", "Modo PTT", "Ganancia TX"}, -1}
	case pttSelector:
		return selectorOptions{"MODO PTT", []string{"Sostener", "Enclavar"}, int(ui.tx.mode)}
	case txGainSelector:
		current := 0
		labels := make([]string, len(txGainSteps))
		for i, gain := range txGainSteps {
			labels[i] = fmt.Sprintf("+%d dB", gain)
			if gain == ui.tx.gainDB {
				current = i
			}
		}
		labels[0] = "0 dB"
		return selectorOptions{"GANANCIA TX", labels, current}
	default:
		labels := make([]string, len(powerLevels))
		for i, percent := range powerLevels {
			labels[i] = fmt.Sprintf("%d%%", percent)
		}
		return selectorOptions{"POTENCIA", labels, -1}
	}
}

func (options selectorOptions) box(layout consoleLayout) rl.Rectangle {
	height := float32(58 + ((len(options.labels)+1)/2)*51)
	return rl.NewRectangle(18, (layout.height-height)/2, 324, height)
}

func (options selectorOptions) cell(box rl.Rectangle, index int) rl.Rectangle {
	if len(options.labels) == 1 {
		return rl.NewRectangle(box.X+12, box.Y+48, box.Width-24, 44)
	}
	return rl.NewRectangle(box.X+12+float32(index%2)*154, box.Y+48+float32(index/2)*51, 146, 44)
}

func (ui *console) drawSelector(layout consoleLayout) {
	options := ui.options()
	box := options.box(layout)
	rl.DrawRectangleRec(rl.NewRectangle(0, 0, panelWidth, layout.height), rl.NewColor(9, 23, 54, 160))
	rl.DrawRectangleRounded(box, 0.07, 8, panel)
	ui.text(options.title, box.X+14, box.Y+12, 20, ink)
	for i, label := range options.labels {
		ui.button(options.cell(box, i), label, i == options.current)
	}
}

func (ui *console) tapSelector(point rl.Vector2, layout consoleLayout) {
	options := ui.options()
	box := options.box(layout)
	if !rl.CheckCollisionPointRec(point, box) {
		ui.selector = noSelector
		return
	}
	for i := range options.labels {
		if !rl.CheckCollisionPointRec(point, options.cell(box, i)) {
			continue
		}
		switch ui.selector {
		case bandSelector:
			ui.selectBand(i)
		case modeSelector:
			ui.tuneLive(0, i)
		case powerSelector:
			ui.selectPower(i)
		case mainMenu:
			if i == 1 {
				ui.selector = pttSelector
				return
			}
			if i == 2 {
				ui.selector = txGainSelector
				return
			}
			openConnectionSettings()
		case pttSelector:
			ui.tx.mode = pttMode(i)
			savePttMode(ui.tx.mode)
		case txGainSelector:
			ui.tx.gainDB = txGainSteps[i]
			saveTxGain(ui.tx.gainDB)
		}
		ui.selector = noSelector
		return
	}
}
