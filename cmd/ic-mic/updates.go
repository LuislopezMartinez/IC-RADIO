package main

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/LuislopezMartinez/IC-RADIO/internal/update"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type updateResult struct {
	release   update.Release
	available bool
	err       error
}

type appUpdates struct {
	ctx                       context.Context
	check                     chan updateResult
	install                   chan error
	approve                   chan chan bool
	progress                  atomic.Int32
	result                    updateResult
	checked, closing, restart bool
	offset                    int
	status                    string
	startupCheck              bool
	noticePending, noticeOpen bool
	noticeOffset              int
}

var (
	updateSearch        = rl.NewRectangle(1280, 413, 270, 44)
	updateInstall       = rl.NewRectangle(1280, 812, 270, 44)
	updateNoticeNotes   = rl.NewRectangle(400, 334, 800, 227)
	updateNoticeLater   = rl.NewRectangle(400, 650, 235, 48)
	updateNoticeInstall = rl.NewRectangle(870, 650, 330, 48)
)

const updateNoticePageSize = 9

func (u *appUpdates) startCheck(startup bool) {
	if u.check != nil || u.install != nil {
		return
	}
	u.startupCheck = startup
	u.check = make(chan updateResult, 1)
	go func(result chan<- updateResult) {
		release, available, err := update.Check(u.ctx)
		result <- updateResult{release, available, err}
	}(u.check)
}

func (u *appUpdates) startInstall() {
	u.install = make(chan error, 1)
	u.approve = make(chan chan bool)
	u.progress.Store(-1)
	u.status = ""
	go func(done chan<- error, approval chan<- chan bool, release update.Release) {
		done <- update.Prepare(u.ctx, release, func(downloaded, total int64) {
			if total > 0 {
				u.progress.Store(int32(min(100, 100*downloaded/total)))
			}
		}, func() bool {
			answer := make(chan bool, 1)
			select {
			case approval <- answer:
			case <-u.ctx.Done():
				return false
			}
			select {
			case allow := <-answer:
				return allow
			case <-u.ctx.Done():
				return false
			}
		})
	}(u.install, u.approve, u.result.release)
}

func (a *app) updateReady() bool {
	state, _ := a.radio.snapshot()
	return !state.TX && !a.transmitting() && a.radio.swr.cancel == nil
}

func (a *app) updateSoftware() bool {
	u := &a.updates
	select {
	case result := <-u.check:
		u.noticePending = u.startupCheck && result.available && result.err == nil
		u.startupCheck = false
		u.check, u.result, u.checked = nil, result, true
		u.offset = 0
	default:
	}
	select {
	case answer := <-u.approve:
		u.closing = a.updateReady()
		answer <- u.closing
	case err := <-u.install:
		u.install, u.approve, u.closing = nil, nil, false
		if err == nil {
			u.restart = true
			return true
		}
		u.status = err.Error()
	default:
	}
	return u.closing
}

func (a *app) updateSoftwarePanel(mouse rl.Vector2) {
	u := &a.updates
	if u.install != nil {
		return
	}
	if u.check == nil && clicked(mouse, updateSearch) {
		u.startCheck(false)
	} else if u.check == nil && u.result.available && clicked(mouse, updateInstall) {
		if a.updateReady() {
			u.startInstall()
		} else {
			u.status = "Wait until transmission and the SWR sweep have ended."
		}
	} else if rl.CheckCollisionPointRec(mouse, configContentRect) {
		if wheel := rl.GetMouseWheelMove(); wheel != 0 {
			u.offset = max(0, min(max(0, len(updateNotes(u.result.release.Notes))-12), u.offset-int(wheel)*3))
		}
	}
}

func (a *app) updateNoticeAvailable() bool {
	return a.updateReady() && !a.radio.modulation.visible &&
		a.presetOverwrite < 0 && !a.radio.confirmVFOEqualize
}

func (a *app) updateStartupNotice(mouse rl.Vector2) bool {
	u := &a.updates
	if !a.updateNoticeAvailable() {
		return false
	}
	if u.noticePending {
		u.noticePending, u.noticeOpen, u.noticeOffset = false, true, 0
	}
	if !u.noticeOpen {
		return false
	}
	if u.install != nil {
		return true
	}
	if clicked(mouse, updateNoticeLater) || rl.IsKeyPressed(rl.KeyEscape) {
		u.noticeOpen = false
		return true
	}
	if clicked(mouse, updateNoticeInstall) {
		u.startInstall()
		return true
	}
	scroll := 0
	if rl.CheckCollisionPointRec(mouse, updateNoticeNotes) {
		scroll = -int(rl.GetMouseWheelMove()) * 3
	}
	switch {
	case rl.IsKeyPressed(rl.KeyUp):
		scroll = -1
	case rl.IsKeyPressed(rl.KeyDown):
		scroll = 1
	case rl.IsKeyPressed(rl.KeyPageUp):
		scroll = -updateNoticePageSize
	case rl.IsKeyPressed(rl.KeyPageDown):
		scroll = updateNoticePageSize
	}
	if scroll != 0 {
		lines := startupUpdateNotes(u.result.release.Notes)
		u.noticeOffset = max(0, min(len(lines)-updateNoticePageSize, u.noticeOffset+scroll))
	}
	return true
}

