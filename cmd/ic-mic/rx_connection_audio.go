package main

import (
	"sync/atomic"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/mobile"
)

type connectedRXAudio struct {
	capture  *captureRecorder
	enabled  atomic.Bool
	toMobile atomic.Bool
	dsp      audioio.Processor
	mobile   atomic.Pointer[mobile.Server]
}

func (p *connectedRXAudio) Process(samples []float32) {
	if !p.enabled.Load() {
		clear(samples)
		return
	}
	p.dsp.Process(samples)
	if p.capture != nil {
		p.capture.add(samples, false)
	}
	if p.toMobile.Load() {
		p.publishMobile(samples)
	}
}

func (p *connectedRXAudio) publishMobile(samples []float32) {
	if server := p.mobile.Load(); server != nil {
		server.PublishRX(samples)
	}
}

func radioRXAudioReady(state civ.State) bool {
	return state.Error == "" && !state.PowerPending && !state.PoweredOff &&
		!state.TX && time.Since(state.LastReply) < 2*time.Second
}
