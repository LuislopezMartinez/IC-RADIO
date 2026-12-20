package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/ptt"
)

func verifyStartupUSBSend(ctx context.Context, radio *civ.Session, port, iface string, line ptt.Line, input *bufio.Scanner) (bool, error) {
	fmt.Println("Comprobando USB SEND antes de abrir el servicio.")
	wait, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		state := radio.Snapshot()
		if !state.FrequencyAt.IsZero() && state.Error == "" && state.TXKnown && !state.TX && !state.PowerPending && !state.PoweredOff {
			break
		}
		select {
		case <-wait.Done():
			fmt.Println("USB SEND pendiente. La emisora debe responder en RX para habilitar el PTT remoto.")
			return false, nil
		case <-tick.C:
		}
	}
	read := func() (string, error) {
		readCtx, stop := context.WithTimeout(ctx, time.Second)
		defer stop()
		return checkUSBSend(readCtx, radio.Exchange, port, iface, line)
	}
	setting, err := read()
	if err != nil {
		fmt.Printf("PTT remoto deshabilitado. %v.\n", err)
		var mismatch *usbSendMismatch
		if ctx.Err() != nil || line != ptt.DTR || input == nil || !errors.As(err, &mismatch) ||
			!confirmUSBSend(ctx, input, os.Stdout, mismatch.expected) {
			return false, nil
		}
		writeCtx, stop := context.WithTimeout(ctx, time.Second)
		writeErr := setUSBSend(writeCtx, radio.Exchange, mismatch)
		stop()
		if writeErr != nil {
			fmt.Printf("No se pudo confirmar la escritura USB SEND: %v.\n", writeErr)
		}
		setting, err = read()
		if err != nil {
			return false, fmt.Errorf("no se pudo verificar el cambio a %s: %w", mismatch.expected, err)
		}
	}
	fmt.Printf("USB SEND verificado en %s (%s). PTT remoto habilitado.\n", setting, port)
	return true, nil
}

type usbSendMismatch struct {
	port, current, expected string
	write                   []byte
}

func (m *usbSendMismatch) Error() string {
	return fmt.Sprintf("USB SEND está en %s. Para %s, selecciona %s en la emisora", m.current, m.port, m.expected)
}

func confirmUSBSend(ctx context.Context, input *bufio.Scanner, out io.Writer, setting string) bool {
	fmt.Fprintf(out, "¿Configurar USB SEND en %s? [S/n] ", setting)
	answer := make(chan bool, 1)
	go func() {
		for input.Scan() {
			switch strings.ToLower(strings.TrimSpace(input.Text())) {
			case "", "s", "sí", "si":
				answer <- true
				return
			case "n", "no":
				answer <- false
				return
			default:
				fmt.Fprint(out, "Pulsa Enter para confirmar o escribe n para cancelar [S/n] ")
			}
		}
		answer <- false
	}()
	select {
	case <-ctx.Done():
		return false
	case yes := <-answer:
		return yes
	}
}

func setUSBSend(ctx context.Context, exchange civ.ModulationExchange, mismatch *usbSendMismatch) error {
	reply, err := exchange(ctx, mismatch.write)
	if err != nil {
		return err
	}
	if !bytes.Equal(reply, []byte{0xfb}) {
		return fmt.Errorf("la emisora rechazó el cambio de USB SEND")
	}
	return nil
}

func usbInterface(port string, ports []ptt.Port) string {
	for _, entry := range ports {
		if !strings.EqualFold(entry.Name, port) {
			continue
		}
		description := strings.ToUpper(entry.Description)
		switch {
		case strings.Contains(description, "SERIAL PORT A"):
			return "A"
		case strings.Contains(description, "SERIAL PORT B"):
			return "B"
		}
	}
	return ""
}

func checkUSBSend(ctx context.Context, exchange civ.ModulationExchange, port, iface string, line ptt.Line) (string, error) {
	id, err := exchange(ctx, []byte{0x19, 0})
	if err != nil || len(id) != 3 || id[0] != 0x19 || id[1] != 0 {
		return "", fmt.Errorf("no se pudo identificar la emisora por CI-V")
	}
	var register, expected byte
	var options []string
	switch id[2] {
	case 0x94:
		register = 0x78
		options = []string{"OFF", "DTR", "RTS"}
		expected = 1
	case 0xb6:
		register = 0x96
		options = []string{"OFF", "USB (A) DTR", "USB (A) RTS", "USB (B) DTR", "USB (B) RTS"}
		switch iface {
		case "A":
			expected = 1
		case "B":
			expected = 3
		default:
			return "", fmt.Errorf("Windows no identificó %s como puerto USB A o B de la MK2", port)
		}
	default:
		return "", fmt.Errorf("no hay una comprobación USB SEND compatible con el modelo CI-V %02Xh", id[2])
	}
	if line == ptt.RTS {
		expected++
	}
	command := []byte{0x1a, 5, 0, register}
	reply, err := exchange(ctx, command)
	if err != nil || len(reply) != len(command)+1 || !bytes.HasPrefix(reply, command) || int(reply[4]) >= len(options) {
		return "", fmt.Errorf("no se pudo leer USB SEND de la emisora por CI-V")
	}
	if reply[4] != expected {
		return "", &usbSendMismatch{port, options[reply[4]], options[expected], append(command, expected)}
	}
	return options[expected], nil
}
