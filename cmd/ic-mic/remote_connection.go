package main

import (
	"net"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	editRemoteHost = iota + 1
	editRemotePort
	editRemotePassword
)

type connectionMode string

const (
	connectionLocal     connectionMode = "local"
	connectionRemoteUSB connectionMode = "remote-usb"
	connectionRemoteIP  connectionMode = "remote-ip"
)

var connectionModes = [...]struct {
	mode  connectionMode
	label string
}{
	{connectionLocal, "LOCAL USB"},
	{connectionRemoteIP, "REMOTE-IP"},
}

func (s settings) connection() connectionMode {
	switch s.ConnectionMode {
	case connectionLocal, connectionRemoteUSB, connectionRemoteIP:
		return s.ConnectionMode
	case "remote":
		return connectionRemoteUSB
	}
	if s.RemoteMode {
		return connectionRemoteUSB
	}
	return connectionLocal
}

func (s settings) isRemote() bool { return s.connection() != connectionLocal }

func (s *settings) migrateConnectionMode() bool {
	mode := s.connection()
	legacy := mode == connectionRemoteUSB
	if legacy {
		mode = connectionRemoteIP
	}
	s.ConnectionMode, s.RemoteMode = mode, false
	return legacy
}

func (a *app) remoteConnected() bool {
	ip := a.remoteIPState()
	return a.radio.remote != nil || ip.Connecting || ip.Ready
}

func connectionModeRect(index int) rl.Rectangle {
	return rl.NewRectangle(1100+225*float32(index), 106, 205, 34)
}

func (a *app) remoteTarget() (string, string) {
	host, port := a.settings.RemoteHost, a.settings.RemotePort
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = remote.DefaultPort
	}
	return host, port
}

func (a *app) connectRemote() bool {
	if a.settings.connection() == connectionRemoteIP {
		return a.connectRemoteIP()
	}
	host, port := a.remoteTarget()
	number, err := strconv.ParseUint(port, 10, 16)
	if err != nil || number == 0 || !validRemoteHost(host) {
		a.message = "Revisa la dirección y el puerto del servidor en CFG"
		a.radio.page = pageConfig
		return false
	}
	if a.radio.remotePassword == "" {
		a.message = "Introduce la contraseña del servidor y pulsa Enter"
		a.radio.page = pageConfig
		a.radio.remoteEdit, a.radio.input = editRemotePassword, ""
		return false
	}
	a.radio.remote = remote.Connect(net.JoinHostPort(host, strconv.FormatUint(number, 10)), a.radio.remotePassword)
	a.radio.session = a.radio.remote
	a.radio.requestInitialVFO()
	a.message = "Servidor remoto · " + net.JoinHostPort(host, port)
	a.startRemoteAudio()
	return true
}

func validRemoteHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	return host != "" && strings.Trim(host, ".-") != "" && strings.IndexFunc(host, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-')
	}) == -1
}

func (a *app) updateConnectionMode(mouse rl.Vector2) bool {
	r := &a.radio
	for index, option := range connectionModes {
		if !clicked(mouse, connectionModeRect(index)) {
			continue
		}
		mode := option.mode
		if mode == a.settings.connection() {
			return true
		}
		if a.settings.isRemote() {
			a.closeRemoteMonitor()
		}
		a.disconnectRadio()
		a.message = ""
		a.settings.ConnectionMode, a.settings.RemoteMode = mode, false
		if mode == connectionRemoteIP {
			a.switchMode("rx")
			a.stopRemoteAudio()
			a.message = ""
		}
		if mode != connectionLocal {
			if a.configPanel == configPTT || a.configPanel == configSignal {
				a.configPanel = configUSB
				a.capturingPTTKey = false
			}
			a.stopRXMonitor()
			a.txView.engine.Stop()
			a.stopLocalWindowsAudio()
			if a.monitor != nil {
				a.monitor.Stop()
			}
			a.signalSequencer.Stop()
			a.refreshRemoteMonitor()
		} else {
			a.switchMode("tx")
			a.reconnectAudio()
			if a.settings.RXInput != "" && (a.settings.RXOutput != "" || a.settings.MobileRXOutput) {
				if err := a.startRXMonitor(); err != nil {
					a.message = "RX monitor: " + err.Error()
				}
			}
			if a.settings.MonitorEnabled {
				if err := a.startOutputMonitor(); err != nil {
					a.message = "TX monitor: " + err.Error()
				}
			}
		}
		a.save()
		return true
	}
	if a.settings.connection() == connectionRemoteIP {
		a.updateRemoteIPConfig(mouse)
		return true
	}
	if a.settings.connection() == connectionLocal {
		return false
	}
	if r.remoteEdit != 0 {
		if rl.IsKeyPressed(rl.KeyEscape) {
			r.input = ""
			r.remoteEdit = 0
			return true
		}
		switch r.remoteEdit {
		case editRemoteHost:
			r.collectInput("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.:-", 253)
		case editRemotePort:
			r.collectInput("0123456789", 5)
		case editRemotePassword:
			for key := rl.GetCharPressed(); key > 0; key = rl.GetCharPressed() {
				char := rune(key)
				if unicode.IsPrint(char) && len(r.input)+utf8.RuneLen(char) <= 128 {
					r.input += string(char)
				}
			}
			if rl.IsKeyPressed(rl.KeyBackspace) && len(r.input) > 0 {
				_, size := utf8.DecodeLastRuneInString(r.input)
				r.input = r.input[:len(r.input)-size]
			}
		}
		if rl.IsKeyPressed(rl.KeyEnter) {
			if r.remoteEdit == editRemotePassword {
				if len(r.input) < 8 || strings.TrimSpace(r.input) != r.input {
					a.message = "Usa al menos 8 caracteres, sin espacios al principio ni al final"
					return true
				}
				r.remotePassword, r.input, r.remoteEdit = r.input, "", 0
				a.message = "Contraseña lista. Pulsa Encendido o Conectar."
				return true
			}
			if r.remoteEdit == editRemoteHost {
				if !validRemoteHost(r.input) {
					a.message = "Introduce una dirección IP o un nombre de servidor"
					return true
				}
				a.settings.RemoteHost = r.input
			} else {
				number, err := strconv.ParseUint(r.input, 10, 16)
				if err != nil || number == 0 {
					a.message = "El puerto debe estar entre 1 y 65535"
					return true
				}
				a.settings.RemotePort = strconv.FormatUint(number, 10)
			}
			r.remoteEdit = 0
			a.message = "Destino remoto guardado"
			a.save()
		}
		return true
	}
	if clicked(mouse, configConnect) {
		if r.remote != nil {
			a.disconnectRadio()
		} else {
			a.connectRemote()
		}
	} else if clicked(mouse, remotePasswordRect()) {
		if r.remote != nil {
			a.disconnectRadio()
		}
		r.remoteEdit, r.input = editRemotePassword, ""
	} else if r.remote == nil {
		host, port := a.remoteTarget()
		if clicked(mouse, remoteHostRect()) {
			r.remoteEdit, r.input = editRemoteHost, host
		} else if clicked(mouse, remotePortRect()) {
			r.remoteEdit, r.input = editRemotePort, port
		}
	}
	return true
}

