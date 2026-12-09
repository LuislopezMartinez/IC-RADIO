package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/mobile"
	rl "github.com/gen2brain/raylib-go/raylib"
	"github.com/skip2/go-qrcode"
)

const mobilePort = "7301"

type mobileMic struct {
	server       *mobile.Server
	owner        *mobile.Peer
	pressed      bool
	peer         *mobile.Peer
	hold         bool
	pcPTT        bool
	usesMic      bool
	keyed        bool
	ending       bool
	started      time.Time
	addresses    []string
	addressIndex int
	pairingQR    [][]bool
	listenError  string
}

func (a *app) startMobile() {
	m := &a.mobile
	if !a.settings.MobileEnabled || m.server != nil {
		return
	}
	m.listenError = ""
	key := a.settings.MobileKey
	if len(key) < 16 || len(key) > 128 {
		var random [10]byte
		if _, err := rand.Read(random[:]); err != nil {
			m.listenError = "No se pudo generar la clave de conexión."
			return
		}
		key = hex.EncodeToString(random[:])
		a.settings.MobileKey = key
	}
	server, err := mobile.Listen("0.0.0.0:"+mobilePort, key)
	if err != nil {
		m.listenError = fmt.Sprintf("No se pudo abrir el puerto %s. %v", mobilePort, err)
		return
	}
	m.server = server
	a.localRXAudio.mobile.Store(server)
	a.refreshMobileAddresses()
}

func (a *app) stopMobile() {
	m := &a.mobile
	if m.server == nil {
		return
	}
	if m.owner != nil {
		a.stopMobileTX(true)
	}
	a.localRXAudio.mobile.Store(nil)
	m.server.Close()
	m.server, m.peer, m.pressed = nil, nil, false
	m.pairingQR = nil
}

func (a *app) refreshMobileAddresses() {
	m := &a.mobile
	var ips []string
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		ip, _, err := net.ParseCIDR(address.String())
		if err == nil && ip.To4() != nil && ip.IsPrivate() {
			ips = append(ips, ip.String())
		}
	}
	slices.Sort(ips)
	m.addresses = slices.Compact(ips)
	m.addressIndex = 0
	a.makeMobileQR()
}

var (
	mobileToggle = configControl(55, 477)
	mobileRetry  = configControl(280, 477)
	mobileCopy   = configControl(55, 665)
	mobileNextIP = configControl(280, 535)
)

func (a *app) updateMobileConfig(mouse rl.Vector2) {
	m := &a.mobile
	switch {
	case clicked(mouse, mobileToggle):
		a.settings.MobileEnabled = !a.settings.MobileEnabled
		if a.settings.MobileEnabled {
			a.startMobile()
			if m.server != nil && !a.settings.RemoteMode && a.mode == "tx" &&
				a.mobileTXRouteConfigured() && !a.txView.engine.Status().Running {
				a.reconnectAudio()
			}
		} else {
			a.stopMobile()
			m.listenError = ""
		}
		a.save()
	case a.settings.MobileEnabled && m.server == nil && clicked(mouse, mobileRetry):
		a.startMobile()
		a.save()
	case m.server != nil && clicked(mouse, mobileCopy):
		rl.SetClipboardText(a.settings.MobileKey)
	case m.server != nil && len(m.addresses) > 1 && clicked(mouse, mobileNextIP):
		m.addressIndex = (m.addressIndex + 1) % len(m.addresses)
		a.makeMobileQR()
	}
}

func (a *app) makeMobileQR() {
	m := &a.mobile
	m.pairingQR = nil
	if m.server == nil || len(m.addresses) == 0 {
		return
	}
	payload := strings.Join([]string{
		"IC-RADIO-QR/1", m.addresses[m.addressIndex], mobilePort,
		base64.RawURLEncoding.EncodeToString([]byte(a.settings.MobileKey)),
	}, "\n")
	qr, err := qrcode.New(payload, qrcode.Medium)
	if err != nil {
		a.message = "No se pudo generar el código QR."
		return
	}
	m.pairingQR = qr.Bitmap()
}

