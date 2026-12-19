package icomlan

import (
	"bytes"
	"context"
	"math"
	"testing"
)

func TestRemoteTXQueueKeepsRecentFrames(t *testing.T) {
	c := Client{txPCM: make(chan txPCMBlock, 2)}
	for value := range byte(4) {
		c.queueTXAudio(txPCMBlock{pcm: []byte{value}, ctx: context.Background()})
	}
	for _, want := range []byte{2, 3} {
		if got := (<-c.txPCM).pcm[0]; got != want {
			t.Fatalf("queued frame %d; want %d", got, want)
		}
	}
}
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

func TestMK2TXVoicePassbandDoesNotRequireGainCompensation(t *testing.T) {
	for _, hz := range []float64{300, 1000, 2400, 3600} {
		var reference []byte
		for i := range dspRate / 10 {
			reference = little.AppendUint16(reference, uint16(int16(12000*math.Sin(2*math.Pi*hz*float64(i)/dspRate))))
		}
		var filter txDecimator
		pcm := filter.convert(reference)
		var input, output float64
		for i := 80; i < len(pcm)/2; i++ {
			in := float64(int16(little.Uint16(reference[2*i*rateRatio:])))
			out := float64(int16(little.Uint16(pcm[2*i:])))
			input += in * in
			output += out * out
		}
		if db := 10 * math.Log10(output/input); math.Abs(db) > .15 {
			t.Fatalf("%.0f Hz: gain %.2f dB", hz, db)
		}
	}
}
