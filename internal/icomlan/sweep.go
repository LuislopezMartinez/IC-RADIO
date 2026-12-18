package icomlan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

// Private extension on the authenticated bridge control channel.
const sweepPacket uint16 = 0x7f01
const sweepHeader = 21

var sweepID atomic.Uint32

type sweepRequest struct {
	id      uint32
	ctx     context.Context
	request swr.Request
	reports chan swr.Report
}

func (c *Client) Sweep(ctx context.Context, request swr.Request, report func(swr.Report)) error {
	if state := c.Snapshot(); !state.Ready || !state.USBBridge || !state.BridgeSWR {
		return errors.New("Barrido de ROE no disponible en este servidor")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r := sweepRequest{sweepID.Add(1), ctx, request, make(chan swr.Report, 4)}
	select {
	case c.sweeps <- r:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return errors.New("Sesión Icom cerrada")
	}
	timeout := time.NewTimer(65 * time.Second)
	defer timeout.Stop()
	canceled := ctx.Done()
	for {
		select {
		case <-canceled:
			canceled = nil
			timeout.Reset(6 * time.Second)
		case <-timeout.C:
			return errors.New("No llegó la confirmación final del servidor")
		case <-c.done:
			return errors.New("Se perdió la conexión durante el barrido")
		case update := <-r.reports:
			report(update)
			if update.Final {
				return nil
			}
		}
	}
}

func sendSweepPacket(link *udpLink, action byte, id uint32, data []byte) error {
	p := link.packet(sweepHeader+len(data), sweepPacket, 0)
	p[16] = action
	big.PutUint32(p[17:21], id)
	copy(p[sweepHeader:], data)
	return link.send(p)
}

type clientSweep struct {
	sweepRequest
	last     []byte
	cancelAt time.Time
}

func (s *clientSweep) send(link *udpLink) error {
	if s.reports == nil {
		return nil
	}
	if s.ctx.Err() != nil {
		if s.cancelAt.IsZero() {
			s.cancelAt = time.Now()
		} else if time.Since(s.cancelAt) > 6*time.Second {
			*s = clientSweep{}
			return nil
		}
		return sendSweepPacket(link, 2, s.id, nil)
	}
	data, err := json.Marshal(s.request)
	if err != nil {
		return err
	}
	return sendSweepPacket(link, 1, s.id, data)
}

func (s *clientSweep) receive(p []byte) {
	if s.reports == nil || len(p) <= sweepHeader || p[16] != 3 || big.Uint32(p[17:21]) != s.id ||
		bytes.Equal(s.last, p[sweepHeader:]) {
		return
	}
	var report swr.Report
	if json.Unmarshal(p[sweepHeader:], &report) != nil {
		return
	}
	s.last = append(s.last[:0], p[sweepHeader:]...)
	select {
	case s.reports <- report:
	default:
		select {
		case <-s.reports:
		default:
		}
		s.reports <- report
	}
	if report.Final {
		*s = clientSweep{}
	}
}
