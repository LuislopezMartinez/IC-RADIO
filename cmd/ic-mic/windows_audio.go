package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
)

const windowsAudioPrefix = "Audio de Windows · "

// Keep a short backlog between the independent Windows capture and USB
// playback clocks. Discard old samples when playback falls behind.
type windowsAudioBuffer struct {
	mu      sync.Mutex
	samples []float32
}

func (b *windowsAudioBuffer) write(samples []float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	limit := cap(b.samples)
	if len(samples) > limit {
		samples = samples[len(samples)-limit:]
	}
	if excess := len(b.samples) + len(samples) - limit; excess > 0 {
		b.samples = b.samples[:copy(b.samples, b.samples[excess:])]
	}
	b.samples = append(b.samples, samples...)
}

func (b *windowsAudioBuffer) read(samples []float32) {
	b.mu.Lock()
	defer b.mu.Unlock()
	count := copy(samples, b.samples)
	clear(samples[count:])
	b.samples = b.samples[:copy(b.samples, b.samples[count:])]
}

func (a *app) stopLocalWindowsAudio() {
	if a.closeWindowsCapture != nil {
		a.closeWindowsCapture()
		a.closeWindowsCapture = nil
	}
}

func (a *app) startLocalWindowsAudio(engine *audioio.Engine, output string, outIndex int) error {
	engine.Stop()
	name := a.settings.WindowsTXOutput
	if name == output || isRadioUSBCodec(name) {
		return fmt.Errorf("elige una salida de Windows distinta de la salida a radio")
	}
	buffer := &windowsAudioBuffer{samples: make([]float32, 0, remote.AudioSampleRate/10)}
	closeCapture, err := openTXCapture(name, true, buffer.write, nil)
	if err != nil {
		return err
	}
	if err := engine.StartPlayback(outIndex, buffer.read); err != nil {
		closeCapture()
		return err
	}
	a.closeWindowsCapture = closeCapture
	return nil
}

func (a *app) remoteWindowsTXOutput() string {
	if a.settings.connection() == connectionRemoteIP {
		return a.settings.RemoteIPWindowsTXOutput
	}
	return ""
}

func openRemoteWindowsAudio(ctx context.Context, name string, process func([]float32), blocks chan []byte) (func(), error) {
	buffer := &windowsAudioBuffer{samples: make([]float32, 0, remote.AudioSampleRate/10)}
	closeCapture, err := openTXCapture(name, true, buffer.write, nil)
	if err != nil {
		return nil, err
	}
	// WASAPI can stop delivering callbacks when the output is idle. Keep the
	// existing TX transport fed with 20 ms frames, including silence.
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		var samples [remote.AudioSampleRate / 50]float32
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				buffer.read(samples[:])
				process(samples[:])
				queueRemotePCM(blocks, samples[:])
			}
		}
	}()
	return func() {
		cancel()
		<-done
		closeCapture()
	}, nil
}