func (a *app) drawMobileConfig() {
	m := &a.mobile
	drawDarkDisplay(configContentRect)
	drawText("MICRÓFONO ANDROID", 55, 414, 28, color.text)
	label := "HABILITAR"
	if a.settings.MobileEnabled {
		label = "DESHABILITAR"
	}
	drawButton(mobileToggle, label, a.settings.MobileEnabled)
	if !a.settings.MobileEnabled {
		drawText("Activa la conexión por Wi-Fi para usar el móvil como micrófono y altavoz.", 55, 549, 21, color.muted)
		return
	}
	if m.server == nil {
		drawButton(mobileRetry, "REINTENTAR", false)
		drawText(ellipsis(m.listenError, 95), 55, 549, 21, color.text)
		return
	}
	status := "ESPERANDO TELÉFONO"
	if p := m.server.Peer(); p != nil && !p.Closed() {
		status = "TELÉFONO CONECTADO"
	}
	drawText(status, 280, 486, 21, color.text)
	address := "Sin IPv4 local detectada"
	if len(m.addresses) > 0 {
		address = m.addresses[m.addressIndex]
	}
	drawText("IP DEL PC   "+address, 55, 547, 21, color.text)
	if len(m.addresses) > 1 {
		drawButton(mobileNextIP, fmt.Sprintf("SIGUIENTE IP  %d/%d", m.addressIndex+1, len(m.addresses)), false)
	}
	drawText("PUERTO   "+mobilePort, 55, 584, 21, color.text)
	drawText("CLAVE   "+a.settings.MobileKey, 55, 621, 21, color.text)
	drawButton(mobileCopy, "COPIAR CLAVE", false)
	if bitmap := m.pairingQR; bitmap != nil {
		const x, y = 1040, 463
		module := int32(350 / len(bitmap))
		side := module * int32(len(bitmap))
		drawText("ESCANEA DESDE IC-RADIO ANDROID", x, 424, 20, color.text)
		rl.DrawRectangle(x, y, side, side, rl.White)
		for row, columns := range bitmap {
			for column, dark := range columns {
				if dark {
					rl.DrawRectangle(x+int32(column)*module, y+int32(row)*module, module, module, rl.Black)
				}
			}
		}
	}
	if a.settings.RemoteMode {
		drawText("Selecciona Modo local para usar el audio y el PTT del móvil.", 55, 749, 21, color.muted)
	}
}

func (a *app) updateMobile() {
	m := &a.mobile
	if m.server == nil {
		return
	}
	p := m.server.Peer()
	if p != m.peer {
		m.peer, m.pressed = p, false
	}
	state, online := a.radio.snapshot()
	available := a.mobileRadioReady(state, online)
	if m.owner != nil {
		switch {
		case p != m.owner || p.Closed() || !available || !a.txView.engine.Status().Running ||
			m.usesMic && !m.ending && m.owner.MicExpired() || time.Since(m.started) >= maxTXDuration:
			a.stopMobileTX(true)
		case m.keyed && !a.ptt.TX():
			m.reset(a)
		case m.keyed && !state.TX && time.Since(m.started) > time.Second:
			a.stopMobileTX(true)
		}
	}
	if p == nil || p.Closed() {
		m.pressed = false
		m.server.SetStatus(mobile.Unavailable)
		return
	}
	canStart := available && (a.settings.MobileTXInput || p.SupportsPCMic()) && a.mobileCanStart(state)
	canReceive := a.settings.MobileRXOutput && available && !state.TX && !a.ptt.TX() && a.rxView.engine.Status().Running
	for range 8 {
		select {
		case event := <-p.Events:
			switch event {
			case mobile.Press:
				if !m.pressed {
					m.pressed = true
					if m.owner == p && !m.pcPTT && !m.hold && !m.ending {
						a.stopMobileTX(false)
					} else if m.owner == nil && canStart && !p.Closed() {
						a.armMobileTX(p, false)
					}
				}
			case mobile.Release:
				m.pressed = false
				if m.owner == p && !m.pcPTT && m.hold {
					a.stopMobileTX(false)
				}
			case mobile.Cancel:
				m.pressed = false
				if m.owner == p {
					a.stopMobileTX(true)
				}
			}
		default:
			a.publishMobileStatus(canReceive, canStart, state.TX)
			return
		}
	}
	a.publishMobileStatus(canReceive, canStart, state.TX)
}

