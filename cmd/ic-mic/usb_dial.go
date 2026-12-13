package main

import (
	"runtime"
	"sort"
	"strings"
	"time"

	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	usbRaise = iota
	usbLower
	usbToggle
)

const tuningKeyRepeatDelay = 300 * time.Millisecond
const tuningKeyRepeatInterval = 100 * time.Millisecond

var usbActions = [...]string{"SUBIR FRECUENCIA", "BAJAR FRECUENCIA", "ALTERNAR PASO"}

type usbInterface struct {
	path        string
	page, usage uint16
}

type usbEvent struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

type usbInputEvent struct {
	usbEvent
	repeat bool
}

type usbDialSettings struct {
	Paths          []string    `json:"interfaces,omitempty"`
	Bindings       [3]usbEvent `json:"bindings"`
	Keys           [3]int32    `json:"keys"`
	BlockVolume    bool        `json:"block_windows_volume,omitempty"`
	WinUSB         bool        `json:"winusb,omitempty"`
	WinUSBBindings [3]usbEvent `json:"winusb_bindings"`
}

type usbDial struct {
	input            rawUSBInput
	winUSB           *winUSBDialSession
	winUSBStatus     winUSBDialStatus
	winUSBStopping   bool
	paths            map[string]bool
	baseline         map[string]bool
	learning         int // Action index plus one, or zero when idle.
	keyLearning      int
	keyStatus        string
	keyRepeatAt      [usbToggle]time.Time
	keyRepeatUpdated bool
	nextScan         time.Time
	status           string
	startError       error
	events           []usbInputEvent
}

func (a *app) openUSBDial() {
	d := &a.usbDial
	d.paths = make(map[string]bool)
	for _, path := range a.settings.USBDial.Paths {
		d.paths[path] = true
	}
	d.startError = d.input.open()
	if d.startError == nil {
		d.startError = d.input.watch(d.paths)
	}
}

func (a *app) pollUSBDial() {
	d := &a.usbDial
	if !d.keyRepeatUpdated {
		clear(d.keyRepeatAt[:])
	}
	d.keyRepeatUpdated = false
	d.events = d.events[:0]
	if !a.settings.USBDial.WinUSB {
		d.events = append(d.events, d.input.events...)
	}
	d.input.events = d.input.events[:0]
	d.pollWinUSB(a.settings.USBDial.WinUSB)
	if a.radio.page != pageConfig || a.configPanel != configUSB || rl.IsKeyPressed(rl.KeyEscape) {
		d.learning, d.baseline, d.status = 0, nil, ""
		d.keyLearning, d.keyStatus = 0, ""
	}
	now := time.Now()
	if d.startError != nil || (!d.input.dirty && now.Before(d.nextScan)) {
		return
	}
	d.nextScan = now.Add(time.Second)
	if err := d.input.refresh(); err != nil {
		d.status = "Error al enumerar los dispositivos HID: " + err.Error()
		return
	}
	if err := d.input.watch(d.paths); err != nil {
		d.status = "Error al registrar los dispositivos HID: " + err.Error()
	}
}

func usbActionRect(index int) rl.Rectangle {
	return rl.NewRectangle(50+505*float32(index), 554, 470, 48)
}

var usbDetectRect = rl.NewRectangle(1090, 413, 245, 44)
var usbClearRect = configControl(1345, 413)
var usbBlockVolumeRect = rl.NewRectangle(1010, 811, 545, 44)
var usbWinUSBRect = rl.NewRectangle(1090, 470, 460, 44)

