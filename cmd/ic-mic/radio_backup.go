package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type radioBackupResult struct {
	file    civ.RadioBackup
	changes []civ.BackupChange
	skipped []string
	message string
	err     error
}

type radioBackupPanel struct {
	link                     any
	file                     civ.RadioBackup
	path, message, operation string
	changes                  []civ.BackupChange
	selected                 [civ.BackupCategories]bool
	done                     <-chan radioBackupResult
	cancel                   context.CancelFunc
	progress, total          atomic.Int32
	scroll                   int
}

var radioBackupCategories = [...]string{"Memorias", "Modulación", "Filtros y tonos", "Recepción"}

var (
	radioBackupSave  = rl.NewRectangle(64, 475, 280, 44)
	radioBackupOpen  = rl.NewRectangle(364, 475, 290, 44)
	radioBackupApply = rl.NewRectangle(1160, 805, 370, 44)
	radioBackupTable = rl.NewRectangle(64, 607, 1466, 185)
)

func (a *app) radioBackupTarget() (any, civ.ModulationExchange, bool) {
	state, online := a.radio.snapshot()
	ready := online && state.TXKnown && !state.TX && !state.PowerPending && !state.PoweredOff &&
		state.Tuner != 2 && a.updateReady() && a.updates.install == nil
	switch a.settings.connection() {
	case connectionLocal:
		if session, ok := a.radio.session.(*civ.Session); ok {
			return session, session.Exchange, ready && a.ptt.Connected()
		}
	case connectionRemoteIP:
		if client := a.radio.remoteIP; client != nil {
			ip := client.Snapshot()
			return client, client.BackupExchange, ready && ip.Ready && !ip.Tuning && !ip.ChangingMode && !ip.Standby
		}
	}
	return nil, nil, false
}

func loadRadioBackup(path string) (civ.RadioBackup, error) {
	var file civ.RadioBackup
	source, err := os.Open(path)
	if err != nil {
		return file, err
	}
	defer source.Close()
	const maxBytes = 512 << 10
	raw, err := io.ReadAll(io.LimitReader(source, maxBytes+1))
	if err != nil {
		return file, err
	}
	if len(raw) > maxBytes {
		return file, fmt.Errorf("archivo de copia demasiado grande")
	}
	err = json.Unmarshal(raw, &file)
	return file, err
}

func saveRadioBackup(path string, file civ.RadioBackup) error {
	output, err := os.CreateTemp(filepath.Dir(path), ".ic-radio-backup-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	err = encoder.Encode(file)
	closeErr := output.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(output.Name(), path)
}

func (b *radioBackupPanel) start(label string, work func(context.Context, func(int, int)) radioBackupResult) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan radioBackupResult, 1)
	b.done, b.cancel, b.operation = done, cancel, label
	b.progress.Store(0)
	b.total.Store(0)
	go func() {
		defer cancel()
		done <- work(ctx, func(done, total int) {
			b.progress.Store(int32(done))
			b.total.Store(int32(total))
		})
	}()
}

func (a *app) pollRadioBackup() bool {
	b := &a.radio.backup
	if b.done == nil {
		return false
	}
	link, _, ready := a.radioBackupTarget()
	if link != b.link || !ready || rl.IsKeyPressed(rl.KeyEscape) {
		b.cancel()
		b.operation = "Cancelando…"
	}
	select {
	case result := <-b.done:
		b.done, b.cancel = nil, nil
		b.message = result.message
		if result.err != nil {
			b.message += " " + result.err.Error()
		}
		if len(result.skipped) != 0 {
			b.message += fmt.Sprintf(" · %d omitidos", len(result.skipped))
		}
		b.file, b.changes, b.scroll = result.file, result.changes, 0
		b.selected = [civ.BackupCategories]bool{}
		for _, change := range b.changes {
			b.selected[change.Category] = true
		}
	default:
		return true
	}
	return false
}

func radioBackupCategoryRect(index int) rl.Rectangle {
	return rl.NewRectangle(64+float32(index)*235, 551, 215, 42)
}

func (b *radioBackupPanel) selectedChanges() []civ.BackupChange {
	var changes []civ.BackupChange
	for _, change := range b.changes {
		if b.selected[change.Category] {
			changes = append(changes, change)
		}
	}
	return changes
}

func backupDifferenceRows(changes []civ.BackupChange) []civ.BackupDifference {
	var rows []civ.BackupDifference
	for _, change := range changes {
		rows = append(rows, change.Differences()...)
	}
	return rows
}

