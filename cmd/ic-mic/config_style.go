package main

import (
	"time"

	rl "github.com/gen2brain/raylib-go/raylib"
)

var (
	configAccent     = rl.NewColor(116, 218, 228, 255)
	configText       = rl.NewColor(239, 248, 253, 255)
	configMuted      = rl.NewColor(165, 185, 202, 255)
	configEdge       = rl.NewColor(54, 72, 89, 255)
	configMouse      rl.Vector2
	configPress      rl.Vector2
	configPressUntil time.Time
	drawingConfig    bool
)

func drawConfigCard(r rl.Rectangle) {
	rl.DrawRectangleRounded(r, .055, 8, rl.NewColor(16, 23, 33, 255))
	rl.DrawRectangleRoundedLinesEx(r, .055, 8, 1, configEdge)
}

func drawConfigButton(r rl.Rectangle, label string, selected, enabled, primary bool) {
	fill := rl.NewColor(29, 41, 54, 255)
	edge, ink := configEdge, configText
	pressed := false
	if !enabled {
		fill, edge, ink = rl.NewColor(20, 28, 38, 255), rl.NewColor(42, 55, 68, 255), rl.NewColor(124, 142, 158, 255)
	} else {
		if selected || primary {
			fill, edge = rl.NewColor(21, 64, 76, 255), configAccent
		}
		pressed = time.Now().Before(configPressUntil) && rl.CheckCollisionPointRec(configPress, r)
		if rl.CheckCollisionPointRec(configMouse, r) || pressed {
			pressed = pressed || rl.IsMouseButtonDown(rl.MouseLeftButton)
			fill = mix(fill, configAccent, .21)
			edge = configAccent
			if pressed {
				r.Y += 2
				fill, ink = configAccent, rl.NewColor(9, 31, 40, 255)
			}
		}
	}
	rl.DrawRectangleRounded(r, .24, 8, fill)
	rl.DrawRectangleRoundedLinesEx(r, .24, 8, 1.4, edge)
	if selected && enabled && !pressed {
		rl.DrawRectangleRec(rl.NewRectangle(r.X+10, r.Y+r.Height-5, r.Width-20, 2), configAccent)
	}
	drawConsoleText(semiboldFont, label, r, 18, ink)
}

func drawConfigStatus(x, y int32, label string, tint rl.Color) {
	rl.DrawCircle(x+5, y+11, 5, tint)
	drawText(label, x+19, y, 17, tint)
}

var configConnectionCard = rl.NewRectangle(36, 91, 1528, 214)
