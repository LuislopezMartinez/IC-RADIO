//go:build cgo

package main

// #include <stdlib.h>
import "C"

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"

	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
	"github.com/gen2brain/malgo"
)

func openRemoteMic(name string, process func([]float32), blocks chan []byte) (func(), error) {
	return openTXCapture(name, false, process, blocks)
}

func windowsAudioAvailable() bool { return runtime.GOOS == "windows" }

func openTXCapture(name string, loopback bool, process func([]float32), blocks chan []byte) (func(), error) {
	var backends []malgo.Backend
	capture, enumerate := malgo.Capture, malgo.Capture
	if loopback {
		backends = []malgo.Backend{malgo.BackendWasapi}
		capture, enumerate = malgo.Loopback, malgo.Playback
	}
	ctx, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, err
	}
	closeContext := func() {
		_ = ctx.Uninit()
		ctx.Free()
	}
	inputs, err := ctx.Devices(enumerate)
	if err != nil {
		closeContext()
		return nil, err
	}
	cfg := malgo.DefaultDeviceConfig(capture)
	for i := range inputs {
		if inputs[i].Name() == name {
			cfg.Capture.DeviceID = inputs[i].ID.Pointer()
			break
		}
	}
	if cfg.Capture.DeviceID == nil {
		closeContext()
		return nil, fmt.Errorf("dispositivo de audio no encontrado: %s", name)
	}
	freeID := func() { C.free(cfg.Capture.DeviceID) }
	cfg.SampleRate = remote.AudioSampleRate
	cfg.PeriodSizeInMilliseconds = 20
	cfg.Capture.Format, cfg.Capture.Channels = malgo.FormatF32, 1
	var samples []float32
	device, err := malgo.InitDevice(ctx.Context, cfg, malgo.DeviceCallbacks{Data: func(_, pcm []byte, frames uint32) {
		if frames == 0 || len(pcm) < int(frames)*4 {
			return
		}
		if cap(samples) < int(frames) {
			samples = make([]float32, frames)
		}
		samples = samples[:frames]
		for i := range samples {
			samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(pcm[i*4:]))
		}
		process(samples)
		queueRemotePCM(blocks, samples)
	}})
	if err != nil {
		freeID()
		closeContext()
		return nil, err
	}
	if err := device.Start(); err != nil {
		device.Uninit()
		freeID()
		closeContext()
		return nil, err
	}
	return func() {
		device.Uninit()
		freeID()
		closeContext()
	}, nil
}
