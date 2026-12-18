package main

import "testing"

func TestRemoteIPDialSelectsDigitAcrossSeparatorsAndMargins(t *testing.T) {
	for _, hz := range []int64{7074000, 14074000} {
		for _, glyph := range splitFrequencyGlyphs(hz) {
			center := glyph.cell.X + glyph.cell.Width/2
			got := nearestSplitDigit(hz, center)
			if got == 0 || glyph.step != 0 && got != glyph.step {
				t.Fatalf("frequency %d, glyph %q: selected %d", hz, glyph.text, got)
			}
		}
		if got := nearestSplitDigit(hz, rxDial.X); got != splitFrequencyGlyphs(hz)[0].step {
			t.Fatalf("frequency %d, left margin: selected %d", hz, got)
		}
		if got := nearestSplitDigit(hz, rxDial.X+rxDial.Width-1); got != 1 {
			t.Fatalf("frequency %d, right margin: selected %d", hz, got)
		}
	}
}