func (a *app) mobileRadioReady(state civ.State, online bool) bool {
	return !a.settings.RemoteMode && a.ptt.Connected() && online &&
		state.TXKnown && time.Since(state.TXAt) < time.Second &&
		!state.PowerPending && !state.PoweredOff && state.Tuner != 2 &&
		!a.txSignal.swrRunning.Load() && a.radio.swr.cancel == nil
}

func (a *app) mobileCanStart(state civ.State) bool {
	return !state.TX && !a.ptt.TX() && !a.signalEnding &&
		!a.txSignal.enabled.Load() && a.mobileTXRouteConfigured() && a.txView.engine.Status().Running
}

func (a *app) armMobileTX(p *mobile.Peer, pc bool) {
	p.ResetMic()
	m := &a.mobile
	m.owner, m.hold, m.pcPTT, m.started = p, a.settings.PTTMode == "hold", pc, time.Now()
	m.usesMic = a.settings.MobileTXInput
}

func (a *app) startMobilePTTFromPC() bool {
	if a.mobile.owner != nil {
		return a.mobile.pcPTT
	}
	p := a.mobilePeer()
	if p == nil {
		a.message = "Micrófono Android desconectado"
		return false
	}
	state, online := a.radio.snapshot()
	if !a.mobileRadioReady(state, online) || !a.mobileCanStart(state) {
		a.message = "Comprueba la conexión de la emisora y la salida de audio TX."
		return false
	}
	a.armMobileTX(p, true)
	return true
}

func (a *app) mobilePeer() *mobile.Peer {
	if a.mobile.server != nil {
		if p := a.mobile.server.Peer(); p != nil && !p.Closed() {
			return p
		}
	}
	return nil
}

func (a *app) mobileTXRouteConfigured() bool {
	view := a.txView
	return view.engine != nil && view.outIndex >= 0 && view.outIndex < len(view.outputs) &&
		a.settings.Output != "" && view.outputs[view.outIndex].Name == a.settings.Output
}

func (a *app) publishMobileStatus(canReceive, canStart, confirmedTX bool) {
	m := &a.mobile
	status := mobile.Unavailable
	switch {
	case m.owner != nil && m.ending:
	case m.owner != nil:
		status = mobile.StartingPC
		if m.usesMic {
			status = mobile.Starting
		}
		if !m.keyed && (!m.usesMic || m.owner.HasMic()) {
			if m.usesMic {
				a.txSignal.mobileMic.Store(m.owner)
			}
			if canStart && !m.owner.Closed() && a.setLocalTX(true) {
				m.keyed = true
				m.started = time.Now()
			} else {
				if canStart {
					a.clearMobileLine()
				}
				m.reset(a)
				status = mobile.Unavailable
			}
		}
		if m.keyed && confirmedTX {
			status = mobile.TransmittingPC
			if m.usesMic {
				status = mobile.Transmitting
			}
		}
	case canStart && !a.settings.MobileTXInput:
		status = mobile.ReceivingPC
	case canStart:
		status = mobile.Receiving
	case canReceive:
		status = mobile.ReceiveOnly
	}
	m.server.SetStatus(status)
}

func (a *app) stopMobileTX(immediate bool) {
	m := &a.mobile
	if !m.keyed || !a.ptt.TX() {
		m.reset(a)
		return
	}
	if immediate {
		a.signalSequencer.Stop()
		a.signalEnding = true
	}
	m.ending = true
	m.server.SetStatus(mobile.Unavailable)
	if p := m.owner; p != nil {
		p.ResetMic()
	}
	if !a.setLocalTX(false) {
		a.clearMobileLine()
	}
	if !a.ptt.TX() {
		m.reset(a)
	}
}

func (a *app) clearMobileLine() {
	if a.ptt.Connected() && a.ptt.SetTX(false) != nil {
		a.disconnectRadio()
		a.message = "Error al liberar PTT del móvil. Puerto cerrado."
	}
}

func (m *mobileMic) reset(a *app) {
	m.owner, m.keyed, m.ending, m.pcPTT = nil, false, false, false
	a.txSignal.mobileMic.Store(nil)
}
