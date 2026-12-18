package icomlan

import (
	"bytes"
	"math"
	"testing"
)

func TestTXDecimatorRejectsAliasingAndKeepsBlockContinuity(t *testing.T) {
	testTone := func(hz float64) []byte {
		var pcm []byte
		for i := range 960 {
			sample := int16(14000 * math.Sin(2*math.Pi*hz*float64(i)/dspRate))
			pcm = little.AppendUint16(pcm, uint16(sample))
		}
		return pcm
	}
	energy := func(pcm []byte) float64 {
		var squares float64
		for i := 40; i < len(pcm); i += 2 {
			sample := float64(int16(little.Uint16(pcm[i:])))
			squares += sample * sample
		}
		return squares
	}
	voice, high := testTone(1000), testTone(11000)
	var whole, split, highBand txDecimator
	want := whole.convert(voice)
	got := append(split.convert(voice[:154]), split.convert(voice[154:])...)
	if len(want) != 640 || !bytes.Equal(got, want) {
		t.Fatal("decimator depends on microphone block boundaries")
	}
	if voiceEnergy := energy(want); voiceEnergy < 2e10 || energy(highBand.convert(high)) > voiceEnergy/100 {
		t.Fatal("passband or antialias filtering is incorrect")
	}
}
