package main

import (
	"context"
	"encoding/binary"
	"math"
	"time"
)

type pttMode int

const (
	pttHold pttMode = iota
	pttLatch
)

type mobilePTT struct {
	mode        pttMode
	cancel      context.CancelFunc
	done        <-chan error
	blocks      chan []byte
	failed      time.Time
	gainDB      int
	appliedGain float64
}

var txGainSteps = [...]int{0, 3, 6, 9, 12}

func (ui *console) pressPTT() {
	tx := &ui.tx
	if tx.done != nil {
		if tx.mode == pttLatch {
			tx.stop()
		}
		return
	}
	radio := ui.live
	if !radio.canControl() || !radio.lan.AudioReady || radio.lan.Tuning || radio.lan.ChangingMode || radio.state.Tuner == 2 {
		tx.failed = time.Now().Add(2 * time.Second)
		return
	}
	ui.rx.stop()
	if !startTxMicrophone() {
		tx.failed = time.Now().Add(2 * time.Second)
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	blocks, done := make(chan []byte, 3), make(chan error, 1)
	tx.cancel, tx.blocks, tx.done = cancel, blocks, done
	tx.appliedGain = 0
	tx.failed = time.Time{}
	go func() { done <- radio.client.Transmit(ctx, blocks) }()
}

func (tx *mobilePTT) stop() {
	if tx.cancel != nil {
		tx.cancel()
		tx.cancel = nil
		tx.blocks = nil
		stopTxMicrophone()
	}
}

func (tx *mobilePTT) releaseContact() {
	if tx.mode == pttHold {
		tx.stop()
	}
}

func (ui *console) updatePTT() {
	tx := &ui.tx
	if tx.done == nil {
		return
	}
	select {
	case err := <-tx.done:
		tx.stop()
		tx.done = nil
		if err != nil {
			tx.failed = time.Now().Add(2 * time.Second)
		}
		return
	default:
	}
	if tx.cancel == nil {
		return
	}
	if !ui.live.lan.Ready || !ui.live.lan.AudioReady || !ui.live.state.TXKnown {
		tx.stop()
		return
	}

	// AudioRecord provides 48 kHz mono samples. Feed only fresh PCM to the transport.
	var samples [1920]int16
	count := readTxMicrophone(samples[:])
	if count < 0 {
		tx.stop()
		tx.failed = time.Now().Add(2 * time.Second)
		return
	}
	if count == 0 {
		return
	}
	pcm := tx.encodePCM(samples[:count])
	select {
	case tx.blocks <- pcm:
	default:
	}
}

func (tx *mobilePTT) encodePCM(samples []int16) []byte {
	gain := 1.0
	if tx.gainDB > 0 {
		const peakLimit = 31128 // About 95% of PCM full scale.
		target := math.Pow(10, float64(tx.gainDB)/20)
		peak := 0.0
		for _, sample := range samples {
			peak = max(peak, math.Abs(float64(sample)))
		}
		if peak > 0 {
			target = min(target, peakLimit/peak)
		}
		if tx.appliedGain == 0 || target < tx.appliedGain {
			tx.appliedGain = target
		} else {
			// Limit peaks immediately, then restore gain over about 200 ms.
			recovery := -math.Expm1(-float64(len(samples)) / (48000 * 0.2))
			tx.appliedGain += (target - tx.appliedGain) * recovery
		}
		gain = tx.appliedGain
	}
	pcm := make([]byte, len(samples)*2)
	for i, sample := range samples {
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(math.Round(float64(sample)*gain))))
	}
	return pcm
}
