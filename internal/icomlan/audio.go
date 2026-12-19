package icomlan

import (
	"context"
	"github.com/LuislopezMartinez/IC-RADIO/internal/audioopus"
	"time"
)

const audioHeaderSize = 24

// RXAudio delivers current mono PCM at 48 kHz. Blocks are dropped when the
// consumer falls behind so an unavailable speaker cannot delay CI-V.
func (c *Client) RXAudio() <-chan []float32 { return c.audio }

func decodeRXAudio(packet []byte) []float32 {
	if len(packet) <= audioHeaderSize || little.Uint16(packet[4:6]) != 0 {
		return nil
	}
	payload := packet[audioHeaderSize:]
	if len(payload)%2 != 0 || int(big.Uint16(packet[22:24])) != len(payload) {
		return nil
	}
	samples := make([]float32, len(payload)/2)
	for i := range samples {
		samples[i] = float32(int16(little.Uint16(payload[2*i:]))) / 32768
	}
	return samples
}

type txPCMBlock struct {
	pcm          []byte
	transmission chan error
	ctx          context.Context
}

// Keep at most two frames queued. A slow audio socket should lose the oldest
// audio rather than either delaying CI-V or playing a backlog after PTT.
func (c *Client) queueTXAudio(block txPCMBlock) {
	select {
	case c.txPCM <- block:
		return
	default:
	}
	select {
	case <-c.txPCM:
	default:
	}
	c.txPCM <- block
}

func (c *Client) receiveAudio(ctx context.Context, link *udpLink, sampleRate uint32, opus *audioopus.Codec) {
	// Audio can start as soon as Ready is sent, without its own Ready reply.
	if err := link.probe(ctx, 3, 0, 4); err != nil {
		return
	}
	if err := link.send(link.packet(headerSize, 6, 1)); err != nil {
		return
	}
	c.mu.Lock()
	c.state.AudioReady = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.state.AudioReady = false
		c.mu.Unlock()
	}()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	var lastSeq uint16
	var txSeq uint16
	var lastAudio time.Time
	var interpolator rxInterpolator
	var lastTransmission chan error
	for {
		select {
		case <-ctx.Done():
			return
		case block := <-c.txPCM:
			if block.ctx.Err() != nil {
				continue
			}
			var err error
			sent := false
			if opus != nil {
				if lastTransmission != block.transmission {
					lastTransmission = block.transmission
					opus.ResetEncoder()
				}
				err = opus.Encode(block.pcm, func(packet []byte) error {
					sent = true
					return sendOpusAudio(link, packet, &txSeq)
				})
			} else {
				err, sent = sendTXAudio(link, block.pcm, &txSeq), true
			}
			if err != nil {
				return
			}
			if sent {
				c.mu.Lock()
				c.state.TXAudioAt = time.Now()
				c.mu.Unlock()
			}
		case now := <-tick.C:
			if err := link.keepAlive(now); err != nil {
				return
			}
		case d := <-link.incoming:
			packet, err := link.receive(d)
			if err != nil {
				return
			}
			if len(packet) < audioHeaderSize {
				continue
			}
			seq, now := little.Uint16(packet[6:]), time.Now()
			if now.Sub(lastAudio) < time.Second && int16(seq-lastSeq) <= 0 {
				continue
			}
			var samples []float32
			if opus != nil {
				decoded, err := opus.Decode(opusAudioPayload(packet))
				if err != nil {
					continue
				}
				samples = audioopus.Floats(decoded)
			} else {
				samples = decodeRXAudio(packet)
			}
			if len(samples) == 0 {
				continue
			}
			if sampleRate == mk2Rate {
				if now.Sub(lastAudio) > 100*time.Millisecond {
					interpolator = rxInterpolator{}
				}
				samples = interpolator.convert(samples)
			}
			lastSeq, lastAudio = seq, now
			select {
			case c.audio <- samples:
			default:
				select {
				case <-c.audio:
				default:
				}
				c.audio <- samples
			}
		}
	}
}
