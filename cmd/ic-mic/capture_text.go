package main

import (
	"slices"
	"unicode"

	rl "github.com/gen2brain/raylib-go/raylib"
)

type captureTextField struct {
	text           []rune
	cursor, anchor int
	first          int
}

func (f *captureTextField) set(text string, selectAll bool) {
	f.text = []rune(text)
	f.cursor, f.anchor, f.first = len(f.text), len(f.text), 0
	if selectAll {
		f.anchor = 0
	}
}

func (f *captureTextField) selection() (int, int) {
	return min(f.cursor, f.anchor), max(f.cursor, f.anchor)
}

func (f *captureTextField) move(at int, extend bool) {
	f.cursor = max(0, min(len(f.text), at))
	if !extend {
		f.anchor = f.cursor
	}
}

func (f *captureTextField) replace(start, end int, insert []rune) bool {
	if start == end && len(insert) == 0 {
		return false
	}
	f.text = slices.Replace(f.text, start, end, insert...)
	f.move(start+len(insert), false)
	return true
}

func (f *captureTextField) word(direction int) int {
	at := f.cursor
	switch direction {
	case -1:
		for at > 0 && unicode.IsSpace(f.text[at-1]) {
			at--
		}
		for at > 0 && !unicode.IsSpace(f.text[at-1]) {
			at--
		}
	case 1:
		for at < len(f.text) && !unicode.IsSpace(f.text[at]) {
			at++
		}
		for at < len(f.text) && unicode.IsSpace(f.text[at]) {
			at++
		}
	}
	return at
}

func (f *captureTextField) key(key int32, ctrl, extend bool) bool {
	start, end := f.selection()
	switch key {
	case rl.KeyA:
		if ctrl {
			f.anchor, f.cursor = 0, len(f.text)
		}
	case rl.KeyC, rl.KeyX:
		if ctrl && start != end {
			rl.SetClipboardText(string(f.text[start:end]))
			if key == rl.KeyX {
				return f.replace(start, end, nil)
			}
		}
	case rl.KeyLeft:
		to := f.cursor - 1
		if ctrl {
			to = f.word(-1)
		}
		if !extend && start != end {
			to = start
		}
		f.move(to, extend)
	case rl.KeyRight:
		to := f.cursor + 1
		if ctrl {
			to = f.word(1)
		}
		if !extend && start != end {
			to = end
		}
		f.move(to, extend)
	case rl.KeyHome:
		f.move(0, extend)
	case rl.KeyEnd:
		f.move(len(f.text), extend)
	case rl.KeyBackspace:
		if start == end {
			start = max(0, start-1)
			if ctrl {
				start = f.word(-1)
			}
		}
		return f.replace(start, end, nil)
	case rl.KeyDelete:
		if start == end {
			end = min(len(f.text), end+1)
			if ctrl {
				end = f.word(1)
			}
		}
		return f.replace(start, end, nil)
	}
	return false
}

func (f *captureTextField) update() bool {
	ctrl, extend := ctrlDown() && !altDown(), shiftDown()
	changed := false
	for key := rl.GetKeyPressed(); key != 0; key = rl.GetKeyPressed() {
		if f.key(key, ctrl, extend) {
			changed = true
		}
	}
	for _, key := range []int32{rl.KeyLeft, rl.KeyRight, rl.KeyBackspace, rl.KeyDelete} {
		if rl.IsKeyPressedRepeat(key) && f.key(key, ctrl, extend) {
			changed = true
		}
	}
	var typed []rune
	if ctrl && rl.IsKeyPressed(rl.KeyV) {
		typed = []rune(rl.GetClipboardText())
	}
	for c := rl.GetCharPressed(); c != 0; c = rl.GetCharPressed() {
		if !ctrl {
			typed = append(typed, rune(c))
		}
	}
	typed = slices.DeleteFunc(typed, unicode.IsControl)
	if len(typed) == 0 {
		return changed
	}
	start, end := f.selection()
	return f.replace(start, end, typed[:min(len(typed), max(0, 180-len(f.text)+(end-start)))]) || changed
}

const captureTextSize = 21

func captureTextWidth(text []rune) float32 {
	return rl.MeasureTextEx(interfaceFont(captureTextSize), string(text), captureTextSize, fontSpacing(captureTextSize)).X
}

func (f *captureTextField) click(r rl.Rectangle, mouseX float32) {
	first, end := f.window(r.Width - 28)
	for at := first; at < end; at++ {
		left, right := captureTextWidth(f.text[first:at]), captureTextWidth(f.text[first:at+1])
		if mouseX-r.X-14 < (left+right)/2 {
			f.move(at, shiftDown())
			return
		}
	}
	f.move(end, shiftDown())
}

func (f *captureTextField) window(width float32) (int, int) {
	f.first = min(f.first, f.cursor)
	for f.first < f.cursor && captureTextWidth(f.text[f.first:f.cursor]) > width {
		f.first++
	}
	end := f.first
	for end < len(f.text) && captureTextWidth(f.text[f.first:end+1]) <= width {
		end++
	}
	return f.first, end
}

func (f *captureTextField) draw(r rl.Rectangle, placeholder string, focused bool) {
	edge := dspColor.border
	if focused {
		edge = captureAccent
	}
	drawCutPanel(r, 5, rl.NewColor(16, 18, 22, 255), edge, 1.5)
	x, y := r.X+14, r.Y+(r.Height-captureTextSize)/2
	first, end := f.window(r.Width - 28)
	if len(f.text) == 0 && !focused {
		drawTextAtSize(placeholder, int32(x), int32(y), captureTextSize, dspColor.muted)
	}
	if focused {
		start, stop := f.selection()
		start, stop = max(start, first), min(stop, end)
		if start < stop {
			left := captureTextWidth(f.text[first:start])
			right := captureTextWidth(f.text[first:stop])
			rl.DrawRectangleRec(rl.NewRectangle(x+left, y-2, right-left, captureTextSize+4), rl.NewColor(22, 93, 103, 255))
		}
	}
	drawTextAtSize(string(f.text[first:end]), int32(x), int32(y), captureTextSize, dspColor.text)
	if focused {
		caret := x + captureTextWidth(f.text[first:f.cursor])
		rl.DrawLineEx(rl.NewVector2(caret, y-2), rl.NewVector2(caret, y+captureTextSize+2), 1.5, captureAccent)
	}
}
