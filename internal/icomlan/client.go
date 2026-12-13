package icomlan

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

type Config struct {
	Host, Username, Password string
	Port                     uint16
	Address                  byte
}

type State struct {
	Frequency                 int64
	Connecting, Ready, Tuning bool
	Message                   string
}

type Client struct {
	cancel context.CancelFunc
	done   chan struct{}
	tune   chan int64
	mu     sync.Mutex
	state  State
}

func Connect(cfg Config) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{cancel: cancel, done: make(chan struct{}), tune: make(chan int64, 1), state: State{Connecting: true}}
	go func() {
		defer close(c.done)
		err := c.run(ctx, cfg)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.state = State{}
		if err != nil && ctx.Err() == nil {
			c.state.Message = err.Error()
		}
	}()
	return c
}

func (c *Client) Close() {
	c.cancel()
	<-c.done
}

func (c *Client) Snapshot() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Client) Tune(hz int64) bool {
	if !civ.CanTune(hz) {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.state.Ready || c.state.Tuning {
		return false
	}
	c.state.Tuning = true
	c.state.Message = ""
	c.tune <- hz
	return true
}

func (c *Client) run(ctx context.Context, cfg Config) error {
	if !ValidCredential(cfg.Username) || !ValidCredential(cfg.Password) {
		return errors.New("introduce las credenciales de red de la emisora")
	}
	peer, localIP, err := routedIPv4(ctx, cfg.Host, cfg.Port)
	if err != nil {
		return fmt.Errorf("dirección de la emisora: %w", err)
	}
	link, err := openLink(localIP)
	if err != nil {
		return err
	}
	control := controlSession{udpLink: link}
	link.peer = peer
	defer link.close()
	if err := link.handshake(ctx); err != nil {
		return fmt.Errorf("puerto de control Icom: %w", err)
	}
	serial, err := openLink(localIP)
	if err != nil {
		return err
	}
	defer serial.close()
	audio, err := openLink(localIP)
	if err != nil {
		return err
	}
	defer audio.close()
	port, err := control.negotiate(ctx, cfg, serial, audio)
	if control.token[2] != 0 || control.token[3] != 0 || control.token[4] != 0 || control.token[5] != 0 {
		defer func() { _ = control.updateToken(1) }()
	}
	if err != nil {
		return err
	}
	serial.peer = netip.AddrPortFrom(peer.Addr(), port)
	if err := serial.handshake(ctx); err != nil {
		return fmt.Errorf("puerto CI-V %d: %w", port, err)
	}
	stream := civStream{udpLink: serial, address: cfg.Address}
	defer func() { _ = stream.openClose(0) }()
	return c.poll(ctx, &control, &stream)
}

type civStream struct {
	*udpLink
	address byte
	seq     uint16
}

func (s *civStream) wrap(size int, marker byte, payload []byte) error {
	p := s.packet(size, 0, 0)
	p[16] = marker
	little.PutUint16(p[17:], uint16(len(payload)))
	big.PutUint16(p[19:], s.seq)
	s.seq++
	copy(p[21:], payload)
	return s.tracked(p)
}

func (s *civStream) openClose(action byte) error {
	return s.wrap(22, 0xc0, []byte{action})
}

func (s *civStream) command(command byte, args ...byte) error {
	frame := append([]byte{0xfe, 0xfe, s.address, 0xe0, command}, args...)
	frame = append(frame, 0xfd)
	return s.wrap(21+len(frame), 0xc1, frame)
}

func (s *civStream) reply(packet []byte) []byte {
	if len(packet) < 27 || packet[16] != 0xc1 || int(little.Uint16(packet[17:])) != len(packet)-21 {
		return nil
	}
	frame := packet[21:]
	if frame[0] != 0xfe || frame[1] != 0xfe || (frame[2] != 0xe0 && frame[2] != 0) ||
		frame[3] != s.address || frame[len(frame)-1] != 0xfd {
		return nil
	}
	return frame[4 : len(frame)-1]
}

func (c *Client) poll(ctx context.Context, control *controlSession, stream *civStream) error {
	if err := stream.openClose(4); err != nil {
		return err
	}
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	renew := time.NewTicker(time.Minute)
	defer renew.Stop()
	lastFrequency := time.Now()
	var target int64
	var pendingTune int64
	var waitForRead, waitForAck, tuneDeadline time.Time
	var lastSeq uint16
	var haveSeq, gotFrequency, triedAlternateOpen bool
	if err := stream.command(3); err != nil {
		return err
	}
	waitForRead = time.Now().Add(400 * time.Millisecond)
	for {
		now := time.Now()
		if pendingTune != 0 && !now.Before(waitForRead) {
			target, pendingTune = pendingTune, 0
			waitForAck, tuneDeadline = now.Add(500*time.Millisecond), now.Add(2*time.Second)
			if err := stream.command(5, civ.EncodeFrequency(target)...); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-renew.C:
			if err := control.updateToken(5); err != nil {
				return err
			}
		case now := <-tick.C:
			if target != 0 && !now.Before(tuneDeadline) {
				c.finishTune("La emisora no confirmó la frecuencia solicitada")
				target = 0
			}
			if now.Sub(lastFrequency) > 5*time.Second {
				return errors.New("la emisora dejó de responder a la lectura de frecuencia CI-V")
			}
			if !gotFrequency && !triedAlternateOpen && now.Sub(lastFrequency) >= 1200*time.Millisecond {
				triedAlternateOpen = true
				if err := stream.openClose(5); err != nil {
					return err
				}
			}
			if err := control.keepAlive(now); err != nil {
				return err
			}
			if err := stream.keepAlive(now); err != nil {
				return err
			}
			if pendingTune == 0 && !now.Before(waitForRead) && !now.Before(waitForAck) {
				if err := stream.command(3); err != nil {
					return err
				}
				waitForRead = now.Add(400 * time.Millisecond)
			}
		case hz := <-c.tune:
			pendingTune = hz
		case d := <-control.incoming:
			p, err := control.receive(d)
			if err != nil {
				return err
			}
			if len(p) == 0x50 && (p[64] != 0 || little.Uint32(p[48:52]) != 0) {
				return errors.New("la emisora cerró la sesión Icom")
			}
			if len(p) == 0x40 && p[21] == 5 && little.Uint32(p[48:52]) != 0 {
				return errors.New("la emisora rechazó la renovación de sesión")
			}
		case d := <-stream.incoming:
			p, err := stream.receive(d)
			if err != nil {
				return err
			}
			reply := stream.reply(p)
			if len(reply) == 0 {
				continue
			}
			seq := little.Uint16(p[6:])
			if haveSeq && int16(seq-lastSeq) <= 0 {
				continue
			}
			lastSeq, haveSeq = seq, true
			if len(reply) == 1 && target != 0 && !waitForAck.IsZero() {
				switch reply[0] {
				case 0xfa:
					c.finishTune("La emisora rechazó la frecuencia solicitada")
					target = 0
					waitForAck = time.Time{}
				case 0xfb:
					waitForAck = time.Time{}
				}
			}
			if len(reply) == 6 && (reply[0] == 3 || reply[0] == 0) {
				if reply[0] == 3 {
					waitForRead = time.Time{}
				}
				hz, valid := civ.DecodeFrequency(reply[1:])
				if valid {
					lastFrequency, gotFrequency = time.Now(), true
					c.mu.Lock()
					c.state.Frequency, c.state.Ready, c.state.Connecting = hz, true, false
					if target == hz && reply[0] == 3 {
						target, c.state.Tuning = 0, false
						waitForAck = time.Time{}
					}
					c.mu.Unlock()
				}
			}
		}
	}
}

func (c *Client) finishTune(message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Tuning, c.state.Message = false, message
}
