package main

import (
	"math"
	"sync"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
)

const rxActivityWindow = 350 * time.Millisecond

type rxAudio struct {
	muted   bool
	mu      sync.Mutex
	audible bool
	playing bool
	last    time.Time
	level   float32
	cancel  chan struct{}
	done    chan struct{}
}

func (rx *rxAudio) start(client *icomlan.Client) {
	cancel, done := make(chan struct{}), make(chan struct{})
	rx.cancel, rx.done = cancel, done
	go func() {
		defer close(done)
		packets := client.RXAudio()
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-cancel:
				return
			case now := <-tick.C:
				rx.mu.Lock()
				if now.Sub(rx.last) >= rxActivityWindow {
					rx.flushLocked()
					rx.level = 0
				}
				rx.mu.Unlock()
			case packet, ok := <-packets:
				if !ok {
					return
				}
				if state := client.Snapshot(); !state.Ready || state.TX {
					continue
				}
				rx.mu.Lock()
				rx.last = time.Now()
				rx.level = (rx.level + rxLevel(packet)) / 2
				if rx.audible {
					rx.playing = playRXAudio(packet) || rx.playing
				}
				rx.mu.Unlock()
			}
		}
	}()
}

func rxLevel(samples []float32) float32 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, sample := range samples {
		sum += float64(sample) * float64(sample)
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	// A logarithmic meter keeps quiet speech visible.
	return float32(min(max((20*math.Log10(rms)+60)/60, 0), 1))
}

func (rx *rxAudio) meter(now time.Time) (bool, float32) {
	rx.mu.Lock()
	defer rx.mu.Unlock()
	return now.Sub(rx.last) < rxActivityWindow, rx.level
}

func (rx *rxAudio) flushLocked() {
	if rx.playing {
		stopRXAudio()
		rx.playing = false
	}
}

func (rx *rxAudio) setAudible(enabled bool) {
	rx.mu.Lock()
	defer rx.mu.Unlock()
	rx.audible = enabled
	if !enabled {
		rx.flushLocked()
	}
}

func (rx *rxAudio) stop() { rx.setAudible(false) }

func (rx *rxAudio) reset() {
	rx.stop()
	if rx.cancel != nil {
		close(rx.cancel)
		<-rx.done
		rx.cancel, rx.done = nil, nil
	}
	rx.mu.Lock()
	rx.last, rx.level = time.Time{}, 0
	rx.mu.Unlock()
}
