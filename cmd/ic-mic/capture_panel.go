package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	rl "github.com/gen2brain/raylib-go/raylib"
)

var (
	captureTabRect      = rl.NewRectangle(31, 160, 150, 30)
	captureMP3Rect      = rl.NewRectangle(253, 166, 126, 54)
	captureWAVRect      = rl.NewRectangle(379, 166, 126, 54)
	captureStartRect    = rl.NewRectangle(564, 166, 206, 54)
	captureStopRect     = rl.NewRectangle(792, 166, 206, 54)
	captureFolderRect   = rl.NewRectangle(1321, 287, 223, 43)
	captureSearchRect   = rl.NewRectangle(248, 352, 411, 44)
	captureFormatRect   = rl.NewRectangle(678, 352, 273, 44)
	captureDateRect     = rl.NewRectangle(969, 352, 241, 44)
	captureFavoriteRect = rl.NewRectangle(1228, 352, 316, 44)
	captureRenameRect   = rl.NewRectangle(430, 377, 703, 55)
	captureSaveRect     = rl.NewRectangle(925, 481, 208, 49)
	captureKeepRect     = rl.NewRectangle(657, 481, 247, 49)
	captureAccent       = rl.NewColor(59, 198, 211, 255)
	captureGold         = rl.NewColor(246, 204, 67, 255)
)

var captureFormats = [...]string{"Todos los formatos", "MP3", "WAV"}
var captureDates = [...]string{"Cualquier fecha", "Hoy", "Últimos 7 días", "Últimos 30 días"}

const captureRows = 8

type captureFile struct {
	name     string
	format   string
	date     time.Time
	duration time.Duration
}

type capturePanel struct {
	recorder      captureRecorder
	session       *captureSession
	stopping      bool
	useWAV        bool
	visible       bool
	files         []captureFile
	durations     <-chan map[string]time.Duration
	favorites     map[string]bool
	onlyFavorites bool
	search        captureTextField
	searchFocused bool
	format        int
	date          int
	menu          int
	scroll        int
	renamePath    string
	rename        captureTextField
	status        string
	renameError   string
}

func (p *capturePanel) editing() bool { return p.renamePath != "" || p.visible && p.searchFocused }

func (p *capturePanel) hide() {
	p.visible, p.searchFocused, p.menu = false, false, 0
}

func (p *capturePanel) load() {
	dir := captureDirectory()
	p.files = nil
	p.durations = nil
	p.favorites = make(map[string]bool)
	data, err := os.ReadFile(filepath.Join(dir, "favoritos.json"))
	if err == nil {
		if err = json.Unmarshal(data, &p.favorites); err != nil {
			p.status = "No se pudieron leer los favoritos: " + err.Error()
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		p.status = "No se pudieron leer los favoritos: " + err.Error()
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		p.status = "No se pudo leer la carpeta: " + err.Error()
		return
	}
	for _, entry := range entries {
		format := strings.ToUpper(strings.TrimPrefix(filepath.Ext(entry.Name()), "."))
		if format != "MP3" && format != "WAV" {
			continue
		}
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			p.files = append(p.files, captureFile{entry.Name(), format, info.ModTime(), -1})
		}
	}
	slices.SortFunc(p.files, func(a, b captureFile) int {
		if order := b.date.Compare(a.date); order != 0 {
			return order
		}
		return strings.Compare(a.name, b.name)
	})
	if len(p.files) != 0 {
		done := make(chan map[string]time.Duration, 1)
		p.durations = done
		go func(files []captureFile) {
			lengths := make(map[string]time.Duration, len(files))
			for _, file := range files {
				path := filepath.Join(dir, file.name)
				duration := time.Duration(-1)
				if file.format == "WAV" {
					duration = captureWAVDuration(path)
				}
				if duration < 0 {
					duration = captureMediaDuration(path)
				}
				lengths[file.name] = duration
			}
			done <- lengths
		}(slices.Clone(p.files))
	}
}

