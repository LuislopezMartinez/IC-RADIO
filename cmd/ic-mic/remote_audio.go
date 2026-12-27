package main

import (
	"context"
	"math"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type remoteRXPlayback struct {
	cancel context.CancelFunc
	done   chan struct{}
	status atomic.Value
	menu   int
	scroll int
	meter  remoteAudioMeter
}

type remoteAudioMeter struct {
	value atomic.Value
}

type audioMeterSample struct {
	status audioio.Status
	at     time.Time
}

func (m *remoteAudioMeter) snapshot() audioio.Status {
	if sample, ok := m.value.Load().(audioMeterSample); ok && time.Since(sample.at) < 500*time.Millisecond {
		return sample.status
	}
	return audioio.Status{InputRMSDBFS: -120, OutputRMSDBFS: -120}
}

func (m *remoteAudioMeter) reset() {
	m.value.Store(audioMeterSample{})
}

func (m *remoteAudioMeter) process(samples []float32, process func([]float32)) {
	if len(samples) == 0 {
		return
	}
	input := blockRMSDBFS(samples)
	start := time.Now()
	process(samples)
	load := float32(100 * time.Since(start).Seconds() * remote.AudioSampleRate / float64(len(samples)))
	m.value.Store(audioMeterSample{at: time.Now(), status: audioio.Status{
		Running: true, SampleRate: remote.AudioSampleRate, BufferFrames: len(samples),
		InputRMSDBFS: input, OutputRMSDBFS: blockRMSDBFS(samples), CPULoad: load,
	}})
}

func blockRMSDBFS(samples []float32) float32 {
	sum := 0.0
	for _, sample := range samples {
		value := float64(sample)
		sum += value * value
	}
	return float32(10 * math.Log10(max(1e-12, sum/float64(len(samples)))))
}

func (a *app) remoteDevices(input bool) []audioio.Device {
	devices := a.rxView.outputs
	if input {
		devices = a.txView.inputs
	}
	var filtered []audioio.Device
	for _, device := range devices {
		if !isRadioUSBCodec(device.Name) && (!input || !isLoopbackDevice(device.Name)) {
			filtered = append(filtered, device)
		}
	}
	return filtered
}

func remoteDeviceIndex(devices []audioio.Device, saved string) int {
	if saved != "" {
		for i, device := range devices {
			if device.Name == saved {
				return i
			}
		}
		return -1
	}
	if len(devices) == 0 || len(devices) == 1 && (devices[0].Name == androidMicrophone || devices[0].Name == androidSpeaker) {
		return -1
	}
	return defaultDeviceIndex(devices)
}

func (a *app) startRemoteAudio() {
	a.stopRemoteAudio()
	rx := &a.radio.rxAudio
	client := a.radio.remote
	direct := a.radio.remoteIP
	if !a.radioAudioLinked || client == nil && direct == nil {
		return
	}
	var write func([]float32)
	if direct != nil && a.remoteIPUsesAndroidSpeaker() {
		write = a.localRXAudio.publishMobile
	} else {
		outputs := a.remoteDevices(false)
		index := remoteDeviceIndex(outputs, a.settings.RemoteRXOutput)
		if index < 0 || a.monitor == nil {
			rx.status.Store("Selecciona una salida de audio disponible")
			return
		}
		if err := a.monitor.StartNamed(outputs[index].Name); err != nil {
			rx.status.Store("No se pudo abrir la salida de audio: " + err.Error())
			return
		}
		write = a.monitor.Write
	}
	output := write
	write = func(samples []float32) {
		a.captures.recorder.add(samples, false)
		output(samples)
	}
	ctx, cancel := context.WithCancel(context.Background())
	processor := a.rxWDSP
	rx.cancel, rx.done = cancel, make(chan struct{})
	if direct != nil {
		rx.status.Store("Esperando audio RX de la MK2")
		go func(done chan struct{}) {
			defer close(done)
			rx.playIcomRX(ctx, direct.RXAudio(), processor.Process, write, func() bool {
				ip := direct.Snapshot()
				return a.radio.txAudio.active.Load() || ip.TX || !ip.Ready || !ip.AudioReady ||
					ip.Standby || !radioAudioLinkLive(direct.Operation().Snapshot())
			})
		}(rx.done)
		return
	}
	rx.status.Store("Esperando audio del servidor")
	go func(done chan struct{}) {
		defer close(done)
		for {
			playing := false
			err := client.PlayRX(ctx, func(samples []float32) {
				if !radioRXAudioReady(client.Snapshot()) || a.radio.txAudio.active.Load() {
					if playing {
						playing = false
						rx.meter.reset()
						rx.status.Store("Esperando confirmación de recepción de la emisora")
					}
					return
				}
				if !playing {
					rx.status.Store("Recibiendo audio de la emisora")
					playing = true
				}
				rx.meter.process(samples, processor.Process)
				write(samples)
			})
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				rx.meter.reset()
				rx.status.Store("Esperando audio del servidor")
			}
			timer := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}(rx.done)
}

func (rx *remoteRXPlayback) playIcomRX(ctx context.Context, blocks <-chan []float32, process, write func([]float32), transmitting func() bool) {
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case samples, ok := <-blocks:
			if !ok {
				rx.status.Store("Conecta en Remote-IP para escuchar la MK2")
				rx.meter.reset()
				return
			}
			timeout.Reset(2 * time.Second)
			if transmitting() {
				rx.meter.reset()
				continue
			}
			rx.status.Store("Recibiendo audio RX de la MK2")
			rx.meter.process(samples, process)
			write(samples)
		case <-timeout.C:
			rx.meter.reset()
			rx.status.Store("Sin audio RX de la MK2")
		}
	}
}

