package icomlan

import "math"

const (
	dspRate        = 48000
	mk2Rate        = 16000
	rateRatio      = dspRate / mk2Rate
	txFilterLength = 47
)

// Low-pass at 7 kHz before decimation to keep out-of-band audio from aliasing.
var txFilter = func() [txFilterLength]float64 {
	const cutoff = 7000.0 / dspRate
	var taps [txFilterLength]float64
	var sum float64
	for i := range taps {
		x := float64(i - txFilterLength/2)
		coefficient := 2 * cutoff
		if x != 0 {
			coefficient = math.Sin(2*math.Pi*cutoff*x) / (math.Pi * x)
		}
		taps[i] = coefficient * (.54 - .46*math.Cos(2*math.Pi*float64(i)/(txFilterLength-1)))
		sum += taps[i]
	}
	for i := range taps {
		taps[i] /= sum
	}
	return taps
}()

type txDecimator struct {
	history     [txFilterLength]float64
	next, phase int
}

func (d *txDecimator) convert(pcm []byte) []byte {
	out := make([]byte, 0, 2*((len(pcm)/2+d.phase)/rateRatio))
	for len(pcm) >= 2 {
		d.history[d.next] = float64(int16(little.Uint16(pcm)))
		d.next = (d.next + 1) % len(d.history)
		pcm = pcm[2:]
		d.phase++
		if d.phase != rateRatio {
			continue
		}
		d.phase = 0
		var value float64
		for i, tap := range txFilter {
			value += d.history[(d.next+i)%len(d.history)] * tap
		}
		sample := int16(max(-32768, min(32767, math.Round(value))))
		out = little.AppendUint16(out, uint16(sample))
	}
	return out
}

type rxInterpolator struct {
	previous float32
	ready    bool
}

func (r *rxInterpolator) convert(samples []float32) []float32 {
	out := make([]float32, 0, len(samples)*rateRatio)
	for _, sample := range samples {
		if !r.ready {
			r.previous, r.ready = sample, true
		}
		delta := (sample - r.previous) / rateRatio
		out = append(out, r.previous+delta, sample-delta, sample)
		r.previous = sample
	}
	return out
}
