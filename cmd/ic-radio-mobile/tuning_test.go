package main

import (
	"math"
	"testing"
)

func TestEncoderWrapKeepsDirection(t *testing.T) {
	dial := tuningDial{hz: 14074000, step: 1000}
	dial.begin(170 * math.Pi / 180)
	dial.drag(-179 * math.Pi / 180)
	if got := dial.display(); got != "14.075.000" {
		t.Fatalf("clockwise crossing: got %s", got)
	}

	dial.step = 100
	dial.begin(-179 * math.Pi / 180)
	dial.drag(170 * math.Pi / 180)
	if got := dial.display(); got != "14.074.900" {
		t.Fatalf("counterclockwise crossing at the new step: got %s", got)
	}
}

func TestEncoderAccumulatesSmallMoves(t *testing.T) {
	dial := tuningDial{hz: 14074000, step: 10}
	dial.begin(0)
	dial.drag(detentAngle * 0.6)
	if dial.hz != 14074000 {
		t.Fatalf("partial movement changed dial frequency to %d Hz", dial.hz)
	}
	dial.drag(detentAngle * 1.2)
	if dial.hz != 14074010 {
		t.Fatalf("accumulated movement changed dial frequency to %d Hz", dial.hz)
	}
}
