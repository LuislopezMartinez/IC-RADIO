package main

import (
	"errors"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
)

const (
	androidMicrophone = "Micrófono Android (red)"
	androidSpeaker    = "Altavoz Android (red)"
)

type localAudioChoice struct {
	windowsOutput string
	label         string
	index         int
	mobile        bool
	followWindows bool
}

func (a *app) mobileAudioLabel(name string) string {
	if a.mobilePeer() == nil {
		return name + " · DESCONECTADO"
	}
	return name
}

func (a *app) localAudioChoices(selector int) ([]localAudioChoice, int) {
	input := selector == 0
	devices, physicalIndex := a.outputs, a.outIndex
	if input {
		devices, physicalIndex = a.inputs, a.inIndex
	}
	var choices []localAudioChoice
	selected := -1
	if a.mode == "rx" && !input {
		if len(devices) != 0 {
			choices = append(choices, localAudioChoice{
				label: "WINDOWS DEFAULT → " + deviceName(devices, defaultDeviceIndex(devices)),
				index: defaultDeviceIndex(devices), followWindows: true,
			})
			if a.settings.RXFollowDefault && !a.settings.MobileRXOutput {
				selected = 0
			}
		}
		if a.settings.MobileRXOutput {
			selected = len(choices)
		}
		choices = append(choices, localAudioChoice{label: a.mobileAudioLabel(androidSpeaker), mobile: true})
	}
	if a.mode == "tx" && input {
		if a.settings.MobileTXInput {
			selected = len(choices)
		}
		choices = append(choices, localAudioChoice{label: a.mobileAudioLabel(androidMicrophone), mobile: true})
	}
	for index, device := range devices {
		if selected == -1 && index == physicalIndex {
			selected = len(choices)
		}
		label := device.Name
		if device.IsDefault {
			label += "  ·  CURRENT WINDOWS DEFAULT"
		}
		choices = append(choices, localAudioChoice{label: label, index: index})
	}
	if a.mode == "tx" && input && windowsAudioAvailable() {
		for _, output := range a.outputs {
			if isRadioUSBCodec(output.Name) {
				continue
			}
			if a.settings.WindowsTXOutput == output.Name {
				selected = len(choices)
			}
			choices = append(choices, localAudioChoice{
				label: windowsAudioPrefix + output.Name, windowsOutput: output.Name,
			})
		}
	}
	return choices, selected
}

func (a *app) selectLocalAudio(selector int, choice localAudioChoice) {
	if a.mode == "tx" && a.transmitting() && (choice.windowsOutput != "" || a.settings.WindowsTXOutput != "") {
		a.message = "Vuelve a RX antes de cambiar la ruta de Audio de Windows"
		return
	}
	if a.mobile.owner != nil || choice.mobile && a.transmitting() {
		a.message = "Vuelve a RX antes de cambiar la ruta de audio Android."
		return
	}
	if selector == 0 {
		if a.mode == "tx" {
			a.settings.MobileTXInput = choice.mobile
			a.settings.WindowsTXOutput = choice.windowsOutput
			if choice.windowsOutput != "" && a.monitor != nil {
				a.monitor.Stop()
				a.settings.MonitorEnabled = false
			}
		}
		if !choice.mobile && choice.windowsOutput == "" {
			a.inIndex = choice.index
		}
	} else if a.mode == "rx" {
		a.settings.MobileRXOutput = choice.mobile
		a.settings.RXFollowDefault = choice.followWindows
		a.defaultOutputName = ""
		if !choice.mobile {
			a.outIndex = choice.index
		}
		if choice.followWindows {
			a.defaultOutputName = deviceName(a.outputs, a.outIndex)
			a.lastDefaultEndpointName = ""
		}
		if choice.mobile && a.monitor != nil {
			a.monitor.Stop()
			a.settings.MonitorEnabled = false
		}
	} else {
		a.outIndex = choice.index
	}
	a.reconnectAudio()
}

func (a *app) startAudioRoute() error {
	a.localRXAudio.toMobile.Store(a.settings.MobileRXOutput)
	if a.mode == "tx" {
		return a.startLocalTXAudio(a.engine, a.outputs, a.inIndex, a.outIndex)
	}
	if a.settings.MobileRXOutput {
		return a.engine.StartCapture(a.inIndex)
	}
	return a.engine.Start(a.inIndex, a.outIndex)
}

func (a *app) startLocalTXAudio(engine *audioio.Engine, outputs []audioio.Device, inIndex, outIndex int) error {
	if !a.radioAudioLinked {
		return errors.New("conecta la emisora para abrir el audio TX")
	}
	output := deviceName(outputs, outIndex)
	if isConfiguredRadioOutput(output, a.settings.Output) {
		_ = audioio.PreparePlaybackEndpoint(output)
	}
	a.stopLocalWindowsAudio()
	switch {
	case a.settings.MobileTXInput:
		return engine.StartPlayback(outIndex, a.txSignal.fillMobileMic)
	case a.settings.WindowsTXOutput != "":
		return a.startLocalWindowsAudio(engine, output, outIndex)
	default:
		return engine.Start(inIndex, outIndex)
	}
}

func (p *testToneProcessor) fillMobileMic(samples []float32) {
	if peer := p.mobileMic.Load(); peer != nil {
		peer.FillMic(samples)
	} else {
		clear(samples)
	}
}
