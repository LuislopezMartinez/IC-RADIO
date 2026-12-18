// Package audioopus codes 20 ms frames of mono 48 kHz audio.
package audioopus

import (
	"encoding/binary"
	"errors"
)

const (
	Rate         = 48000
	FrameSamples = Rate / 50
	FrameBytes   = FrameSamples * 2
	MaxPacket    = 1275
)

var errUnavailable = errors.New("libopus no disponible")

type backend interface {
	encode([]int16, []byte) int
	decode([]byte, []int16) int
	resetEncoder()
	resetDecoder()
	close()
}

type Codec struct {
	backend backend
	pending [FrameSamples]int16
	count   int
}

func New() (*Codec, error) {
	b, err := newBackend()
	if err != nil {
		return nil, err
	}
	return &Codec{backend: b}, nil
}

func (c *Codec) Close() { c.backend.close() }

func (c *Codec) ResetEncoder() {
	c.count = 0
	c.backend.resetEncoder()
}

func (c *Codec) ResetDecoder() { c.backend.resetDecoder() }

// Encode accepts arbitrary S16LE blocks and emits complete Opus packets.
func (c *Codec) Encode(pcm []byte, write func([]byte) error) error {
	if len(pcm)%2 != 0 {
		return errors.New("bloque PCM impar")
	}
	var packet [MaxPacket]byte
	for len(pcm) > 0 {
		n := min(len(pcm)/2, FrameSamples-c.count)
		for i := range n {
			c.pending[c.count+i] = int16(binary.LittleEndian.Uint16(pcm[2*i:]))
		}
		c.count += n
		pcm = pcm[2*n:]
		if c.count == FrameSamples {
			encoded := c.backend.encode(c.pending[:], packet[:])
			c.count = 0
			if encoded <= 0 || encoded > len(packet) {
				return errors.New("error al codificar Opus")
			}
			if err := write(packet[:encoded]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Codec) Decode(packet []byte) ([]int16, error) {
	if len(packet) == 0 || len(packet) > MaxPacket {
		return nil, errors.New("tamaño de trama Opus inválido")
	}
	samples := make([]int16, FrameSamples)
	if c.backend.decode(packet, samples) != FrameSamples {
		return nil, errors.New("trama Opus inválida o de duración diferente de 20 ms")
	}
	return samples, nil
}

func Floats(samples []int16) []float32 {
	out := make([]float32, len(samples))
	for i, value := range samples {
		out[i] = float32(value) / 32768
	}
	return out
}
