package main

import rl "github.com/gen2brain/raylib-go/raylib"

func tuningKeyRect(index int) rl.Rectangle {
	return rl.NewRectangle(64+499*float32(index), 730, 358, 48)
}

func clearTuningKeyRect(index int) rl.Rectangle {
	return rl.NewRectangle(432+499*float32(index), 730, 102, 48)
}

func (a *app) updateTuningKeys(mouse rl.Vector2) {
	d := &a.usbDial
	keys := &a.settings.USBDial.Keys
	for index := range usbActions {
		if clicked(mouse, tuningKeyRect(index)) {
			d.keyLearning, d.learning = index+1, 0
			d.keyStatus = "Pulsa una tecla. Escape cancela la asignación."
			return
		}
		if keys[index] != 0 && clicked(mouse, clearTuningKeyRect(index)) {
			keys[index] = 0
			d.keyLearning, d.keyStatus = 0, "Asignación de teclado eliminada."
			a.save()
			return
		}
	}
	if d.keyLearning == 0 {
		return
	}
	key := rl.GetKeyPressed()
	if key == 0 || !validBindingKey(key) {
		return
	}
	if key == rl.KeyCapsLock || key == rl.KeyNumLock || key == rl.KeyScrollLock {
		d.keyStatus = "Las teclas de bloqueo no se pueden usar para sintonizar."
		return
	}
	if tuningKeyModifiersDown() {
		d.keyStatus = "Pulsa una sola tecla, sin modificadores."
		return
	}
	if key == a.effectivePTTKey() {
		d.keyStatus = "Esa tecla está reservada para el PTT."
		return
	}
	index := d.keyLearning - 1
	for other, assigned := range keys {
		if other != index && key == assigned {
			d.keyStatus = "Esa tecla ya está asignada a otra acción de sintonía."
			return
		}
	}
	keys[index] = key
	d.keyLearning, d.keyStatus = 0, "Asignación de teclado guardada."
	a.save()
}

func (a *app) drawTuningKeys() {
	d := &a.usbDial
	drawText("Atajos de teclado", 64, 686, 24, configText)
	for index, action := range usbActions {
		key := a.settings.USBDial.Keys[index]
		label := "ASIGNAR"
		if key != 0 {
			label = bindingKeyName(key)
		}
		drawConfigButton(clearTuningKeyRect(index), "BORRAR", false, key != 0, false)
		learning := d.keyLearning == index+1
		if learning {
			label = "PULSA UNA TECLA"
		}
		drawButton(tuningKeyRect(index), action+"  ·  "+label, learning)
	}
	drawText(d.keyStatus, 64, 805, 18, configMuted)
}

func tuningKeyModifiersDown() bool {
	return ctrlDown() || altDown() || shiftDown() || rl.IsKeyDown(rl.KeyLeftSuper) || rl.IsKeyDown(rl.KeyRightSuper)
}
