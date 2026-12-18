package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	editRemoteIPHost = iota + 10
	editRemoteIPPort
	editRemoteIPUser
	editRemoteIPPassword
	editRemoteIPAddress
)

var remoteIPFields = [...]struct {
	edit  int
	label string
	rect  rl.Rectangle
	limit int
}{
	{editRemoteIPHost, "DIRECCIÓN IP O NOMBRE", rl.NewRectangle(64, 178, 350, 44), 253},
	{editRemoteIPPort, "PUERTO UDP", rl.NewRectangle(438, 178, 142, 44), 5},
	{editRemoteIPUser, "USUARIO DE RED", rl.NewRectangle(604, 178, 235, 44), 16},
	{editRemoteIPPassword, "CONTRASEÑA DE RED", rl.NewRectangle(863, 178, 350, 44), 16},
	{editRemoteIPAddress, "DIRECCIÓN CI-V", rl.NewRectangle(1237, 178, 293, 44), 2},
}

func (a *app) remoteIPState() icomlan.State {
	if a.radio.remoteIP == nil {
		return icomlan.State{}
	}
	return a.radio.remoteIP.Snapshot()
}

func (a *app) remoteIPField(edit int) string {
	switch edit {
	case editRemoteIPHost:
		return a.settings.IcomLANHost
	case editRemoteIPPort:
		if a.settings.IcomLANPort != "" {
			return a.settings.IcomLANPort
		}
		return strconv.Itoa(icomlan.DefaultPort)
	case editRemoteIPUser:
		return a.settings.IcomLANUser
	case editRemoteIPAddress:
		if a.settings.IcomLANAddress != "" {
			return a.settings.IcomLANAddress
		}
		return fmt.Sprintf("%02X", icomlan.DefaultCIV)
	}
	return ""
}

func (a *app) remoteIPSecretScope() string {
	return "IC-RADIO Remote-IP\x00" + strings.ToLower(a.settings.IcomLANHost) + "\x00" +
		a.remoteIPField(editRemoteIPPort) + "\x00" + a.settings.IcomLANUser
}

func (a *app) loadRemoteIPPassword() {
	a.radio.remoteIPPassword = ""
	password, err := unprotectRemoteIPPassword(a.settings.IcomLANSecret, a.remoteIPSecretScope())
	if err == nil && icomlan.ValidCredential(password) {
		a.radio.remoteIPPassword = password
	}
}

func (a *app) rememberRemoteIPPassword() {
	r := &a.radio
	if !r.remoteIPRemember || !a.remoteIPState().Ready {
		return
	}
	r.remoteIPRemember = false
	secret, err := protectRemoteIPPassword(r.remoteIPPassword, a.remoteIPSecretScope())
	if err == nil {
		a.settings.IcomLANSecret = secret
		a.save()
	}
}

func (a *app) connectRemoteIP() bool {
	r := &a.radio
	if r.remoteIP != nil {
		a.stopRemoteAudio()
		r.remoteIP.Close()
		r.remoteIP = nil
		r.session = nil
	}
	host := a.remoteIPField(editRemoteIPHost)
	if !validRemoteHost(host) {
		a.message = "Introduce la dirección de la emisora o del servidor"
		r.page, r.remoteEdit, r.input = pageConfig, editRemoteIPHost, host
		return false
	}
	port, portErr := strconv.ParseUint(a.remoteIPField(editRemoteIPPort), 10, 16)
	address, addressErr := strconv.ParseUint(a.remoteIPField(editRemoteIPAddress), 16, 8)
	if portErr != nil || port == 0 || addressErr != nil || address == 0 || address >= 0xe0 {
		a.message = "Revisa el puerto UDP y la dirección CI-V en CFG"
		r.page = pageConfig
		return false
	}
	if !icomlan.ValidCredential(a.settings.IcomLANUser) {
		a.message = "Introduce el usuario de red de la emisora o del servidor"
		r.page, r.remoteEdit, r.input = pageConfig, editRemoteIPUser, a.settings.IcomLANUser
		return false
	}
	if !icomlan.ValidCredential(r.remoteIPPassword) {
		a.message = "Introduce la contraseña de red de la emisora o del servidor"
		r.page, r.remoteEdit, r.input = pageConfig, editRemoteIPPassword, ""
		return false
	}
	r.remoteIP = icomlan.Connect(icomlan.Config{
		Host: host, Port: uint16(port), Address: byte(address),
		Username: a.settings.IcomLANUser, Password: r.remoteIPPassword,
		WakeOnConnect: true,
	})
	r.session = r.remoteIP.Operation()
	r.requestInitialVFO()
	r.remoteIPRemember = true
	a.startRemoteAudio()
	a.message = ""
	return true
}

func (a *app) toggleRemoteIPConnection() {
	ip := a.remoteIPState()
	switch {
	case ip.PowerPending:
		return
	case ip.Connecting:
		a.disconnectRadio()
	case ip.Ready && ip.USBBridge && !ip.BridgePower:
		a.disconnectRadio()
	case ip.Ready:
		if a.radio.remoteIP.RequestStandby() {
			a.message = ""
		}
	default:
		a.connectRemoteIP()
	}
}

