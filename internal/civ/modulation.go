package civ

import (
	"bytes"
	"context"
	"fmt"
	"time"
)

type ModulationExchange func(context.Context, []byte) ([]byte, error)

type ModulationChange struct {
	Register             byte
	Label, Before, After string
	Value                string
}

// ModulationCommand limits this feature to Icom's documented MOD Input settings.
func ModulationCommand(cmd []byte, classicOnly bool) bool {
	if len(cmd) < 4 || !bytes.Equal(cmd[:3], []byte{0x1a, 5, 0}) {
		return false
	}
	switch cmd[3] {
	case 0x65, 0x81, 0x83:
		return (!classicOnly || cmd[3] == 0x65) && (len(cmd) == 4 || len(cmd) == 6 && cmd[4] == 1 && cmd[5] == 0x28)
	case 0x66, 0x67:
		return len(cmd) == 4 || len(cmd) == 5 && cmd[4] == 3
	case 0x84, 0x85:
		return !classicOnly && (len(cmd) == 4 || len(cmd) == 5 && (cmd[4] == 1 || cmd[4] == 5))
	}
	return false
}

func ReadModulation(ctx context.Context, exchange ModulationExchange, lan bool) ([]ModulationChange, error) {
	read := func(command []byte, size int) ([]byte, error) {
		for attempt := 0; attempt < 2 && ctx.Err() == nil; attempt++ {
			timeout, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
			reply, err := exchange(timeout, command)
			cancel()
			if err == nil && len(reply) == len(command)+size && bytes.HasPrefix(reply, command) {
				return reply[len(command):], nil
			}
			if bytes.Equal(reply, []byte{0xfa}) {
				break
			}
		}
		return nil, fmt.Errorf("la emisora no confirmó la lectura CI-V % X", command)
	}
	id, err := read([]byte{0x19, 0}, 1)
	if err != nil || lan && id[0] != 0xb6 || !lan && id[0] != 0x94 && id[0] != 0xb6 {
		return nil, fmt.Errorf("no se pudo identificar una IC-7300 compatible")
	}
	split, err := read([]byte{0x0f}, 1)
	if err != nil || split[0] > 1 {
		return nil, fmt.Errorf("no se pudo confirmar el VFO de transmisión")
	}
	mode, err := read([]byte{0x26, split[0]}, 3)
	if err != nil || mode[1] > 1 {
		return nil, fmt.Errorf("no se pudo leer el modo DATA del VFO de transmisión")
	}
	if mode[0] > 2 && mode[0] != 5 {
		return nil, nil
	}
	source, level, target, input := byte(0x66), byte(0x65), byte(3), "USB"
	names := []string{"MIC", "ACC", "MIC + ACC", "USB", "MIC + USB"}
	if id[0] == 0xb6 {
		source, level, target = 0x84, 0x81, 1
		names = []string{"MIC", "USB", "ACC", "MIC + USB", "MIC + ACC", "LAN"}
	}
	if lan {
		level, target, input = 0x83, 5, "LAN"
	}
	sourceLabel := "DATA OFF MOD"
	if mode[1] == 1 {
		source++
		sourceLabel = "DATA MOD"
	}
	var changes []ModulationChange
	current, sourceErr := read(modulationRead(source), 1)
	if sourceErr == nil && int(current[0]) >= len(names) {
		sourceErr = fmt.Errorf("valor desconocido de %s", sourceLabel)
	}
	levelLabel := input + " MOD Level"
	amount, levelErr := read(modulationRead(level), 2)
	if levelErr == nil && (amount[0] > 2 || amount[1]>>4 > 9 || amount[1]&15 > 9 ||
		int(amount[0])*100+int(amount[1]>>4)*10+int(amount[1]&15) > 255) {
		levelErr = fmt.Errorf("valor desconocido de %s", levelLabel)
	}
	if sourceErr == nil && current[0] != target && (lan || names[current[0]] != "MIC + USB") {
		changes = append(changes, ModulationChange{source, sourceLabel, names[current[0]], input, string([]byte{target})})
	}
	if levelErr == nil && amount[0] == 0 && amount[1] == 0 {
		changes = append(changes, ModulationChange{level, levelLabel, "0 %", "50 %", "\x01\x28"})
	}
	if sourceErr != nil || levelErr != nil {
		return changes, fmt.Errorf("revisa %s y %s en el menú MOD Input de la emisora", sourceLabel, levelLabel)
	}
	return changes, nil
}

func modulationRead(register byte) []byte { return []byte{0x1a, 5, 0, register} }

func ApplyModulation(ctx context.Context, exchange ModulationExchange, lan bool, proposed []ModulationChange) error {
	current, err := ReadModulation(ctx, exchange, lan)
	if err != nil {
		return err
	}
	if len(current) != len(proposed) {
		return fmt.Errorf("los ajustes cambiaron desde la comprobación")
	}
	for i, change := range current {
		if change != proposed[i] {
			return fmt.Errorf("los ajustes cambiaron desde la comprobación")
		}
	}
	for _, change := range proposed {
		command := append(modulationRead(change.Register), change.Value...)
		timeout, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, _ = exchange(timeout, command)
		cancel()
		timeout, cancel = context.WithTimeout(ctx, 2*time.Second)
		reply, err := exchange(timeout, modulationRead(change.Register))
		cancel()
		if err != nil || !bytes.Equal(reply, command) {
			return fmt.Errorf("no se confirmó %s. Revisa los valores en la emisora", change.Label)
		}
	}
	return nil
}
