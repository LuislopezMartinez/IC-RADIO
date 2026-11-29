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
	ctx                             context.Context
	check                           chan updateResult
	install                         chan error
	approve                         chan chan bool
	progress                        atomic.Int32
	result                          updateResult
	open, checked, closing, restart bool
	offset                          int
	status                          string
}

var (
	updateButton  = rl.NewRectangle(50, 395, 260, 44)
	updateInstall = rl.NewRectangle(818, 644, 219, 45)
	updateClose   = rl.NewRectangle(1050, 644, 169, 45)
)

func (u *appUpdates) startCheck() {
	if u.check != nil || u.install != nil {
		return
	}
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

func (a *app) updateSoftware(mouse rl.Vector2) bool {
	u := &a.updates
	select {
	case result := <-u.check:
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
	if u.closing {
		return true
	}
	if a.radio.page != pageConfig {
		return false
	}
	if !u.open {
		if !clicked(mouse, updateButton) {
			return false
		}
		u.open = true
		if !u.result.available {
			u.startCheck()
		}
		return true
	}
	if u.install != nil {
		return true
	}
	if clicked(mouse, updateClose) || rl.IsKeyPressed(rl.KeyEscape) {
		u.open = false
	} else if u.result.available && clicked(mouse, updateInstall) {
		if a.updateReady() {
			u.startInstall()
		} else {
			u.status = "Wait until transmission and the SWR sweep have ended."
		}
	} else if wheel := rl.GetMouseWheelMove(); wheel != 0 {
		u.offset = max(0, min(max(0, len(updateNotes(u.result.release.Notes))-12), u.offset-int(wheel)*3))
	}
	return true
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

func (u *appUpdates) draw() {
	label := "Check for Updates"
	if u.result.available {
		label = "Update Available"
	}
	drawConsoleButton(updateButton, label, u.result.available, false)
	if !u.open {
		return
	}
	drawConsolePanel(rl.NewRectangle(360, 182, 880, 532), color.green)
	drawText("Software Update", 389, 209, 30, color.text)
	status := "Installed version " + update.CurrentVersion
	if u.check != nil {
		status = "Checking for updates…"
	} else if u.result.err != nil {
		status = u.result.err.Error()
	} else if u.result.available {
		status += "   ·   Available " + u.result.release.Version
	} else if u.checked {
		status += "   ·   No newer release found"
	}
	drawText(ellipsis(status, 95), 389, 258, 19, color.muted)
	if u.result.available {
		lines := updateNotes(u.result.release.Notes)
		for i, line := range lines[u.offset:min(len(lines), u.offset+12)] {
			drawText(ellipsis(line, 84), 389, int32(300+i*24), 17, color.text)
		}
		drawConsoleButton(updateInstall, "Install Update", false, true)
	}
	drawConsoleButton(updateClose, "Close", false, false)
	status = u.status
	if u.install != nil {
		status = "Preparing update…"
		if progress := u.progress.Load(); progress >= 0 && progress < 100 {
			status = fmt.Sprintf("Downloading… %d%%", progress)
		}
	}
	drawText(ellipsis(status, 50), 389, 657, 16, color.amber)
}
