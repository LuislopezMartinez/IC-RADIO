package civ

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const (
	BackupMemories = iota
	BackupModulation
	BackupFilters
	BackupReceiver
	BackupCategories
)

const (
	backupMemory = iota
	backupPercent
	backupSource
	backupPassband
	backupTone
	backupSwitch
)

type backupItem struct {
	category, kind int
	label, command string
}

var backupCommon = []backupItem{
	{BackupFilters, backupPassband, "SSB · HPF / LPF RX", "\x1a\x05\x00\x01"},
	{BackupFilters, backupPassband, "AM · HPF / LPF RX", "\x1a\x05\x00\x04"},
	{BackupFilters, backupPassband, "FM · HPF / LPF RX", "\x1a\x05\x00\x07"},
	{BackupFilters, backupPassband, "CW · HPF / LPF RX", "\x1a\x05\x00\x10"},
	{BackupFilters, backupPassband, "RTTY · HPF / LPF RX", "\x1a\x05\x00\x11"},
	{BackupFilters, backupTone, "SSB · Graves RX", "\x1a\x05\x00\x02"},
	{BackupFilters, backupTone, "SSB · Agudos RX", "\x1a\x05\x00\x03"},
	{BackupFilters, backupTone, "AM · Graves RX", "\x1a\x05\x00\x05"},
	{BackupFilters, backupTone, "AM · Agudos RX", "\x1a\x05\x00\x06"},
	{BackupFilters, backupTone, "FM · Graves RX", "\x1a\x05\x00\x08"},
	{BackupFilters, backupTone, "FM · Agudos RX", "\x1a\x05\x00\x09"},
	{BackupFilters, backupTone, "SSB · Graves TX", "\x1a\x05\x00\x12"},
	{BackupFilters, backupTone, "SSB · Agudos TX", "\x1a\x05\x00\x13"},
	{BackupReceiver, backupPercent, "Ganancia RF", "\x14\x02"},
	{BackupReceiver, backupPercent, "Squelch", "\x14\x03"},
	{BackupReceiver, backupPercent, "Nivel NB", "\x14\x07"},
	{BackupReceiver, backupPercent, "Nivel NR", "\x14\x06"},
	{BackupReceiver, backupSwitch, "Noise Blanker", "\x16\x22"},
	{BackupReceiver, backupSwitch, "Noise Reduction", "\x16\x40"},
	{BackupReceiver, backupSwitch, "Auto Notch", "\x16\x41"},
}

var backupClassic = []backupItem{
	{BackupFilters, backupTone, "AM · Graves TX", "\x1a\x05\x00\x17"},
	{BackupFilters, backupTone, "AM · Agudos TX", "\x1a\x05\x00\x18"},
	{BackupFilters, backupTone, "FM · Graves TX", "\x1a\x05\x00\x19"},
	{BackupFilters, backupTone, "FM · Agudos TX", "\x1a\x05\x00\x20"},
	{BackupModulation, backupPercent, "ACC MOD Level", "\x1a\x05\x00\x64"},
	{BackupModulation, backupPercent, "USB MOD Level", "\x1a\x05\x00\x65"},
	{BackupModulation, backupSource, "DATA OFF MOD", "\x1a\x05\x00\x66"},
	{BackupModulation, backupSource, "DATA MOD", "\x1a\x05\x00\x67"},
}

var backupMK2 = []backupItem{
	{BackupFilters, backupTone, "AM · Graves TX", "\x1a\x05\x00\x18"},
	{BackupFilters, backupTone, "AM · Agudos TX", "\x1a\x05\x00\x19"},
	{BackupFilters, backupTone, "FM · Graves TX", "\x1a\x05\x00\x20"},
	{BackupFilters, backupTone, "FM · Agudos TX", "\x1a\x05\x00\x21"},
	{BackupModulation, backupPercent, "USB MOD Level", "\x1a\x05\x00\x81"},
	{BackupModulation, backupPercent, "ACC MOD Level", "\x1a\x05\x00\x82"},
	{BackupModulation, backupPercent, "LAN MOD Level", "\x1a\x05\x00\x83"},
	{BackupModulation, backupSource, "DATA OFF MOD", "\x1a\x05\x00\x84"},
	{BackupModulation, backupSource, "DATA MOD", "\x1a\x05\x00\x85"},
}