func (a *app) updateRemoteIPConfig(mouse rl.Vector2) {
	r := &a.radio
	if r.remoteEdit != 0 {
		for _, field := range remoteIPFields {
			if field.edit != r.remoteEdit {
				continue
			}
			for key := rl.GetCharPressed(); key > 0; key = rl.GetCharPressed() {
				if key >= 32 && key <= 126 && len(r.input) < field.limit {
					r.input += string(rune(key))
				}
			}
			if rl.IsKeyPressed(rl.KeyBackspace) && len(r.input) > 0 {
				r.input = r.input[:len(r.input)-1]
			}
			if rl.IsKeyPressed(rl.KeyEnter) || rl.IsKeyPressed(rl.KeyKpEnter) {
				a.saveRemoteIPField()
			}
			return
		}
	}
	ip := a.remoteIPState()
	if ip.Ready || ip.Connecting || ip.PowerPending {
		return
	}
	for _, field := range remoteIPFields {
		if clicked(mouse, field.rect) {
			if r.remoteIP != nil {
				a.stopRemoteAudio()
				r.remoteIP.Close()
				r.remoteIP = nil
				r.session = nil
			}
			a.message = ""
			r.remoteEdit, r.input = field.edit, a.remoteIPField(field.edit)
			return
		}
	}
}

func (a *app) saveRemoteIPField() {
	r := &a.radio
	value := r.input
	scope := a.remoteIPSecretScope()
	switch r.remoteEdit {
	case editRemoteIPHost:
		value = strings.TrimSpace(value)
		if !validRemoteHost(value) {
			a.message = "Introduce una dirección IP o un nombre de red"
			return
		}
		a.settings.IcomLANHost = value
	case editRemoteIPPort:
		port, err := strconv.ParseUint(value, 10, 16)
		if err != nil || port == 0 {
			a.message = "El puerto debe estar entre 1 y 65535"
			return
		}
		a.settings.IcomLANPort = strconv.FormatUint(port, 10)
	case editRemoteIPUser, editRemoteIPPassword:
		if !icomlan.ValidCredential(value) {
			a.message = "Introduce entre 1 y 16 caracteres del usuario o contraseña de la emisora"
			return
		}
		if r.remoteEdit == editRemoteIPUser {
			a.settings.IcomLANUser = value
		} else {
			r.remoteIPPassword = value
		}
	case editRemoteIPAddress:
		address, err := strconv.ParseUint(value, 16, 8)
		if err != nil || address == 0 || address >= 0xe0 {
			a.message = "Dirección CI-V fuera de rango (01–DF)"
			return
		}
		a.settings.IcomLANAddress = fmt.Sprintf("%02X", address)
	}
	if scope != a.remoteIPSecretScope() {
		a.loadRemoteIPPassword()
	}
	r.remoteEdit, r.input, a.message = 0, "", ""
	a.save()
}

func (a *app) drawRemoteIPConfig() {
	drawConfigCard(configConnectionCard)
	drawConfigConnectionDivider()
	a.drawConnectionMode()
	r, ip := &a.radio, a.remoteIPState()
	title := "Emisora o servidor por red"
	if ip.USBBridge {
		title = "IC-7300 USB a través del servidor"
	}
	drawText(title, 64, 110, 30, configText)
	for _, field := range remoteIPFields {
		drawText(field.label, int32(field.rect.X), configFieldLabelY, 16, configMuted)
		value, editing := a.remoteIPField(field.edit), r.remoteEdit == field.edit
		if editing {
			value = r.input
		}
		if field.edit == editRemoteIPPassword {
			switch {
			case editing:
				value = strings.Repeat("*", len(value))
			case r.remoteIPPassword != "":
				value = "********"
			default:
				value = "Introducir contraseña"
			}
		}
		if editing {
			value += "_"
		}
		drawConfigButton(field.rect, ellipsis(value, 31), editing,
			!ip.Connecting && !ip.Ready && (r.remoteEdit == 0 || editing), false)
	}
	drawText("Conexión desde la cabecera", 1250, 244, 15, configMuted)
	status, tint := "REMOTE-IP DESCONECTADO", configMuted
	switch {
	case ip.PowerPending:
		status, tint = "SOLICITANDO STANDBY", color.amber
	case ip.Connecting:
		status, tint = "CONECTANDO", color.amber
	case ip.Ready:
		status, tint = "MK2 CONECTADA", configAccent
		if ip.USBBridge {
			status = "PUENTE USB CONECTADO"
		}
	case ip.Standby:
		status, tint = "STANDBY ACEPTADO", configMuted
	case ip.Message != "":
		status, tint = "ERROR DE CONEXIÓN", color.red
	}
	drawConfigStatus(64, 244, status, tint)
	drawText(ellipsis(a.remoteIPMessage(ip), 100), 64, 273, 17, configMuted)
}

func parseFrequencyInput(input string) (int64, error) {
	value := strings.ReplaceAll(input, ",", ".")
	if strings.Count(value, ".") == 2 {
		value = strings.ReplaceAll(value, ".", "")
	}
	hz, err := strconv.ParseFloat(value, 64)
	if strings.Contains(value, ".") {
		hz *= 1000000
	}
	return int64(math.Round(hz)), err
}

func (a *app) remoteIPMessage(state icomlan.State) string {
	switch {
	case state.PowerPending:
		return "Esperando confirmación de standby…"
	case state.Standby:
		return "Orden de standby aceptada por la MK2"
	case a.message != "":
		return a.message
	case state.Message != "":
		return state.Message
	case state.Connecting:
		return "Conectando y leyendo frecuencia por CI-V…"
	case state.Tuning:
		return "Esperando confirmación de la frecuencia…"
	case state.ChangingMode:
		return "Esperando confirmación del modo…"
	case state.Ready && state.USBBridge:
		return "Conectado a la IC-7300 por el servidor USB"
	case state.Ready:
		return "Conectado directamente a la emisora"
	default:
		return "Configura la IP y el usuario de red de la emisora o del servidor"
	}
}
