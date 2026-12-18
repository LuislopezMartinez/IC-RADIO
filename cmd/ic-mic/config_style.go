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
	body, ink := drawConfigControl(r, selected, enabled, primary)
	drawConsoleText(semiboldFont, label, body, 18, ink)
}

func drawConfigControl(r rl.Rectangle, selected, enabled, primary bool) (rl.Rectangle, rl.Color) {
	fill, edge, ink := rl.NewColor(27, 38, 50, 255), configEdge, configText
	line := float32(1.25)
	body := r
	hover := rl.CheckCollisionPointRec(configMouse, r)
	pressOrigin := rl.CheckCollisionPointRec(configPress, r)
	pressed := enabled && pressOrigin &&
		(time.Now().Before(configPressUntil) || hover && rl.IsMouseButtonDown(rl.MouseLeftButton))
	switch {
	case !enabled:
		fill, edge, ink = rl.NewColor(18, 24, 33, 255), rl.NewColor(39, 49, 61, 255), rl.NewColor(108, 126, 145, 255)
	case pressed:
		fill, edge, ink = configAccent, configAccent, rl.NewColor(9, 31, 40, 255)
		body.Y += 3
		body.Height -= 3
		line = 2
	case selected:
		fill, edge = rl.NewColor(22, 65, 77, 255), configAccent
		line = 2
	case primary:
		fill, edge = rl.NewColor(26, 48, 62, 255), rl.NewColor(83, 171, 184, 255)
	}
	if enabled && hover && !pressed {
		fill, edge = mix(fill, configAccent, .14), configAccent
	}
	rl.DrawRectangleRounded(r, .22, 8, rl.NewColor(13, 20, 28, 255))
	rl.DrawRectangleRounded(body, .22, 8, fill)
	rl.DrawRectangleRoundedLinesEx(body, .22, 8, line, edge)
	if selected && enabled && !pressed {
		rl.DrawRectangleRec(rl.NewRectangle(r.X+12, r.Y+r.Height-5, r.Width-24, 3), configAccent)
	}
	return body, ink
}

func drawConfigStatus(x, y int32, label string, tint rl.Color) {
	rl.DrawCircle(x+5, y+11, 5, tint)
	drawText(label, x+19, y, 17, tint)
}

var configConnectionCard = rl.NewRectangle(36, 96, 1528, 210)

const configFieldLabelY = 151

func drawConfigConnectionDivider() {
	rl.DrawLine(64, 236, 1536, 236, configEdge)
}