type BackupEntry struct{ Command, Value string }

type RadioBackup struct {
	Format  int
	Model   byte
	At      time.Time
	Entries []BackupEntry
}

type BackupChange struct {
	Category             int
	Label, Before, After string
	item                 backupItem
	previous, next       string
}

type BackupDifference struct{ Label, Before, After string }

func (c BackupChange) Differences() []BackupDifference {
	before, after := []byte(c.previous), []byte(c.next)
	if c.item.kind != backupMemory || len(before) == 1 || len(after) == 1 {
		return []BackupDifference{{c.Label, c.Before, c.After}}
	}
	fields := []struct {
		label    string
		from, to int
		describe func([]byte) string
	}{
		{"Nombre", 29, len(before), func(v []byte) string { return strings.TrimSpace(string(v)) }},
		{"Split / selección", 0, 1, func(v []byte) string { return fmt.Sprintf("% X", v) }},
		{"Frecuencia RX", 1, 6, describeBackupFrequency},
		{"Modo / filtro RX", 6, 8, describeBackupMode},
		{"DATA / tono RX", 8, 9, func(v []byte) string { return fmt.Sprintf("% X", v) }},
		{"Tonos RX", 9, 15, func(v []byte) string { return fmt.Sprintf("% X", v) }},
		{"Frecuencia TX", 15, 20, describeBackupFrequency},
		{"Modo / filtro TX", 20, 22, describeBackupMode},
		{"DATA / tono TX", 22, 23, func(v []byte) string { return fmt.Sprintf("% X", v) }},
		{"Tonos TX", 23, 29, func(v []byte) string { return fmt.Sprintf("% X", v) }},
	}
	var rows []BackupDifference
	for _, field := range fields {
		a, b := before[field.from:field.to], after[field.from:field.to]
		if !bytes.Equal(a, b) {
			rows = append(rows, BackupDifference{c.Label + " · " + field.label, field.describe(a), field.describe(b)})
		}
	}
	return rows
}

func describeBackupFrequency(value []byte) string {
	hz, _ := DecodeFrequency(value)
	return fmt.Sprintf("%.6f MHz", float64(hz)/1e6)
}

func describeBackupMode(value []byte) string {
	return fmt.Sprintf("%s · FIL%d", []string{"LSB", "USB", "AM", "CW", "RTTY", "FM", "WFM", "CW-R", "RTTY-R"}[value[0]], value[1])
}

func makeBackupItems(extra []backupItem) []backupItem {
	items := append(append([]backupItem(nil), backupCommon...), extra...)
	for channel := 1; channel <= 99; channel++ {
		code := byte(channel/10*16 + channel%10)
		items = append(items, backupItem{BackupMemories, backupMemory, fmt.Sprintf("Memoria %02d", channel), string([]byte{0x1a, 0, 0, code})})
	}
	return append(items,
		backupItem{BackupMemories, backupMemory, "Límite de escaneo P1", "\x1a\x00\x01\x00"},
		backupItem{BackupMemories, backupMemory, "Límite de escaneo P2", "\x1a\x00\x01\x01"})
}

var classicBackupItems, mk2BackupItems = makeBackupItems(backupClassic), makeBackupItems(backupMK2)

func backupItems(model byte) []backupItem {
	if model == 0x94 {
		return classicBackupItems
	}
	return mk2BackupItems
}

func backupBCD(value byte) int {
	if value>>4 > 9 || value&15 > 9 {
		return -1
	}
	return int(value>>4)*10 + int(value&15)
}

