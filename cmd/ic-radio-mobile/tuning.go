package main

import (
	"fmt"
	"math"
)

const (
	detentAngle = math.Pi / 18
	maxDialHz   = 99999999
)

type tuningDial struct {
	hz        int64
	step      int64
	previous  float64
	remainder float64
	rotation  float64
	hasAngle  bool
}

func (d *tuningDial) begin(angle float64) {
	d.previous = angle
	d.remainder = 0
	d.hasAngle = true
}

func (d *tuningDial) drag(angle float64) {
	if !d.hasAngle {
		d.begin(angle)
		return
	}
	d.remainder += math.Remainder(angle-d.previous, 2*math.Pi)
	d.previous = angle
	ticks := int64(d.remainder / detentAngle)
	d.remainder -= float64(ticks) * detentAngle
	d.rotation = math.Remainder(d.rotation+float64(ticks)*detentAngle, 2*math.Pi)
	d.hz = min(max(d.hz+ticks*d.step, 0), maxDialHz)
}

func (d tuningDial) display() string {
	return fmt.Sprintf("%02d.%03d.%03d", d.hz/1000000, d.hz/1000%1000, d.hz%1000)
}

func (d tuningDial) stepLabel() string {
	if d.step >= 1000000 {
		return fmt.Sprintf("PASO %d MHz", d.step/1000000)
	}
	if d.step >= 1000 {
		return fmt.Sprintf("PASO %d kHz", d.step/1000)
	}
	return fmt.Sprintf("PASO %d Hz", d.step)
}