func (p *capturePanel) toggleFavorite(name string) {
	if p.favorites == nil {
		p.favorites = make(map[string]bool)
	}
	previous := p.favorites[name]
	if previous {
		delete(p.favorites, name)
	} else {
		p.favorites[name] = true
	}
	if err := writeCaptureFavorites(captureDirectory(), p.favorites); err != nil {
		p.favorites[name] = previous
		p.status = "No se pudo guardar el favorito: " + err.Error()
	}
}

func writeCaptureFavorites(dir string, favorites map[string]bool) error {
	data, err := json.Marshal(favorites)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".favoritos-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, "favoritos.json"))
}

func (p *capturePanel) filtered(now time.Time) []captureFile {
	query := strings.ToLower(strings.TrimSpace(string(p.search.text)))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	from := [...]time.Time{{}, today, today.AddDate(0, 0, -6), today.AddDate(0, 0, -29)}[p.date]
	var files []captureFile
	for _, file := range p.files {
		if (p.onlyFavorites && !p.favorites[file.name]) ||
			(p.format != 0 && file.format != captureFormats[p.format]) ||
			file.date.Before(from) || !strings.Contains(strings.ToLower(file.name), query) {
			continue
		}
		files = append(files, file)
	}
	return files
}

func (a *app) pollCaptures() {
	p := &a.captures
	select {
	case lengths := <-p.durations:
		for i := range p.files {
			p.files[i].duration = lengths[p.files[i].name]
		}
		p.durations = nil
	default:
	}
	if !p.stopping {
		return
	}
	select {
	case result := <-p.session.done:
		p.session, p.stopping = nil, false
		p.status = ""
		if result.err != nil {
			p.status = result.err.Error()
		}
		p.load()
		ext := filepath.Ext(result.path)
		if ext == ".mp3" || ext == ".wav" {
			p.renamePath = result.path
			p.rename.set(strings.TrimSuffix(filepath.Base(result.path), ext), true)
			p.renameError = ""
		} else {
			p.status += " · " + result.path
		}
	default:
	}
}

func (p *capturePanel) close() {
	if p.session != nil {
		p.recorder.stop()
		<-p.session.done
	}
}

func (a *app) releaseCaptureTypingPTT() {
	// Ignore new shortcuts while editing, but release one already held.
	if a.keyPTTActive && (!rl.IsKeyDown(a.effectivePTTKey()) || !rl.IsWindowFocused()) {
		a.setTX(false)
		a.keyPTTActive = false
	}
}