func (item backupItem) valid(model byte, value []byte) bool {
	if bytes.IndexByte(value, 0xfd) >= 0 || bytes.IndexByte(value, 0xfe) >= 0 {
		return false
	}
	switch item.kind {
	case backupMemory:
		if len(value) == 1 {
			return value[0] == 0xff && item.command[2] == 0
		}
		size := 39
		maxSelect := byte(3)
		if model == 0xb6 {
			size = 45
			maxSelect = 2
		}
		if len(value) != size || value[0]&15 > maxSelect || value[0]>>4 > 1 ||
			item.command[2] == 1 && value[0] != 0 {
			return false
		}
		for _, offset := range []int{1, 15} {
			if _, ok := DecodeFrequency(value[offset : offset+5]); !ok ||
				value[offset+5] > 8 || value[offset+6] < 1 || value[offset+6] > 3 {
				return false
			}
		}
		for _, character := range value[29:] {
			if character < 0x20 || character > 0x7e {
				return false
			}
		}
		return true
	case backupPercent:
		return len(value) == 2 && value[0] <= 2 && backupBCD(value[1]) >= 0 && int(value[0])*100+backupBCD(value[1]) <= 255
	case backupSource:
		return len(value) == 1 && (value[0] <= 4 || model == 0xb6 && value[0] == 5)
	case backupPassband:
		return len(value) == 2 && backupBCD(value[0]) >= 0 && backupBCD(value[0]) <= 20 &&
			backupBCD(value[1]) >= 5 && backupBCD(value[1]) <= 25 && backupBCD(value[0]) < backupBCD(value[1])
	case backupTone:
		return len(value) == 1 && backupBCD(value[0]) >= 0 && backupBCD(value[0]) <= 10
	case backupSwitch:
		return len(value) == 1 && value[0] <= 1
	}
	return false
}

// BackupCommand validates only commands and values in the backup catalog.
func BackupCommand(model byte, cmd []byte) (allowed, write bool) {
	if model != 0x94 && model != 0xb6 {
		return false, false
	}
	for _, item := range backupItems(model) {
		if !bytes.HasPrefix(cmd, []byte(item.command)) {
			continue
		}
		if len(cmd) == len(item.command) {
			return true, false
		}
		valid := item.valid(model, cmd[len(item.command):])
		return valid, valid
	}
	return false, false
}

func backupExchange(ctx context.Context, exchange ModulationExchange, command string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 1100*time.Millisecond)
	defer cancel()
	return exchange(bounded, []byte(command))
}

func backupRead(ctx context.Context, exchange ModulationExchange, model byte, item backupItem) ([]byte, error) {
	for range 2 {
		reply, err := backupExchange(ctx, exchange, item.command)
		if err == nil && bytes.HasPrefix(reply, []byte(item.command)) {
			value := reply[len(item.command):]
			if item.valid(model, value) {
				return value, nil
			}
		}
		if ctx.Err() != nil || bytes.Equal(reply, []byte{0xfa}) {
			break
		}
	}
	return nil, fmt.Errorf("%s sin lectura compatible", item.label)
}

func backupModel(ctx context.Context, exchange ModulationExchange) (byte, error) {
	reply, err := backupExchange(ctx, exchange, "\x19\x00")
	if err != nil || len(reply) != 3 || reply[0] != 0x19 || reply[1] != 0 || reply[2] != 0x94 && reply[2] != 0xb6 {
		return 0, fmt.Errorf("no se pudo identificar una IC-7300 o IC-7300MK2")
	}
	return reply[2], nil
}

func ReadRadioBackup(ctx context.Context, exchange ModulationExchange, progress func(int, int)) (RadioBackup, []string, error) {
	model, err := backupModel(ctx, exchange)
	if err != nil {
		return RadioBackup{}, nil, err
	}
	result := RadioBackup{Format: 1, Model: model, At: time.Now()}
	items := backupItems(model)
	var skipped []string
	for i, item := range items {
		value, err := backupRead(ctx, exchange, model, item)
		if ctx.Err() != nil {
			return result, skipped, ctx.Err()
		}
		if err == nil {
			result.Entries = append(result.Entries, BackupEntry{hex.EncodeToString([]byte(item.command)), hex.EncodeToString(value)})
		} else {
			skipped = append(skipped, item.label)
		}
		progress(i+1, len(items))
	}
	if len(result.Entries) == 0 {
		return result, skipped, fmt.Errorf("no se ha podido guardar ningún ajuste")
	}
	return result, skipped, nil
}