func (a *app) updateUSBDialConfig(mouse rl.Vector2) {
	d := &a.usbDial
	if runtime.GOOS == "windows" && clicked(mouse, usbWinUSBRect) {
		settings := &a.settings.USBDial
		settings.WinUSB = !settings.WinUSB
		if settings.WinUSB && settings.WinUSBBindings == [3]usbEvent{} {
			for i, binding := range settings.Bindings {
				if strings.HasPrefix(binding.Path, `\\?\HID#`+liebeWHMediaInterface+"#") {
					settings.WinUSBBindings[i] = usbEvent{winUSBDialPath, binding.Code}
				}
			}
		}
		d.learning, d.keyLearning, d.baseline, d.status = 0, 0, nil, ""
		a.save()
		return
	}
	if !a.settings.USBDial.WinUSB && d.input.canBlockVolume() && clicked(mouse, usbBlockVolumeRect) {
		a.settings.USBDial.BlockVolume = !a.settings.USBDial.BlockVolume
		a.save()
		return
	}
	a.updateTuningKeys(mouse)
	if a.settings.USBDial.WinUSB {
		if d.winUSBStatus.connected {
			a.updateDialBindings(mouse, &a.settings.USBDial.WinUSBBindings)
		}
		return
	}
	if d.startError != nil {
		return
	}
	if clicked(mouse, usbDetectRect) {
		if err := d.input.refresh(); err != nil {
			d.status = "Error al enumerar los dispositivos HID: " + err.Error()
			return
		}
		d.learning = 0
		if d.baseline == nil {
			d.baseline = make(map[string]bool)
			for _, device := range d.input.devices {
				d.baseline[device.path] = true
			}
			d.status = "Conecta solo el mando USB y pulsa COMPARAR."
			return
		}
		var added []string
		for _, device := range d.input.devices {
			if !d.baseline[device.path] {
				added = append(added, device.path)
			}
		}
		if len(added) == 0 {
			d.status = "Sin interfaces nuevas. Conecta el mando y vuelve a pulsar COMPARAR."
			return
		}
		sort.Strings(added)
		paths := make(map[string]bool, len(added))
		for _, path := range added {
			paths[path] = true
		}
		if err := d.input.watch(paths); err != nil {
			d.status = "Error al registrar el mando: " + err.Error()
			return
		}
		d.paths, d.baseline = paths, nil
		a.settings.USBDial.Paths = added
		a.settings.USBDial.Bindings = [3]usbEvent{}
		d.status = "Mando guardado. Selecciona una acción y acciona el mando."
		a.save()
		return
	}
	if clicked(mouse, usbClearRect) && (len(d.paths) != 0 || d.baseline != nil) {
		if d.baseline != nil {
			d.baseline, d.status = nil, ""
			return
		}
		clear(d.paths)
		d.learning, d.status = 0, ""
		a.settings.USBDial.Paths = nil
		a.settings.USBDial.Bindings = [3]usbEvent{}
		a.save()
		return
	}
	if len(d.paths) == 0 || d.baseline != nil {
		return
	}
	a.updateDialBindings(mouse, &a.settings.USBDial.Bindings)
}

func (a *app) updateDialBindings(mouse rl.Vector2, bindings *[3]usbEvent) {
	d := &a.usbDial
	for i := range usbActions {
		if clicked(mouse, usbActionRect(i)) {
			d.learning = i + 1
			d.keyLearning, d.keyStatus = 0, ""
			d.status = "Acciona el mando para asignar " + strings.ToLower(usbActions[i]) + "."
			return
		}
	}
	if d.learning == 0 {
		return
	}
	for _, input := range d.events {
		event := input.usbEvent
		if input.repeat {
			continue
		}
		index := d.learning - 1
		for i, binding := range bindings {
			if i != index && binding == event {
				d.status = "Evento ya asignado a " + strings.ToLower(usbActions[i]) + ". Acciona otro control."
				return
			}
		}
		bindings[index] = event
		d.learning = 0
		d.status = "Asignación guardada."
		a.save()
		return
	}
}

func (a *app) drawUSBDialConfig() {
	d := &a.usbDial
	drawConfigCard(configContentRect)
	drawText("Mando USB de sintonía", 64, 413, 31, configText)
	rl.DrawLine(64, 665, 1532, 665, configEdge)
	a.drawTuningKeys()
	if runtime.GOOS == "windows" {
		label := "USAR WINUSB · LIEBEWH"
		if a.settings.USBDial.WinUSB {
			label = "WINUSB ACTIVO · VOLVER A HID"
		}
		drawButton(usbWinUSBRect, label, a.settings.USBDial.WinUSB)
	}
	if a.settings.USBDial.WinUSB {
		status := d.winUSBStatus.message
		if status == "" {
			status = "Buscando interfaz WinUSB…"
		}
		drawText(ellipsis(status, 90), 50, 473, 18, color.text)
		if d.winUSBStatus.connected {
			drawText("Windows entrega los informes de MI_04 a IC-RADIO por WinUSB.", 50, 502, 17, color.green)
			a.drawDialBindings(a.settings.USBDial.WinUSBBindings)
		}
		return
	}
	if d.input.canBlockVolume() {
		label := "BLOQUEAR VOLUMEN EN OPERACIÓN"
		if a.settings.USBDial.BlockVolume {
			label = "BLOQUEO DE VOLUMEN ACTIVADO"
		}
		drawButton(usbBlockVolumeRect, label, a.settings.USBDial.BlockVolume)
		hint := "Afecta también a las teclas de volumen del teclado."
		if d.input.volumeHookError != nil {
			hint = "Windows no permitió instalar el bloqueo de teclas."
		}
		drawText(hint, 1010, 787, 15, color.muted)
	}
	if d.startError != nil {
		drawText(ellipsis("Captura HID no disponible: "+d.startError.Error(), 108), 50, 477, 18, color.muted)
		return
	}
	detect, clearLabel := "DETECTAR MANDO", "OLVIDAR MANDO"
	if d.baseline != nil {
		detect, clearLabel = "COMPARAR", "CANCELAR"
	}
	drawButton(usbDetectRect, detect, d.baseline != nil)
	drawConfigButton(usbClearRect, clearLabel, false, len(d.paths) != 0 || d.baseline != nil, false)
	deviceLabel := "Sin mando asignado"
	captureLabel := "Uso exclusivo: sin verificar"
	if len(d.paths) != 0 {
		deviceLabel = "Mando guardado · desconectado"
		for _, device := range d.input.devices {
			if !d.paths[device.path] {
				continue
			}
			identifier, _, _ := strings.Cut(strings.TrimPrefix(device.path, `\\?\HID#`), "#")
			deviceLabel = "Conectado · " + identifier
			if device.page == 12 {
				captureLabel = "Captura compartida · Windows puede seguir ajustando el volumen"
				break
			}
			if device.page == 1 && device.usage == 6 {
				captureLabel = "Captura compartida · Windows recibe las teclas"
			}
		}
	}
	drawText(ellipsis(deviceLabel, 95), 50, 473, 18, color.text)
	drawText(captureLabel, 50, 502, 17, color.amber)
	if len(d.paths) > 0 {
		a.drawDialBindings(a.settings.USBDial.Bindings)
	} else {
		drawText(ellipsis(d.status, 120), 50, 630, 18, color.muted)
	}
}