func startupUpdateNotes(notes string) []string {
	notes = strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(notes))
	if notes == "" {
		return []string{"Esta versión no incluye notas."}
	}
	// The installed and available version already appear above the notes.
	if strings.HasPrefix(notes, "# ") {
		_, notes, _ = strings.Cut(notes, "\n")
		notes = strings.TrimSpace(notes)
	}
	lines := updateNotes(notes)
	for i, line := range lines {
		lines[i] = strings.TrimLeft(line, "# ")
	}
	return lines
}

func (a *app) drawStartupUpdateNotice(mouse rl.Vector2) {
	u := &a.updates
	if !u.noticeOpen || !a.updateNoticeAvailable() {
		return
	}
	configMouse = mouse
	rl.DrawRectangle(0, 0, viewW, viewH, rl.NewColor(0, 0, 0, 185))
	drawConfigCard(rl.NewRectangle(365, 199, 870, 530))
	drawText("Actualización disponible", 400, 226, 32, configText)
	drawText("Instalada  "+update.CurrentVersion, 400, 277, 21, configMuted)
	drawText("Disponible  "+u.result.release.Version, 688, 277, 21, configAccent)
	notes := startupUpdateNotes(u.result.release.Notes)
	drawConfigCard(updateNoticeNotes)
	for i, line := range notes[u.noticeOffset:min(len(notes), u.noticeOffset+updateNoticePageSize)] {
		drawText(ellipsis(line, 84), 420, int32(348+i*22), 17, configText)
	}
	if len(notes) > updateNoticePageSize {
		drawText(fmt.Sprintf("Notas %d–%d de %d · Desplaza para ver más",
			u.noticeOffset+1, min(len(notes), u.noticeOffset+updateNoticePageSize), len(notes)), 400, 569, 15, configMuted)
	}
	status, tint := "IC-RADIO se reiniciará para instalar la actualización.", configMuted
	switch {
	case u.install != nil:
		status, tint = u.installStatus(), configAccent
	case u.status != "":
		status, tint = u.status, color.amber
	}
	drawWrappedText(ellipsis(status, 130), 400, 605, 790, 16, 20, tint)
	drawConfigButton(updateNoticeLater, "Ahora no", false, u.install == nil, false)
	drawConfigButton(updateNoticeInstall, "Descargar e instalar", false, u.install == nil, true)
}

func (u *appUpdates) installStatus() string {
	if progress := u.progress.Load(); progress >= 0 && progress < 100 {
		return fmt.Sprintf("Descargando… %d%%", progress)
	}
	return "Preparando actualización…"
}

func updateNotes(notes string) []string {
	var lines []string
	for _, paragraph := range strings.Split(notes, "\n") {
		line := ""
		for _, word := range strings.Fields(paragraph) {
			if len(line)+len(word) > 84 && line != "" {
				lines = append(lines, line)
				line = ""
			}
			if line != "" {
				line += " "
			}
			line += word
		}
		lines = append(lines, line)
	}
	return lines
}

func (u *appUpdates) draw(ready bool) {
	drawConfigCard(configContentRect)
	drawText("Actualizaciones", 64, 413, 31, configText)
	label := "BUSCAR ACTUALIZACIONES"
	if u.check != nil {
		label = "BUSCANDO…"
	}
	drawConfigButton(updateSearch, label, false, u.check == nil && u.install == nil, true)
	status := "Versión instalada " + update.CurrentVersion
	if u.check != nil {
		status = "Buscando actualizaciones…"
	} else if u.result.err != nil {
		status = u.result.err.Error()
	} else if u.result.available {
		status += "   ·   Disponible " + u.result.release.Version
	} else if u.checked {
		status += "   ·   No hay una versión más reciente"
	}
	drawText(ellipsis(status, 120), 64, 474, 19, color.muted)
	if u.result.available {
		drawConfigCard(rl.NewRectangle(64, 507, 1472, 291))
		lines := updateNotes(u.result.release.Notes)
		for i, line := range lines[u.offset:min(len(lines), u.offset+12)] {
			drawText(ellipsis(line, 84), 86, int32(519+i*23), 17, color.text)
		}
	}
	drawConfigButton(updateInstall, "INSTALAR ACTUALIZACIÓN", false,
		ready && u.result.available && u.check == nil && u.install == nil, true)
	status = u.status
	if u.install != nil {
		status = u.installStatus()
	}
	drawText(ellipsis(status, 100), 64, 825, 16, color.amber)
}
