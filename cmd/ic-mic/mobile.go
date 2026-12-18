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

const (
	mobileMicStartTimeout  = 2 * time.Second
	mobileTXConfirmTimeout = 1500 * time.Millisecond
)

type mobileMic struct {
	server        *mobile.Server
	owner         *mobile.Peer
	pressed       bool
	peer          *mobile.Peer
	hold          bool
	pcPTT         bool
	usesMic       bool
	keyed         bool
	ending        bool
	started       time.Time
	confirmedTXAt time.Time
	addresses     []string
	addressIndex  int
	pairingQR     [][]bool
	listenError   string
	showKey       bool
	copiedUntil   time.Time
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
	if a.radio.txAudio.android != nil {
		a.releaseRemoteTX()
	}
	a.localRXAudio.mobile.Store(nil)
	m.server.Close()
	m.server, m.peer, m.pressed = nil, nil, false
	m.pairingQR = nil
	m.showKey = false
	m.copiedUntil = time.Time{}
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
	mobileToggle  = configControl(64, 493)
	mobileRetry   = configControl(291, 493)
	mobileCopy    = configControl(322, 755)
	mobileShowKey = configControl(89, 755)
	mobileNextIP  = configControl(615, 603)
)

func (a *app) updateMobileConfig(mouse rl.Vector2) {
	m := &a.mobile
	switch {
	case clicked(mouse, mobileToggle):
		a.settings.MobileEnabled = !a.settings.MobileEnabled
		if a.settings.MobileEnabled {
			a.startMobile()
			if m.server != nil && !a.settings.isRemote() && a.mode == "tx" &&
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
		m.copiedUntil = time.Now().Add(2 * time.Second)
	case m.server != nil && clicked(mouse, mobileShowKey):
		m.showKey = !m.showKey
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
	drawConfigCard(configContentRect)
	drawText("Micrófono Android", 64, 413, 31, configText)
	drawText("Usa el móvil como entrada TX o altavoz RX por la red local.", 64, 451, 18, configMuted)
	label := "HABILITAR"
	if a.settings.MobileEnabled {
		label = "DESHABILITAR"
	}
	drawConfigButton(mobileToggle, label, a.settings.MobileEnabled, true, !a.settings.MobileEnabled)
	if !a.settings.MobileEnabled {
		drawConfigStatus(291, 504, "SERVICIO DESACTIVADO", configMuted)
		return
	}
	if m.server == nil {
		drawButton(mobileRetry, "REINTENTAR", false)
		drawText(ellipsis(m.listenError, 110), 64, 554, 19, color.amber)
		return
	}
	status := "ESPERANDO TELÉFONO"
	tint := color.amber
	if peer := a.mobilePeer(); peer != nil {
		status = "TELÉFONO CONECTADO"
		if peer.UsesOpus() {
			status += " · OPUS"
		} else {
			status += " · PCM"
		}
		tint = configAccent
	}
	drawConfigStatus(291, 504, status, tint)
	drawConfigCard(rl.NewRectangle(64, 561, 783, 261))
	drawText("Datos de conexión", 89, 578, 22, configText)
	address := "Sin IPv4 local detectada"
	if len(m.addresses) > 0 {
		address = m.addresses[m.addressIndex]
	}
	drawText("IP DEL PC", 89, 619, 16, configMuted)
	drawText(address, 203, 615, 22, configText)
	drawText("PUERTO", 89, 662, 16, configMuted)
	drawText(mobilePort, 203, 658, 22, configText)
	drawText("CLAVE", 89, 705, 16, configMuted)
	key := "********"
	reveal := "MOSTRAR CLAVE"
	if m.showKey {
		key = ellipsis(a.settings.MobileKey, 43)
		reveal = "OCULTAR CLAVE"
	}
	drawText(key, 203, 701, 22, configText)
	ipAction := "SIGUIENTE IP"
	if len(m.addresses) > 1 {
		ipAction = fmt.Sprintf("SIGUIENTE IP  %d/%d", m.addressIndex+1, len(m.addresses))
	}
	drawConfigButton(mobileNextIP, ipAction, false, len(m.addresses) > 1, false)
	drawConfigButton(mobileShowKey, reveal, m.showKey, true, false)
	copyLabel := "COPIAR CLAVE"
	copied := time.Now().Before(m.copiedUntil)
	if copied {
		copyLabel = "CLAVE COPIADA"
	}
	drawConfigButton(mobileCopy, copyLabel, copied, true, false)
	drawConfigCard(rl.NewRectangle(900, 437, 635, 413))
	drawText("Vincular por QR", 930, 462, 25, configText)
	drawText("Pulsa Escanear QR en IC-RADIO Android.", 930, 497, 17, configMuted)
	if bitmap := m.pairingQR; bitmap != nil {
		const y = 532
		module := int32(295 / len(bitmap))
		side := module * int32(len(bitmap))
		x := int32(1218) - side/2
		rl.DrawRectangle(x, y, side, side, rl.White)
		for row, columns := range bitmap {
			for column, dark := range columns {
				if dark {
					rl.DrawRectangle(x+int32(column)*module, y+int32(row)*module, module, module, rl.Black)
				}
			}
		}
	} else {
		drawText("Hace falta una IPv4 local para mostrar el QR.", 930, 545, 18, configMuted)
	}
	if a.settings.connection() == connectionRemoteIP {
		drawText("Selecciona Micrófono Android (red) en Audio → TX.", 64, 836, 17, configMuted)
	} else if a.settings.isRemote() {
		drawText("Selecciona Modo local para usar el audio y el PTT del móvil.", 64, 836, 17, color.amber)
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
	if a.settings.connection() == connectionRemoteIP {
		a.updateRemoteIPAndroid(p)
		return
	}
	state, online := a.radio.snapshot()
	local := a.settings.connection() == connectionLocal
	radioConnected := online && !state.PowerPending && !state.PoweredOff && (!local || a.ptt.Connected())
	m.server.SetRoute(radioConnected, local && a.settings.MobileTXInput)
	available := a.mobileRadioReady(state, online)
	if m.owner != nil {
		if m.keyed && state.TX && state.TXAt.After(m.started) {
			m.confirmedTXAt = state.TXAt
		}
		var reason string
		switch {
		case p != m.owner || p.Closed():
			reason = "PTT Android liberado: se perdió la conexión con el móvil"
		case !a.mobileRadioConnected(state, online) || !a.txView.engine.Status().Running:
			reason = "PTT Android liberado: falla el enlace CI-V o la salida TX"
		case m.usesMic && !m.ending && !m.keyed && time.Since(m.started) >= mobileMicStartTimeout:
			reason = "El micrófono Android no envió audio. Comprueba el permiso de micrófono"
		case m.usesMic && !m.ending && m.keyed && m.owner.MicExpired():
			reason = "PTT Android liberado: dejó de llegar audio del móvil"
		case time.Since(m.started) >= maxTXDuration:
			reason = "PTT Android liberado: límite de transmisión"
		case m.keyed && !a.ptt.TX():
			m.reset(a)
		case m.keyed:
			reason = m.txConfirmationError(state, time.Now())
		}
		if reason != "" {
			a.stopMobileTX(true)
			if !a.ptt.TX() && a.ptt.Connected() {
				a.message = reason
			}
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
			a.publishMobileStatus(canReceive, canStart)
			return
		}
	}
	a.publishMobileStatus(canReceive, canStart)
}

func (m *mobileMic) txConfirmationError(state civ.State, now time.Time) string {
	if m.confirmedTXAt.IsZero() {
		if now.Sub(m.started) >= mobileTXConfirmTimeout {
			return "La emisora no confirmó TX. Revisa USB SEND y la línea DTR/RTS"
		}
	} else if !state.TX && state.TXAt.After(m.confirmedTXAt) || now.Sub(m.confirmedTXAt) >= mobileTXConfirmTimeout {
		return "PTT Android liberado: ya no hay confirmación de TX por CI-V"
	}
	return ""
}

func (a *app) mobileRadioReady(state civ.State, online bool) bool {
	return a.mobileRadioConnected(state, online) && state.TXKnown && time.Since(state.TXAt) < time.Second
}

func (a *app) mobileRadioConnected(state civ.State, online bool) bool {
	return !a.settings.isRemote() && a.ptt.Connected() && online &&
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

func (a *app) publishMobileStatus(canReceive, canStart bool) {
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
				if session, ok := a.radio.session.(*civ.Session); ok {
					session.ConfirmRemotePTT(true)
				}
			} else {
				if canStart {
					a.clearMobileLine()
				}
				m.reset(a)
				status = mobile.Unavailable
			}
		}
		if m.keyed && !m.confirmedTXAt.IsZero() {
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
	if session, ok := a.radio.session.(*civ.Session); ok && m.keyed {
		session.ConfirmRemotePTT(false)
	}
	m.owner, m.keyed, m.ending, m.pcPTT = nil, false, false, false
	m.confirmedTXAt = time.Time{}
	a.txSignal.mobileMic.Store(nil)
}