func (a *app) drawDialBindings(bindings [3]usbEvent) {
	d := &a.usbDial
	for i, label := range usbActions {
		action := "APRENDER"
		if bindings[i].Code != "" {
			action = ellipsis(bindings[i].Code, 20)
		}
		if d.learning == i+1 {
			action = "ESPERANDO EVENTO"
		}
		drawButton(usbActionRect(i), label+"  ·  "+action, d.learning == i+1)
	}
	drawText(ellipsis(d.status, 120), 50, 630, 18, color.muted)
}

func (a *app) tuneExternalDial(frequency int64, canTune bool) {
	d := &a.usbDial
	if !rl.IsWindowFocused() {
		return
	}
	bindings := a.settings.USBDial.Bindings
	if a.settings.USBDial.WinUSB {
		bindings = a.settings.USBDial.WinUSBBindings
	}
	var handled [3]bool
	for _, event := range d.events {
		switch event.usbEvent {
		case bindings[usbToggle]:
			if !event.repeat {
				a.applyDialAction(usbToggle, frequency, canTune)
				handled[usbToggle] = true
			}
		case bindings[usbRaise]:
			a.applyDialAction(usbRaise, frequency, canTune)
			handled[usbRaise] = true
		case bindings[usbLower]:
			a.applyDialAction(usbLower, frequency, canTune)
			handled[usbLower] = true
		}
	}
	if tuningKeyModifiersDown() {
		return
	}
	keys := a.settings.USBDial.Keys
	if keys == [3]int32{} {
		return
	}
	now := time.Now()
	d.keyRepeatUpdated = canTune && frequency > 0
	// Remappers can send press and release between two frames.
	for key := rl.GetKeyPressed(); key != 0; key = rl.GetKeyPressed() {
		if key == a.effectivePTTKey() {
			continue
		}
		for action, binding := range keys {
			if key == binding && !handled[action] {
				a.applyDialAction(action, frequency, canTune)
				if action != usbToggle && d.keyRepeatUpdated {
					d.keyRepeatAt[action] = now.Add(tuningKeyRepeatDelay)
				}
				break
			}
		}
	}
	if !d.keyRepeatUpdated {
		return
	}
	for action, repeatAt := range d.keyRepeatAt {
		key := keys[action]
		if key == 0 || key == a.effectivePTTKey() || !rl.IsKeyDown(key) || handled[action] {
			d.keyRepeatAt[action] = time.Time{}
			continue
		}
		if !repeatAt.IsZero() && !now.Before(repeatAt) {
			a.applyDialAction(action, frequency, canTune)
			d.keyRepeatAt[action] = now.Add(tuningKeyRepeatInterval)
		}
	}
}

func (a *app) applyDialAction(action int, frequency int64, canTune bool) {
	r := &a.radio
	step := operationTuningStep(r.digitStep, tuningSteps[r.step], true)
	if action == usbToggle {
		r.step = tuningFineIndex
		if step == tuningSteps[tuningFineIndex] {
			r.step = tuningCoarseIndex
		}
		r.digitStep = 0
		return
	}
	if canTune && frequency > 0 {
		delta := 1.0
		if action == usbLower {
			delta = -1
		}
		r.wheel.queue(time.Now(), frequency, step, delta)
	}
}

func (d *usbDial) usesKeyboard(bindings [3]usbEvent) bool {
	for _, event := range d.events {
		if !strings.HasPrefix(event.Code, "Tecla ") {
			continue
		}
		for _, binding := range bindings {
			if event.usbEvent == binding {
				return true
			}
		}
	}
	return d.input.boundKeyDown(bindings)
}