func PreviewRadioBackup(ctx context.Context, exchange ModulationExchange, saved RadioBackup, progress func(int, int)) ([]BackupChange, []string, error) {
	if saved.Format != 1 || len(saved.Entries) == 0 || len(saved.Entries) > 160 {
		return nil, nil, fmt.Errorf("formato de copia no compatible")
	}
	model, err := backupModel(ctx, exchange)
	if err != nil {
		return nil, nil, err
	}
	if saved.Model != model {
		return nil, nil, fmt.Errorf("la copia pertenece a otro modelo de emisora")
	}
	items := make(map[string]backupItem)
	for _, item := range backupItems(model) {
		items[hex.EncodeToString([]byte(item.command))] = item
	}
	seen := make(map[string]bool)
	var changes []BackupChange
	var skipped []string
	for i, entry := range saved.Entries {
		item, found := items[entry.Command]
		value, decodeErr := hex.DecodeString(entry.Value)
		if !found || seen[entry.Command] || decodeErr != nil || !item.valid(model, value) {
			return nil, nil, fmt.Errorf("la copia contiene ajustes desconocidos, duplicados o inválidos")
		}
		seen[entry.Command] = true
		current, err := backupRead(ctx, exchange, model, item)
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if err != nil {
			skipped = append(skipped, item.label)
		} else if !bytes.Equal(current, value) {
			changes = append(changes, BackupChange{item.category, item.label, item.describe(model, current),
				item.describe(model, value), item, string(current), string(value)})
		}
		progress(i+1, len(saved.Entries))
	}
	return changes, skipped, nil
}

func ApplyRadioBackup(ctx context.Context, exchange ModulationExchange, saved RadioBackup, changes []BackupChange, progress func(int, int)) (int, error) {
	model, err := backupModel(ctx, exchange)
	if err != nil {
		return 0, err
	}
	if saved.Model != model {
		return 0, fmt.Errorf("ha cambiado el modelo de la emisora")
	}
	for _, change := range changes {
		before, err := backupRead(ctx, exchange, model, change.item)
		if err != nil || string(before) != change.previous {
			return 0, fmt.Errorf("%s ha cambiado o no responde. Genera otra vista previa", change.Label)
		}
	}
	for i, change := range changes {
		_, _ = backupExchange(ctx, exchange, change.item.command+change.next)
		value, err := backupRead(ctx, exchange, model, change.item)
		if err != nil || string(value) != change.next {
			return i, fmt.Errorf("no se pudo verificar %s después de la escritura", change.Label)
		}
		progress(i+1, len(changes))
	}
	return len(changes), nil
}

func (item backupItem) describe(model byte, value []byte) string {
	switch item.kind {
	case backupMemory:
		if len(value) == 1 {
			return "Vacía"
		}
		name := strings.TrimSpace(string(value[29:]))
		return describeBackupFrequency(value[1:6]) + " · " + describeBackupMode(value[6:8]) + " · " + name
	case backupPercent:
		return fmt.Sprintf("%d %% (%d/255)", ((int(value[0])*100+backupBCD(value[1]))*100+127)/255, int(value[0])*100+backupBCD(value[1]))
	case backupSource:
		if model == 0x94 {
			return []string{"MIC", "ACC", "MIC + ACC", "USB", "MIC + USB"}[value[0]]
		}
		return []string{"MIC", "USB", "ACC", "MIC + USB", "MIC + ACC", "LAN"}[value[0]]
	case backupPassband:
		low, high := fmt.Sprintf("%d Hz", backupBCD(value[0])*100), fmt.Sprintf("%d Hz", backupBCD(value[1])*100)
		if value[0] == 0 {
			low = "abierto"
		}
		if value[1] == 0x25 {
			high = "abierto"
		}
		return low + " / " + high
	case backupTone:
		return fmt.Sprintf("%+d", backupBCD(value[0])-5)
	case backupSwitch:
		return []string{"Desactivado", "Activado"}[value[0]]
	}
	return fmt.Sprintf("% X", value)
}