func remoteHostRect() rl.Rectangle     { return rl.NewRectangle(64, 178, 430, 44) }
func remotePortRect() rl.Rectangle     { return configControl(518, 178) }
func remotePasswordRect() rl.Rectangle { return rl.NewRectangle(747, 178, 360, 44) }

func (a *app) drawConnectionMode() {
	for index, option := range connectionModes {
		drawConfigButton(connectionModeRect(index), option.label, a.settings.connection() == option.mode, true, false)
	}
}

func (a *app) drawRemoteConfig() {
	drawConfigCard(configConnectionCard)
	drawConfigConnectionDivider()
	drawText("Servidor IC-RADIO por USB", 64, 110, 30, configText)
	a.drawConnectionMode()
	host, port := a.remoteTarget()
	switch a.radio.remoteEdit {
	case editRemoteHost:
		host = a.radio.input + "_"
	case editRemotePort:
		port = a.radio.input + "_"
	}
	drawText("SERVIDOR", 64, configFieldLabelY, 16, configMuted)
	drawText("PUERTO", 518, configFieldLabelY, 16, configMuted)
	drawText("CONTRASEÑA", 747, configFieldLabelY, 16, configMuted)
	drawConfigButton(remoteHostRect(), ellipsis(host, 39), a.radio.remoteEdit == editRemoteHost,
		a.radio.remote == nil && (a.radio.remoteEdit == 0 || a.radio.remoteEdit == editRemoteHost), false)
	drawConfigButton(remotePortRect(), port, a.radio.remoteEdit == editRemotePort,
		a.radio.remote == nil && (a.radio.remoteEdit == 0 || a.radio.remoteEdit == editRemotePort), false)
	password := "INTRODUCIR CONTRASEÑA"
	if a.radio.remoteEdit == editRemotePassword {
		password = strings.Repeat("*", min(20, utf8.RuneCountInString(a.radio.input))) + "_"
	} else if a.radio.remotePassword != "" {
		password = "********"
	}
	drawConfigButton(remotePasswordRect(), password, a.radio.remoteEdit == editRemotePassword,
		a.radio.remoteEdit == 0 || a.radio.remoteEdit == editRemotePassword, false)
	label := "CONECTAR"
	if a.radio.remote != nil {
		label = "DESCONECTAR"
	}
	drawConfigButton(configConnect, label, false, a.radio.remoteEdit == 0, a.radio.remote == nil)
	var devices remote.AudioDevices
	if a.radio.remote != nil {
		devices = a.radio.remote.AudioDevices()
	}
	if devices.RXInput == "" {
		devices.RXInput = "Sin datos"
	}
	if devices.TXOutput == "" {
		devices.TXOutput = "Sin datos"
	}
	drawText("RX  "+ellipsis(devices.RXInput, 44), 64, 249, 17, configText)
	drawText("TX  "+ellipsis(devices.TXOutput, 44), 518, 249, 17, configText)
	drawText(ellipsis(a.message, 100), 64, 276, 17, configMuted)
}
