package main

import (
	"context"
	"encoding/binary"
	"math"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/mobile"
	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
)

func (a *app) remoteIPUsesAndroid() bool {
	return a.settings.connection() == connectionRemoteIP && a.settings.RemoteIPMobileTX
}

func (a *app) remoteIPUsesAndroidSpeaker() bool {
	return a.settings.connection() == connectionRemoteIP && a.settings.RemoteIPMobileRX
}

func queueRemotePCM(blocks chan []byte, samples []float32) {
	if blocks == nil {
		return
	}
	block := make([]byte, len(samples)*2)
	for i, sample := range samples {
		if math.IsNaN(float64(sample)) {
			sample = 0
		}
		value := int16(max(-32768, min(32767, float64(sample)*32768)))
		binary.LittleEndian.PutUint16(block[2*i:], uint16(value))
	}
	select {
	case blocks <- block:
	default:
		select {
		case <-blocks:
		default:
		}
		blocks <- block
	}
}

func startRemoteAndroidMic(ctx context.Context, phone *mobile.Peer, process func([]float32), blocks chan []byte) (<-chan struct{}, func()) {
	ctx, cancel := context.WithCancel(ctx)
	ready, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		var samples [remote.AudioSampleRate / 50]float32
		started := false
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if phone.Closed() || !phone.HasMic() {
					continue
				}
				phone.FillMic(samples[:])
				process(samples[:])
				queueRemotePCM(blocks, samples[:])
				if !started {
					close(ready)
					started = true
				}
			}
		}
	}()
	return ready, func() {
		cancel()
		<-done
	}
}

func (a *app) updateRemoteIPAndroid(phone *mobile.Peer) {
	m, tx := &a.mobile, &a.radio.txAudio
	ip := a.remoteIPState()
	m.server.SetRoute(ip.Ready && !ip.Standby && !ip.PowerPending, a.remoteIPUsesAndroid())
	if tx.android != nil && (phone != tx.android || phone.Closed()) {
		a.releaseRemoteTX()
	}
	if phone == nil || phone.Closed() {
		m.server.SetStatus(mobile.Unavailable)
		return
	}
	canStart := a.remoteIPUsesAndroid() && ip.Ready && ip.AudioReady && ip.TXKnown &&
		!ip.TX && !ip.Tuning && !ip.ChangingMode && !tx.active.Load() && a.radio.swr.cancel == nil
events:
	for range 8 {
		select {
		case event := <-phone.Events:
			switch event {
			case mobile.Press:
				if m.pressed {
					continue
				}
				m.pressed = true
				if tx.android == phone && tx.androidPTT && a.settings.PTTMode == "lock" {
					a.releaseRemoteTX()
				} else if canStart && !tx.active.Load() && a.setRemoteTX(true) {
					tx.androidPTT = true
				}
			case mobile.Release:
				m.pressed = false
				if tx.android == phone && tx.androidPTT && a.settings.PTTMode == "hold" {
					a.releaseRemoteTX()
				}
			case mobile.Cancel:
				m.pressed = false
				if tx.android == phone {
					a.releaseRemoteTX()
				}
			}
		default:
			break events
		}
	}
	status := mobile.Unavailable
	switch {
	case tx.android == phone && ip.TX:
		status = mobile.Transmitting
	case tx.android == phone:
		status = mobile.Starting
	case canStart:
		status = mobile.Receiving
	case a.remoteIPUsesAndroidSpeaker() && ip.Ready && ip.AudioReady && ip.TXKnown &&
		!ip.TX && !tx.active.Load() && a.radio.swr.cancel == nil:
		status = mobile.ReceiveOnly
	}
	m.server.SetStatus(status)
}