func (a *app) updateCaptures(mouse rl.Vector2, state civ.State) {
	p := &a.captures
	if p.menu != 0 && rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		base, options := p.menuItems()
		for i := range options {
			if clicked(mouse, captureMenuRow(base, i)) {
				if p.menu == 1 {
					p.format = i
				} else {
					p.date = i
				}
				p.scroll = 0
			}
		}
		p.menu = 0
		return
	}
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		p.searchFocused = clicked(mouse, captureSearchRect)
		if p.searchFocused {
			p.search.click(captureSearchRect, mouse.X)
		}
	}
	if p.searchFocused {
		if rl.IsKeyPressed(rl.KeyEscape) || rl.IsKeyPressed(rl.KeyEnter) {
			p.searchFocused = false
		} else if p.search.update() {
			p.scroll = 0
		}
	}
	switch {
	case p.session == nil && clicked(mouse, captureMP3Rect):
		p.useWAV = false
	case p.session == nil && clicked(mouse, captureWAVRect):
		p.useWAV = true
	case p.session == nil && clicked(mouse, captureStartRect):
		ext := ".mp3"
		if p.useWAV {
			ext = ".wav"
		}
		var err error
		p.session, err = p.recorder.start(captureDirectory(), ext, state.Frequency)
		p.status = ""
		if err != nil {
			p.status = "No se pudo iniciar: " + err.Error()
		}
	case p.session != nil && !p.stopping && clicked(mouse, captureStopRect):
		p.recorder.stop()
		p.stopping = true
	case clicked(mouse, captureFolderRect):
		if err := os.MkdirAll(captureDirectory(), 0700); err != nil {
			p.status = err.Error()
		} else if err := openCapturePath(captureDirectory()); err != nil {
			p.status = err.Error()
		} else {
			p.load()
		}
	case clicked(mouse, captureFormatRect):
		p.menu = 1
	case clicked(mouse, captureDateRect):
		p.menu = 2
	case clicked(mouse, captureFavoriteRect):
		p.onlyFavorites = !p.onlyFavorites
		p.scroll = 0
	}
	files := p.filtered(time.Now())
	if rl.CheckCollisionPointRec(mouse, rl.NewRectangle(236, 416, 1319, 422)) {
		p.scroll -= int(rl.GetMouseWheelMove())
	}
	if clicked(mouse, capturePageButton(0)) {
		p.scroll -= captureRows
	}
	if clicked(mouse, capturePageButton(1)) {
		p.scroll += captureRows
	}
	p.scroll = max(0, min(p.scroll, len(files)-captureRows))
	for row, file := range files[p.scroll:min(len(files), p.scroll+captureRows)] {
		y := captureRowY(row)
		if clicked(mouse, rl.NewRectangle(239, y, 122, 42)) {
			p.toggleFavorite(file.name)
			break
		}
		if clicked(mouse, rl.NewRectangle(1452, y+4, 79, 34)) {
			if err := openCapturePath(filepath.Join(captureDirectory(), file.name)); err != nil {
				p.status = "No se pudo reproducir: " + err.Error()
			}
			break
		}
	}
}

func (p *capturePanel) updateRename(mouse rl.Vector2) {
	if rl.IsKeyPressed(rl.KeyEscape) || clicked(mouse, captureKeepRect) {
		p.renamePath = ""
		return
	}
	if clicked(mouse, captureRenameRect) {
		p.rename.click(captureRenameRect, mouse.X)
	}
	if p.rename.update() {
		p.renameError = ""
	}
	if !rl.IsKeyPressed(rl.KeyEnter) && !rl.IsKeyPressed(rl.KeyKpEnter) && !clicked(mouse, captureSaveRect) {
		return
	}
	name, err := captureFilename(string(p.rename.text), filepath.Ext(p.renamePath))
	if err == nil && name != filepath.Base(p.renamePath) {
		err = moveCapture(p.renamePath, filepath.Join(filepath.Dir(p.renamePath), name))
	}
	if errors.Is(err, os.ErrExist) {
		p.renameError = "Ya existe ese archivo. Elige otro nombre."
	} else if err != nil {
		p.renameError = err.Error()
	} else {
		p.renamePath = ""
		p.load()
	}
}

func (p *capturePanel) menuItems() (rl.Rectangle, []string) {
	if p.menu == 1 {
		return captureFormatRect, captureFormats[:]
	}
	return captureDateRect, captureDates[:]
}

func captureMenuRow(base rl.Rectangle, row int) rl.Rectangle {
	return rl.NewRectangle(base.X, base.Y+base.Height+float32(row)*41, base.Width, 41)
}

func captureRowY(row int) float32 { return 462 + float32(row)*42 }

func capturePageButton(index int) rl.Rectangle {
	return rl.NewRectangle(1430+float32(index)*58, 808, 52, 33)
}

