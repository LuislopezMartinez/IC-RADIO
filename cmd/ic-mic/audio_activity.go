package main

import (
	"fmt"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type audioActivity struct {
	label string
	level float32
	live  bool
}

func signalActivity(level float32, signal, silence string) audioActivity {
	if level > -60 {
		return audioActivity{label: signal, level: level, live: true}
	}
	return audioActivity{label: silence, level: level}
}

func idleAudio(label string) audioActivity {
	return audioActivity{label: label, level: -120}
}

func (a *app) audioActivity(status audioio.Status) (audioActivity, audioActivity) {
	state, online := a.radio.snapshot()
	keyed := online && state.TX
	if !a.settings.isRemote() && a.settings.DisableCIV {
		keyed = a.ptt.TX()
	}
	if a.mode == "rx" {
		if keyed || a.transmitting() {
			return idleAudio("RX EN PAUSA"), idleAudio("RX EN PAUSA")
		}
		if !status.Running || !a.settings.isRemote() && !a.localRXAudio.enabled.Load() {
			return idleAudio("ESPERANDO AUDIO RX"), idleAudio("SIN AUDIO RX")
		}
		input := signalActivity(status.InputRMSDBFS, "SEÑAL RX", "RX SIN SEÑAL")
		if (a.remoteIPUsesAndroidSpeaker() || !a.settings.isRemote() && a.settings.MobileRXOutput) && a.mobilePeer() == nil {
			return input, idleAudio("ANDROID DESCONECTADO")
		}
		return input, signalActivity(status.OutputRMSDBFS, "SEÑAL A ALTAVOCES", "ALTAVOCES SIN SEÑAL")
	}

	input := idleAudio("MICRÓFONO EN ESPERA")
	if status.Running {
		input = signalActivity(status.InputRMSDBFS, "SEÑAL DE ENTRADA", "ENTRADA SIN SEÑAL")
	}
	if (a.remoteIPUsesAndroid() || a.settings.MobileTXInput && !a.settings.isRemote()) && a.mobilePeer() == nil {
		input = idleAudio("ANDROID DESCONECTADO")
	}
	if !keyed || !a.transmitting() {
		if a.transmitting() {
			return input, idleAudio("PTT PENDIENTE DE CONFIRMACIÓN")
		}
		if status.Running && a.monitorEnabled() {
			return input, signalActivity(status.OutputRMSDBFS, "SOLO MONITOR", "MONITOR SIN SEÑAL")
		}
		return input, idleAudio("PTT SIN ACTIVAR")
	}
	if !status.Running ||
		a.settings.connection() == connectionRemoteIP && time.Since(a.remoteIPState().TXAudioAt) >= 500*time.Millisecond {
		return input, idleAudio("TX SIN FLUJO DE AUDIO")
	}
	return input, signalActivity(status.OutputRMSDBFS, "SEÑAL TX", "TX SIN SEÑAL")
}

func drawAudioActivity(r rl.Rectangle, activity audioActivity) {
	shade := color.muted
	if activity.live {
		shade = color.signal
	}
	rl.DrawCircle(int32(r.X+5), int32(r.Y+r.Height/2), 4, shade)
	drawText(activity.label, int32(r.X+17), int32(r.Y+3), 16, shade)
	if activity.level > -120 {
		value := fmt.Sprintf("%.0f dBFS", activity.level)
		drawConsoleText(semiboldFont, value, rl.NewRectangle(r.X+r.Width-79, r.Y, 79, r.Height), 16, shade)
	}
}
