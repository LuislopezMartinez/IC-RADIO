package icomlan

import (
	"context"
	"errors"
	"time"
)

type txRequest struct {
	ctx    context.Context
	blocks <-chan []byte
	done   chan error
	err    error
}

func (c *Client) Transmit(ctx context.Context, blocks <-chan []byte) error {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil
	case <-c.done:
		return errors.New("sesión Icom cerrada")
	case <-timer.C:
		return errors.New("el micrófono no entrega audio")
	case pcm, ok := <-blocks:
		if !ok || len(pcm) == 0 {
			return errors.New("el micrófono no entrega audio")
		}
	}
	request := txRequest{ctx: ctx, blocks: blocks, done: make(chan error, 1)}
	select {
	case <-ctx.Done():
		return nil
	case <-c.done:
		return errors.New("sesión Icom cerrada")
	case c.tx <- request:
	}
	select {
	case err := <-request.done:
		return err
	case <-c.done:
		return errors.New("sesión Icom cerrada durante el PTT")
	}
}

func sendTXAudio(link *udpLink, pcm []byte, audioSeq *uint16) error {
	const maxPayload = 1364
	for len(pcm) >= 2 {
		size := min(len(pcm)&^1, maxPayload)
		link.seq++
		packet := link.packet(audioHeaderSize+size, 0, link.seq)
		little.PutUint16(packet[16:18], 0x0080)
		if size == 160 {
			little.PutUint16(packet[16:18], 0x9781)
		}
		big.PutUint16(packet[18:20], *audioSeq)
		big.PutUint16(packet[22:24], uint16(size))
		copy(packet[audioHeaderSize:], pcm[:size])
		if err := link.send(packet); err != nil {
			return err
		}
		(*audioSeq)++
		pcm = pcm[size:]
	}
	return nil
}