func captureTime(d time.Duration) string {
	seconds := int64(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
}

func captureButton(r rl.Rectangle, label string, selected, enabled bool, size int32) {
	fill, edge, ink := rl.NewColor(24, 26, 30, 255), dspColor.border, dspColor.text
	if selected {
		fill, edge = rl.NewColor(14, 53, 61, 255), captureAccent
	}
	if !enabled {
		ink = dspColor.muted
	}
	drawCutPanel(r, 5, fill, edge, 1.5)
	drawCentered(label, r, size, ink, 0)
}

func (p *capturePanel) drawTab() {
	r := captureTabRect
	fill, edge := rl.NewColor(15, 33, 38, 255), rl.NewColor(44, 115, 123, 255)
	if p.visible {
		fill, edge = rl.NewColor(14, 53, 61, 255), captureAccent
	}
	drawCutPanel(r, 5, fill, edge, 1.5)
	x, y := r.X+12, r.Y+7
	rl.DrawRectangleLinesEx(rl.NewRectangle(x, y, 15, 16), 1.5, captureAccent)
	rl.DrawRectangleRec(rl.NewRectangle(x+4, y+1, 7, 5), captureAccent)
	rl.DrawRectangleLinesEx(rl.NewRectangle(x+3, y+9, 9, 6), 1, captureAccent)
	label := "CAPTURAS"
	if p.session != nil {
		rl.DrawCircleV(rl.NewVector2(r.X+r.Width-9, r.Y+8), 3, rl.Red)
	}
	drawText(label, int32(r.X+35), int32(r.Y+5), 14, dspColor.text)
}

func (p *capturePanel) draw() {
	drawConsolePanel(rl.NewRectangle(221, 88, 1350, 169), dspColor.border)
	drawText("Grabación RX + TX", 251, 107, 30, dspColor.text)
	captureButton(captureMP3Rect, "MP3", !p.useWAV, p.session == nil, 21)
	captureButton(captureWAVRect, "WAV", p.useWAV, p.session == nil, 21)
	captureButton(captureStartRect, "    Grabar", false, p.session == nil, 21)
	rl.DrawCircleV(rl.NewVector2(604, 193), 8, rl.Red)
	stopLabel := "    Detener"
	if p.stopping {
		stopLabel = "Guardando…"
	}
	captureButton(captureStopRect, stopLabel, false, p.session != nil && !p.stopping, 21)
	if !p.stopping {
		rl.DrawRectangle(824, 187, 12, 12, dspColor.muted)
	}
	elapsed := time.Duration(0)
	if p.session != nil {
		elapsed = time.Since(p.session.start)
		if p.stopping {
			elapsed = p.session.end.Sub(p.session.start)
		}
	}
	captureButton(rl.NewRectangle(1263, 166, 281, 54), captureTime(elapsed), false, true, 26)

	drawConsolePanel(rl.NewRectangle(221, 273, 1350, 588), dspColor.border)
	drawText("Capturas", 249, 290, 29, dspColor.text)
	captureButton(captureFolderRect, "Abrir carpeta", false, true, 19)
	p.search.draw(captureSearchRect, "Buscar por nombre", p.searchFocused)
	drawCaptureFilter(captureFormatRect, captureFormats[p.format], p.format != 0)
	drawCaptureFilter(captureDateRect, captureDates[p.date], p.date != 0)
	captureButton(captureFavoriteRect, "    Solo favoritos", p.onlyFavorites, true, 17)
	drawCaptureStar(1309, 374, 9, p.onlyFavorites)
	p.drawFiles(time.Now())
	if p.status != "" {
		drawText(ellipsis(p.status, 145), 247, 865, 15, dspColor.amber)
	}
	if p.menu != 0 {
		base, options := p.menuItems()
		for i, label := range options {
			captureButton(captureMenuRow(base, i), label, false, true, 17)
		}
	}
}

func drawCaptureFilter(r rl.Rectangle, label string, selected bool) {
	captureButton(r, label, selected, true, 17)
	x, y := r.X+r.Width-18, r.Y+r.Height/2
	rl.DrawTriangle(rl.NewVector2(x-5, y-3), rl.NewVector2(x, y+3), rl.NewVector2(x+5, y-3), dspColor.text)
}

func (p *capturePanel) drawFiles(now time.Time) {
	rl.DrawRectangleRec(rl.NewRectangle(239, 416, 1305, 46), rl.NewColor(26, 28, 33, 255))
	for i, label := range []string{"Favorito", "Archivo", "Fecha", "Duración", "Formato"} {
		drawText(label, [...]int32{257, 383, 902, 1132, 1285}[i], 426, 18, dspColor.text)
	}
	files := p.filtered(now)
	offset := max(0, min(p.scroll, len(files)-captureRows))
	for row, file := range files[offset:min(len(files), offset+captureRows)] {
		y := captureRowY(row)
		if row%2 == 0 {
			rl.DrawRectangleRec(rl.NewRectangle(239, y, 1305, 42), rl.NewColor(19, 21, 25, 255))
		}
		rl.DrawLineEx(rl.NewVector2(239, y+42), rl.NewVector2(1544, y+42), 1, dspColor.border)
		drawCaptureStar(300, y+21, 15, p.favorites[file.name])
		drawText(ellipsis(file.name, 45), 383, int32(y+9), 18, dspColor.text)
		drawText(file.date.Format("02/01/2006 15:04"), 902, int32(y+9), 17, dspColor.text)
		duration := "—"
		if file.duration >= 0 {
			duration = captureTime(file.duration)
		}
		drawText(duration, 1132, int32(y+9), 17, dspColor.text)
		drawText(file.format, 1285, int32(y+9), 17, dspColor.text)
		play := rl.NewRectangle(1452, y+4, 79, 34)
		captureButton(play, "", false, true, 15)
		cx, cy := play.X+play.Width/2, play.Y+play.Height/2
		rl.DrawTriangle(rl.NewVector2(cx-5, cy-8), rl.NewVector2(cx-5, cy+8), rl.NewVector2(cx+8, cy), dspColor.text)
	}
	if len(files) == 0 {
		message := "Todavía no hay grabaciones"
		if len(p.files) > 0 {
			message = "Ninguna grabación coincide con los filtros"
		}
		drawText(message, 256, 485, 20, dspColor.muted)
	}
	if len(files) > captureRows {
		drawText(fmt.Sprintf("%d–%d de %d", offset+1, min(len(files), offset+captureRows), len(files)), 1238, 814, 15, dspColor.muted)
		captureButton(capturePageButton(0), "▲", false, offset > 0, 16)
		captureButton(capturePageButton(1), "▼", false, offset+captureRows < len(files), 16)
	}
}

func drawCaptureStar(x, y, radius float32, favorite bool) {
	center := rl.NewVector2(x, y)
	var points [10]rl.Vector2
	for i := range points {
		sin, cos := math.Sincos(-math.Pi/2 - float64(i)*math.Pi/5)
		r := radius
		if i%2 == 1 {
			r *= .45
		}
		points[i] = rl.NewVector2(x+float32(cos)*r, y+float32(sin)*r)
	}
	for i, point := range points {
		next := points[(i+1)%len(points)]
		if favorite {
			rl.DrawTriangle(center, point, next, captureGold)
		} else {
			rl.DrawLineEx(point, next, 1.5, dspColor.muted)
		}
	}
}

func (p *capturePanel) drawRename() {
	if p.renamePath == "" {
		return
	}
	rl.DrawRectangle(0, 0, viewW, viewH, rl.NewColor(0, 0, 0, 178))
	drawCutPanel(rl.NewRectangle(393, 292, 813, 267), 14, rl.NewColor(18, 19, 23, 255), captureAccent, 2)
	drawText("Guardar captura", 430, 317, 31, dspColor.text)
	p.rename.draw(captureRenameRect, "Nombre de archivo", true)
	drawText(strings.ToUpper(filepath.Ext(p.renamePath)), 1146, 393, 17, dspColor.muted)
	if p.renameError != "" {
		drawText(ellipsis(p.renameError, 80), 430, 445, 16, dspColor.amber)
	}
	captureButton(captureKeepRect, "Conservar sugerido", false, true, 17)
	captureButton(captureSaveRect, "Guardar", true, true, 20)
}