func (a *app) stopRemoteAudio() {
	rx := &a.radio.rxAudio
	if rx.cancel != nil {
		rx.cancel()
		<-rx.done
		if a.monitor != nil {
			a.monitor.Stop()
		}
		rx.cancel, rx.done = nil, nil
	}
	rx.meter.reset()
	if a.settings.connection() == connectionRemoteIP {
		rx.status.Store("Conecta en Remote-IP para escuchar la MK2")
	} else {
		rx.status.Store("Conecta con el servidor para escuchar la emisora")
	}
}

const (
	remoteOutputMenu = iota + 1
	remoteInputMenu
)

func remoteAudioRect(menu int) rl.Rectangle {
	if menu == remoteInputMenu {
		return audioDeviceRect(0)
	}
	return audioDeviceRect(1)
}

func remoteAudioItem(menu, row int) rl.Rectangle {
	rect := remoteAudioRect(menu)
	return rl.NewRectangle(rect.X, 160+float32(row)*44, rect.Width, 42)
}

func (a *app) remoteAudioSelection(menu int) ([]audioio.Device, string) {
	if menu == remoteInputMenu {
		devices := a.remoteDevices(true)
		name := a.settings.RemoteTXInput
		if a.settings.connection() == connectionRemoteIP {
			// Resolve the Windows default before adding the network endpoint.
			if name == "" && len(devices) != 0 {
				name = devices[defaultDeviceIndex(devices)].Name
			}
			devices = append([]audioio.Device{{Name: androidMicrophone}}, devices...)
			if a.settings.RemoteIPMobileTX {
				name = androidMicrophone
			}
			if windowsAudioAvailable() {
				for _, output := range a.remoteDevices(false) {
					devices = append(devices, audioio.Device{Name: windowsAudioPrefix + output.Name})
				}
			}
			if output := a.remoteWindowsTXOutput(); output != "" {
				name = windowsAudioPrefix + output
			}
		}
		return devices, name
	}
	devices := a.remoteDevices(false)
	name := a.settings.RemoteRXOutput
	if a.settings.connection() == connectionRemoteIP {
		if name == "" && len(devices) != 0 {
			name = devices[defaultDeviceIndex(devices)].Name
		}
		devices = append([]audioio.Device{{Name: androidSpeaker}}, devices...)
		if a.remoteIPUsesAndroidSpeaker() {
			name = androidSpeaker
		}
	}
	return devices, name
}