func (a *app) updateRadioBackupPanel(mouse rl.Vector2) {
	b := &a.radio.backup
	link, exchange, ready := a.radioBackupTarget()
	if b.link != link {
		b.link, b.changes, b.message = link, nil, ""
	}
	save := clicked(mouse, radioBackupSave)
	if ready && (save || clicked(mouse, radioBackupOpen)) {
		path, err := chooseRadioBackup(save)
		if err != nil {
			b.message = err.Error()
		}
		if path == "" {
			return
		}
		b.path, b.changes, b.message = path, nil, ""
		if save {
			b.start("Leyendo ajustes de la emisora", func(ctx context.Context, progress func(int, int)) radioBackupResult {
				file, skipped, err := civ.ReadRadioBackup(ctx, exchange, progress)
				if err != nil {
					return radioBackupResult{err: err}
				}
				if err := saveRadioBackup(path, file); err != nil {
					return radioBackupResult{err: err}
				}
				return radioBackupResult{message: fmt.Sprintf("Copia guardada · %d ajustes", len(file.Entries)), skipped: skipped}
			})
		} else {
			b.start("Comparando la copia con la emisora", func(ctx context.Context, progress func(int, int)) radioBackupResult {
				file, err := loadRadioBackup(path)
				if err != nil {
					return radioBackupResult{err: err}
				}
				changes, skipped, err := civ.PreviewRadioBackup(ctx, exchange, file, progress)
				return radioBackupResult{file: file, changes: changes, skipped: skipped, err: err, message: fmt.Sprintf("%d cambios detectados", len(changes))}
			})
		}
		return
	}
	for i := range radioBackupCategories {
		if len(b.changes) != 0 && clicked(mouse, radioBackupCategoryRect(i)) {
			b.selected[i], b.scroll = !b.selected[i], 0
		}
	}
	changes := b.selectedChanges()
	if rl.CheckCollisionPointRec(mouse, radioBackupTable) {
		b.scroll = max(0, min(len(backupDifferenceRows(changes))-6, b.scroll-int(rl.GetMouseWheelMove())*3))
	}
	if ready && len(changes) != 0 && clicked(mouse, radioBackupApply) {
		file := b.file
		b.start("Aplicando y verificando los cambios", func(ctx context.Context, progress func(int, int)) radioBackupResult {
			count, err := civ.ApplyRadioBackup(ctx, exchange, file, changes, progress)
			return radioBackupResult{err: err, message: fmt.Sprintf("%d de %d cambios verificados.", count, len(changes))}
		})
	}
}

func (a *app) drawRadioBackupPanel() {
	b := &a.radio.backup
	link, _, ready := a.radioBackupTarget()
	drawConfigCard(configContentRect)
	drawText("Copia de la emisora", 64, 421, 30, configText)
	drawConfigButton(radioBackupSave, "Guardar copia…", false, ready && b.done == nil, true)
	drawConfigButton(radioBackupOpen, "Restaurar desde archivo…", false, ready && b.done == nil, false)
	if b.path != "" {
		drawText(ellipsis(filepath.Base(b.path), 70), 680, 486, 17, configMuted)
	}
	if b.done != nil {
		drawText(fmt.Sprintf("%s · %d / %d", b.operation, b.progress.Load(), b.total.Load()), 64, 559, 22, configAccent)
		drawText("Escape cancela la operación.", 64, 600, 17, configMuted)
		return
	}
	if b.link == link && len(b.changes) != 0 {
		var counts [civ.BackupCategories]int
		for _, change := range b.changes {
			counts[change.Category]++
		}
		for i, label := range radioBackupCategories {
			drawConfigButton(radioBackupCategoryRect(i), fmt.Sprintf("%s · %d", label, counts[i]), b.selected[i], counts[i] != 0, false)
		}
		drawConfigCard(radioBackupTable)
		drawText("Ajuste", 82, 616, 16, configMuted)
		drawText("Actual", 500, 616, 16, configMuted)
		drawText("En el archivo", 1010, 616, 16, configMuted)
		changes := b.selectedChanges()
		rows := backupDifferenceRows(changes)
		offset := min(b.scroll, max(0, len(rows)-6))
		for i, change := range rows[offset:min(len(rows), offset+6)] {
			y := int32(644 + i*23)
			drawText(change.Label, 82, y, 16, configText)
			drawText(ellipsis(change.Before, 55), 500, y, 16, configMuted)
			drawText(ellipsis(change.After, 55), 1010, y, 16, configAccent)
		}
		drawConfigButton(radioBackupApply, fmt.Sprintf("Aplicar %d cambios", len(changes)), false, ready && len(changes) != 0, true)
		if len(rows) > 6 {
			drawText(fmt.Sprintf("%d–%d de %d · Desplaza para ver más", offset+1, min(len(rows), offset+6), len(rows)), 64, 818, 16, configMuted)
		}
		drawText(ellipsis(b.message, 100), 64, 844, 15, configMuted)
		return
	}
	drawText("Copia parcial por CI-V", 64, 559, 22, configText)
	drawText("Memorias, modulación, filtros y ajustes de recepción compatibles.", 64, 594, 19, configMuted)
	drawText("La restauración muestra los cambios antes de escribir en la emisora.", 64, 627, 19, configMuted)
	if !ready {
		drawText("Conecta la emisora y déjala en RX para continuar.", 64, 670, 17, color.amber)
	}
	if b.message != "" {
		drawWrappedText(b.message, 64, 748, 1430, 18, 25, configAccent)
	}
}
