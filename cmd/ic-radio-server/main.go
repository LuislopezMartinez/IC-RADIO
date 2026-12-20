package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
	"github.com/LuislopezMartinez/IC-RADIO/internal/ptt"
	"github.com/LuislopezMartinez/IC-RADIO/internal/remote"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg := loadConfiguration()
	savedCOM := cfg.COM
	flag.StringVar(&cfg.COM, "com", cfg.COM, "Puerto USB CI-V de la emisora")
	flag.StringVar(&cfg.CIV, "civ", cfg.CIV, "Dirección CI-V hexadecimal, sin el sufijo h")
	flag.StringVar(&cfg.Port, "puerto", cfg.Port, "Puerto de control Icom UDP (TCP con -legacy-http)")
	legacy := flag.Bool("legacy-http", false, "Usar el protocolo Remote-USB anterior por HTTP")
	username := flag.String("usuario", "ic-radio", "Usuario para Remote-IP")
	rxName := flag.String("rx-audio", "", "Nombre exacto de la entrada USB de audio de la emisora (detección automática por defecto)")
	txName := flag.String("tx-audio", "", "Nombre exacto de la salida USB de audio de la emisora (detección automática por defecto)")
	pttLine := flag.String("ptt-line", string(ptt.DTR), "Línea USB SEND de la emisora (DTR por defecto; RTS opcional)")
	flag.Parse()
	line := ptt.Line(strings.ToUpper(*pttLine))
	if line != ptt.RTS && line != ptt.DTR {
		return errors.New("la línea PTT debe ser RTS o DTR")
	}

	fmt.Println("Bienvenido al servidor de IC-RADIO")
	fmt.Println("Software libre creado por EA3IWW.")
	fmt.Println()
	interactive := len(os.Args) == 1
	input := bufio.NewScanner(os.Stdin)
	if interactive {
		var err error
		cfg, err = promptConfiguration(input, os.Stdout, ptt.Ports(), cfg)
		if err != nil {
			return err
		}
	}
	if interactive || passwordCheck(cfg.Password) == nil {
		var err error
		cfg.Password, err = promptPassword(input, os.Stdout, cfg.Password, !*legacy)
		if err != nil {
			return err
		}
	}
	if cfg.COM == "" {
		return errors.New("indica el puerto USB de la emisora con -com COMx")
	}
	if !validCIV(cfg.CIV) {
		return errors.New("la dirección CI-V debe estar entre 01 y DF")
	}
	if !validPort(cfg.Port) {
		return errors.New("el puerto debe estar entre 1 y 65535")
	}
	civAddress, _ := strconv.ParseUint(cfg.CIV, 16, 8)
	portNumber, _ := strconv.ParseUint(cfg.Port, 10, 16)
	if !*legacy && (portNumber > 65533 || !icomlan.ValidCredential(*username)) {
		return errors.New("Remote-IP necesita un puerto de control hasta 65533 y un usuario ASCII de 1 a 16 caracteres")
	}
	cfg.CIV, cfg.Port = fmt.Sprintf("%02X", civAddress), strconv.FormatUint(portNumber, 10)
	if !strings.EqualFold(cfg.COM, savedCOM) {
		cfg.RXAudioID, cfg.TXAudioID = "", ""
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	var selectionInput *bufio.Scanner
	if info, err := os.Stdin.Stat(); interactive || err == nil && info.Mode()&os.ModeCharDevice != 0 {
		selectionInput = input
	}
	reconnecting := false
	for {
		err := serveRadio(ctx, &cfg, byte(civAddress), line, *rxName, *txName, selectionInput, interactive, *legacy, *username)
		if ctx.Err() != nil {
			return nil
		}
		if !errors.Is(err, errRadioLink) && !(reconnecting && errors.Is(err, errOpenRadio)) {
			return err
		}
		reconnecting = true
		log.Printf("%v. Reintentando %s en 2 segundos.", err, cfg.COM)
		selectionInput, interactive = nil, false
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

var (
	errRadioLink = errors.New("enlace CI-V interrumpido")
	errOpenRadio = errors.New("no se pudo abrir la emisora")
)

func serveRadio(parent context.Context, cfg *configuration, civAddress byte, line ptt.Line,
	rxName, txName string, selectionInput *bufio.Scanner, interactive, legacy bool, username string) error {
	var controller ptt.Controller
	if err := controller.Connect(cfg.COM, line); err != nil {
		return fmt.Errorf("%w: %v", errOpenRadio, err)
	}
	defer controller.Close()
	radio, err := controller.StartCIV(civAddress)
	if err != nil {
		return fmt.Errorf("%w: %v", errOpenRadio, err)
	}
	if !legacy {
		radio.EnableBridgePolling()
	}
	iface := usbInterface(cfg.COM, ptt.Ports())
	verified, err := verifyStartupUSBSend(parent, radio, cfg.COM, iface, line, selectionInput)
	if err != nil {
		return err
	}
	var pttVerified atomic.Bool
	pttVerified.Store(verified)
	if err := parent.Err(); err != nil {
		return err
	}
	var audioHandler http.Handler
	audio := &remote.RXAudio{}
	audioDevice, rxID, stopAudio, audioErr := startRXCapture(audio, audioChoice{
		label: "Radio RX input", name: rxName, savedID: cfg.RXAudioID, input: selectionInput, output: os.Stdout,
	})
	if audioErr == nil {
		cfg.RXAudioID = rxID
		defer stopAudio()
		audioHandler = audio
	}
	var tx *remote.TXAudio
	var pttFault atomic.Bool
	var sweepHandler http.Handler
	txDevice, txID, txErr := findTXPlayback(audioChoice{
		label: "Radio TX output", name: txName, savedID: cfg.TXAudioID, input: selectionInput, output: os.Stdout,
	})
	if txErr == nil {
		var playback *audioio.PlaybackMonitor
		playback, txErr = audioio.NewPlaybackMonitor()
		if txErr == nil {
			cfg.TXAudioID = txID
			defer playback.Close()
			var releasedAt time.Time
			tx = &remote.TXAudio{
				Ready: func() bool {
					state := radio.Snapshot()
					return pttVerified.Load() && state.Error == "" && !state.PowerPending && !state.PoweredOff && state.Tuner != 2 &&
						state.TXKnown && !state.TX && state.TXAt.After(releasedAt) && time.Since(state.TXAt) < time.Second
				},
				Keyed: func() bool {
					state := radio.Snapshot()
					return state.Error == "" && state.TXKnown && state.TX && time.Since(state.TXAt) < time.Second
				},
				Key: func(on bool) error {
					if !on {
						releasedAt = time.Now()
					}
					radio.ConfirmRemotePTT(on)
					return controller.SetTX(on)
				},
				ReleaseFailed: func(err error) {
					pttFault.Store(true)
					log.Printf("No se pudo liberar el PTT: %v. Cerrando COM; comprueba RX en la emisora.", err)
					controller.Close()
				},
				StartPlayback: func() error { return playback.StartByID(txID) },
				StopPlayback:  playback.Stop,
				Write:         playback.Write,
			}
			defer tx.Close()
			sweepHandler = tx.SweepHandler(radio, &controller)
		}
	}
	audioDevices := remote.AudioDevices{RXInput: audioDevice}
	if tx != nil {
		audioDevices.TXOutput = txDevice
	}
	var lastActivity atomic.Int64
	onActivity := func() { lastActivity.Store(time.Now().UnixMilli()) }
	var listener net.Listener
	var bridge *icomlan.Server
	if legacy {
		listener, err = net.Listen("tcp4", net.JoinHostPort("", cfg.Port))
		if err != nil {
			return err
		}
		defer listener.Close()
	} else {
		var rx <-chan []byte
		if audioErr == nil {
			var unsubscribe func()
			rx, unsubscribe = audio.Subscribe()
			defer unsubscribe()
		}
		var bridgeTX *icomlan.BridgeTX
		var bridgeSweep func(context.Context, swr.Request, func(swr.Report)) error
		if tx != nil {
			bridgeTX = &icomlan.BridgeTX{Ready: tx.Ready, Keyed: tx.Keyed, Key: tx.Key,
				Start: tx.StartPlayback, Stop: tx.StopPlayback, Write: tx.Write, ReleaseFailed: tx.ReleaseFailed}
			bridgeSweep = func(ctx context.Context, request swr.Request, report func(swr.Report)) error {
				return tx.RunSweep(ctx, radio, &controller, request, report)
			}
		}
		port, _ := strconv.ParseUint(cfg.Port, 10, 16)
		bridge, err = icomlan.Listen(icomlan.ServerConfig{Port: uint16(port), Username: username,
			Authenticate: passwordCheck(cfg.Password), Radio: radio, RX: rx, TX: bridgeTX, Activity: onActivity, Sweep: bridgeSweep})
		if err != nil {
			return err
		}
		defer bridge.Close()
	}
	server := &http.Server{
		Handler: remote.Handler(radio, passwordCheck(cfg.Password), onActivity, audioHandler, tx, sweepHandler, audioDevices), ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout: 2 * time.Second, WriteTimeout: 2 * time.Second, IdleTimeout: 5 * time.Second,
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	useColor, restoreColor := consoleColor()
	defer restoreColor()
	showLinkHeading("1. Servidor ↔ emisora (USB)", useColor)
	fmt.Printf("  Puerto serie             %s\n", cfg.COM)
	fmt.Printf("  CI-V de la emisora      %sh\n", cfg.CIV)
	fmt.Printf("  Línea de PTT USB        %s\n", line)
	if audioErr != nil {
		fmt.Printf("  Audio RX                No disponible (%v)\n", audioErr)
	} else {
		fmt.Printf("  Audio RX                %s\n", audioDevice)
	}
	if txErr != nil {
		fmt.Printf("  Audio TX                No disponible (%v)\n", txErr)
	} else {
		fmt.Printf("  Audio TX                %s\n", txDevice)
	}
	showClientLink(cfg.Port, username, legacy, useColor)
	if interactive {
		mode := "Remote-IP"
		if legacy {
			mode = "Remote-USB"
		}
		fmt.Printf("En IC-RADIO, abre CFG y selecciona %s.\n", mode)
		fmt.Println("Introduce los datos mostrados y conecta desde la cabecera.")
		fmt.Println("Deja esta ventana abierta. Para detener el servidor, pulsa Ctrl+C aquí.")
	}
	fmt.Println("\nEstado del cliente — esperando conexión.")
	checkedPTT := make(chan struct{})
	go func() {
		defer close(checkedPTT)
		if tx == nil || pttVerified.Load() {
			return
		}
		tick := time.NewTicker(2 * time.Second)
		defer tick.Stop()
		var lastError string
		for {
			state := radio.Snapshot()
			if !state.FrequencyAt.IsZero() && state.Error == "" && !state.PowerPending && !state.PoweredOff && !state.TX {
				checkCtx, stopCheck := context.WithTimeout(ctx, time.Second)
				setting, err := checkUSBSend(checkCtx, radio.Exchange, cfg.COM, iface, line)
				stopCheck()
				if err == nil {
					pttVerified.Store(true)
					fmt.Printf("USB SEND verificado en %s (%s). PTT remoto habilitado.\n", setting, cfg.COM)
					return
				}
				if ctx.Err() == nil && err.Error() != lastError {
					lastError = err.Error()
					fmt.Printf("PTT remoto deshabilitado. %s.\n", lastError)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	watching := make(chan struct{})
	go func() {
		defer close(watching)
		watchClient(ctx, &lastActivity)
	}()
	saved := make(chan struct{})
	go func() {
		defer close(saved)
		tick := time.NewTicker(250 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				state := radio.Snapshot()
				if state.FrequencyAt.IsZero() || state.Error != "" {
					continue
				}
				if err := saveConfiguration(*cfg); err != nil {
					log.Printf("No se pudo guardar la configuración: %v", err)
				} else {
					fmt.Println("Emisora detectada. Configuración guardada.")
				}
				return
			}
		}
	}()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		select {
		case <-ctx.Done():
		case <-radio.Done():
			if legacy && pttFault.Load() {
				// Keep HTTP alive so the client can receive the release error.
				<-ctx.Done()
			}
		}
		cancel()
		_ = server.Close()
	}()
	if legacy {
		err = server.Serve(listener)
	} else {
		err = bridge.Serve(ctx)
	}
	cancel()
	<-stopped
	<-saved
	<-watching
	<-checkedPTT
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	if parent.Err() == nil && radio.Snapshot().Error != "" {
		return fmt.Errorf("%w: %s", errRadioLink, radio.Snapshot().Error)
	}
	return nil
}

func showClientLink(port, username string, legacy, useColor bool) {
	if legacy {
		showLinkHeading("2. Cliente IC-RADIO ↔ servidor (Remote-USB)", useColor)
		fmt.Printf("  Puerto TCP (HTTP)       %s\n", port)
	} else {
		showLinkHeading("2. Cliente IC-RADIO ↔ servidor (Remote-IP)", useColor)
		controlPort, _ := strconv.Atoi(port)
		fmt.Printf("  CI-V virtual en CFG     %02Xh (dirección que escucha el servidor)\n", icomlan.DefaultCIV)
		fmt.Printf("  Puerto UDP en CFG       %d (control)\n", controlPort)
		fmt.Printf("  Otros puertos UDP       %d (CI-V), %d (audio)\n", controlPort+1, controlPort+2)
		fmt.Printf("  Usuario en CFG          %s\n", username)
	}
	fmt.Println("  Contraseña en CFG       La configurada en el servidor")
	fmt.Println("  IP desde este PC        127.0.0.1")
	if addresses, err := net.InterfaceAddrs(); err == nil {
		for _, address := range addresses {
			ip, _, err := net.ParseCIDR(address.String())
			if err == nil && ip.To4() != nil && (ip.IsPrivate() || ip.IsLinkLocalUnicast()) {
				fmt.Printf("  IP desde la red local   %s\n", ip)
			}
		}
	}
	fmt.Println()
}

func showLinkHeading(heading string, useColor bool) {
	fmt.Println()
	if useColor {
		fmt.Printf("\x1b[96m%s\x1b[0m\n", heading)
		return
	}
	fmt.Println(heading)
}

func watchClient(ctx context.Context, lastActivity *atomic.Int64) {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	connected := false
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			active := now.UnixMilli()-lastActivity.Load() < 2000
			if active == connected {
				continue
			}
			connected = active
			if connected {
				fmt.Println("Estado del cliente — conectado.")
			} else {
				fmt.Println("Estado del cliente — desconectado. Esperando conexión.")
			}
		}
	}
}