func (a *app) updateRemoteAudio(mouse rl.Vector2) bool {
	rx := &a.radio.rxAudio
	for _, menu := range []int{remoteOutputMenu, remoteInputMenu} {
		if clicked(mouse, remoteAudioRect(menu)) {
			devices, saved := a.remoteAudioSelection(menu)
			if rx.menu == menu || len(devices) == 0 {
				rx.menu = 0
			} else {
				rx.menu = menu
				rx.scroll = initialDeviceScroll(remoteDeviceIndex(devices, saved), len(devices))
			}
			return true
		}
	}
	if rx.menu == 0 {
		return false
	}
	menu := rx.menu
	devices, _ := a.remoteAudioSelection(menu)
	visible := min(8, len(devices))
	if wheel := rl.GetMouseWheelMove(); wheel > 0 {
		rx.scroll = max(0, rx.scroll-1)
	} else if wheel < 0 {
		rx.scroll = min(len(devices)-visible, rx.scroll+1)
	}
	if rl.IsKeyPressed(rl.KeyEscape) {
		rx.menu = 0
		return true
	}
	if !rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		return true
	}
	rx.menu = 0
	for row := range visible {
		if rl.CheckCollisionPointRec(mouse, remoteAudioItem(menu, row)) {
			name := devices[rx.scroll+row].Name
			if menu == remoteOutputMenu {
				if a.settings.connection() == connectionRemoteIP {
					a.settings.RemoteIPMobileRX = name == androidSpeaker
				}
				if name != androidSpeaker {
					a.settings.RemoteRXOutput = name
				}
				a.startRemoteAudio()
			} else {
				if a.transmitting() {
					a.message = "Vuelve a RX antes de cambiar de micrófono"
					return true
				}
				windowsOutput := ""
				if a.settings.connection() == connectionRemoteIP {
					a.settings.RemoteIPMobileTX = name == androidMicrophone
					windowsOutput, _ = strings.CutPrefix(name, windowsAudioPrefix)
					a.settings.RemoteIPWindowsTXOutput = windowsOutput
					if windowsOutput != "" {
						a.settings.RemoteMonitor = false
					}
				}
				if name != androidMicrophone && windowsOutput == "" {
					a.settings.RemoteTXInput = name
				}
			}
			a.save()
			a.refreshRemoteMonitor()
			return true
		}
	}
	return true
}

func (a *app) drawRemoteAudioSelectors(mouse rl.Vector2) {
	for _, selector := range []struct {
		menu               int
		label, placeholder string
	}{
		{remoteOutputMenu, "ALTAVOCES RX", "Seleccionar altavoces o auriculares"},
		{remoteInputMenu, "ENTRADA TX", "Seleccionar fuente de audio"},
	} {
		devices, saved := a.remoteAudioSelection(selector.menu)
		index := remoteDeviceIndex(devices, saved)
		name := selector.placeholder
		available := index >= 0
		if index >= 0 {
			name = devices[index].Name
			if name == androidMicrophone || name == androidSpeaker {
				name = a.mobileAudioLabel(name)
				available = a.mobilePeer() != nil
			}
		} else if saved != "" {
			name = saved + " · NO DISPONIBLE"
		}
		drawSelector(remoteAudioRect(selector.menu), selector.label, name, available, mouse)
	}
}

func (a *app) drawRemoteAudioMenu() {
	rx := &a.radio.rxAudio
	if rx.menu == 0 {
		return
	}
	devices, saved := a.remoteAudioSelection(rx.menu)
	selected := remoteDeviceIndex(devices, saved)
	for row := range min(8, len(devices)) {
		item := rx.scroll + row
		name := devices[item].Name
		if name == androidMicrophone || name == androidSpeaker {
			name = a.mobileAudioLabel(name)
		}
		drawConsoleButton(remoteAudioItem(rx.menu, row), ellipsis(name, 60), item == selected, false)
	}
}
