package main

import (
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func radioAudioLinkLive(state civ.State) bool {
	return state.Error == "" && !state.PowerPending && !state.PoweredOff &&
		time.Since(state.LastReply) < 2*time.Second
}

func (a *app) radioAudioLinkReady(state civ.State) bool {
	if a.settings.isRemote() {
		if client := a.radio.remoteIP; client != nil {
			ip := client.Snapshot()
			return ip.Ready && ip.AudioReady && !ip.Standby && radioAudioLinkLive(state)
		}
		return a.radio.remote != nil && radioAudioLinkLive(state)
	}
	if !a.ptt.Connected() {
		return false
	}
	if a.radio.session == nil {
		return a.settings.DisableCIV
	}
	return radioAudioLinkLive(state)
}

func (a *app) updateRadioAudioLink(state civ.State) {
	ready := a.radioAudioLinkReady(state)
	local := !a.settings.isRemote()
	a.localRXAudio.enabled.Store(local && ready && !state.TX && !a.ptt.TX())
	if ready == a.radioAudioLinked {
		return
	}
	a.radioAudioLinked = ready
	if !ready {
		a.stopRadioAudioRoutes()
		if local && a.ptt.TX() {
			a.finishLocalPTT()
		}
		return
	}
	if !local {
		a.startRemoteAudio()
		a.refreshRemoteMonitor()
		return
	}
	tx := &a.txView
	if tx.outIndex >= 0 {
		if err := a.startLocalTXAudio(tx.engine, tx.outputs, tx.inIndex, tx.outIndex); err != nil {
			a.message = "Audio TX: " + err.Error()
		}
	}
	if !state.TX && a.settings.RXInput != "" && (a.settings.RXOutput != "" || a.settings.MobileRXOutput) {
		if err := a.startRXMonitor(); err != nil {
			a.message = "Audio RX: " + err.Error()
		}
	}
	if a.settings.MonitorEnabled {
		if err := a.startOutputMonitor(); err != nil {
			a.message = "MON: " + err.Error()
		}
	}
}

func (a *app) stopRadioAudioRoutes() {
	a.localRXAudio.enabled.Store(false)
	a.closeRemoteMonitor()
	a.stopRemoteTX()
	a.stopRemoteAudio()
	a.stopRXMonitor()
	if a.txView.engine != nil {
		a.txView.engine.Stop()
	}
	a.stopLocalWindowsAudio()
	if a.monitor != nil {
		a.monitor.Stop()
	}
}
