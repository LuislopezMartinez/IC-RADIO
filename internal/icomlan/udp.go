package icomlan

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"time"
)

const (
	headerSize    = 16
	packetTimeout = 3 * time.Second
)

var little = binary.LittleEndian
var big = binary.BigEndian

type datagram struct {
	data []byte
	from netip.AddrPort
	err  error
}

// All protocol state and writes belong to the session goroutine.
type udpLink struct {
	conn             *net.UDPConn
	incoming         chan datagram
	stop             chan struct{}
	peer             netip.AddrPort
	localID, radioID [4]byte
	seq, pingSeq     uint16
	sent             [64][]byte
}

func openLink(localIP net.IP) (*udpLink, error) {
	return listenLink(&net.UDPAddr{IP: localIP})
}

func listenLink(address *net.UDPAddr) (*udpLink, error) {
	conn, err := net.ListenUDP("udp4", address)
	if err != nil {
		return nil, err
	}
	l := &udpLink{conn: conn, incoming: make(chan datagram, 32), stop: make(chan struct{})}
	if _, err := rand.Read(l.localID[:]); err != nil {
		conn.Close()
		return nil, err
	}
	go l.read()
	return l, nil
}

func (l *udpLink) read() {
	var buf [2048]byte
	for {
		n, from, err := l.conn.ReadFromUDPAddrPort(buf[:])
		select {
		case l.incoming <- datagram{append([]byte(nil), buf[:n]...), from, err}:
		case <-l.stop:
			return
		}
		if err != nil {
			return
		}
	}
}

func (l *udpLink) localPort() uint32 { return uint32(l.conn.LocalAddr().(*net.UDPAddr).Port) }

func (l *udpLink) packet(size int, kind, seq uint16) []byte {
	p := make([]byte, size)
	little.PutUint32(p, uint32(size))
	little.PutUint16(p[4:], kind)
	little.PutUint16(p[6:], seq)
	copy(p[8:12], l.localID[:])
	copy(p[12:16], l.radioID[:])
	return p
}

func (l *udpLink) send(p []byte) error {
	_, err := l.conn.WriteToUDPAddrPort(p, l.peer)
	return err
}

func (l *udpLink) tracked(p []byte) error {
	l.seq++
	little.PutUint16(p[6:], l.seq)
	l.sent[int(l.seq)%len(l.sent)] = p
	return l.send(p)
}

func (l *udpLink) close() {
	if l.radioID != [4]byte{} {
		_ = l.send(l.packet(headerSize, 5, 0))
	}
	close(l.stop)
	_ = l.conn.Close()
}

func (l *udpLink) receive(d datagram) ([]byte, error) {
	p := d.data
	if d.err != nil {
		return nil, d.err
	}
	if d.from != l.peer || len(p) < headerSize || little.Uint32(p) != uint32(len(p)) ||
		[4]byte(p[12:16]) != l.localID {
		return nil, nil
	}
	kind := little.Uint16(p[4:])
	if l.radioID == [4]byte{} {
		if kind != 4 || len(p) != headerSize {
			return nil, nil
		}
	} else if [4]byte(p[8:12]) != l.radioID {
		return nil, nil
	}
	switch kind {
	case 5:
		return nil, errors.New("la emisora cerró la conexión")
	case 7:
		if len(p) == 21 && p[16] == 0 {
			reply := l.packet(21, 7, little.Uint16(p[6:]))
			reply[16] = 1
			copy(reply[17:], p[17:])
			return nil, l.send(reply)
		}
		return nil, nil
	case 1:
		if len(p) == headerSize {
			return nil, l.resend(little.Uint16(p[6:]), little.Uint16(p[6:]))
		}
		for off := headerSize; off+4 <= len(p); off += 4 {
			if err := l.resend(little.Uint16(p[off:]), little.Uint16(p[off+2:])); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	return p, nil
}

func (l *udpLink) resend(first, last uint16) error {
	if last-first >= uint16(len(l.sent)) {
		return nil
	}
	for seq := first; ; seq++ {
		p := l.sent[int(seq)%len(l.sent)]
		if p != nil && little.Uint16(p[6:]) == seq {
			if err := l.send(p); err != nil {
				return err
			}
		}
		if seq == last {
			return nil
		}
	}
}

func (l *udpLink) keepAlive(now time.Time) error {
	l.pingSeq++
	p := l.packet(21, 7, l.pingSeq)
	little.PutUint32(p[17:], uint32(now.UnixMilli()))
	if err := l.send(p); err != nil {
		return err
	}
	return l.tracked(l.packet(headerSize, 0, 0))
}

func (l *udpLink) handshake(ctx context.Context) error {
	if err := l.probe(ctx, 3, 0, 4); err != nil {
		return err
	}
	err := l.probe(ctx, 6, 1, 6)
	// Some firmware accepts Ready without sending an explicit echo.
	if errors.Is(err, errNoResponse) {
		return nil
	}
	return err
}

var errNoResponse = errors.New("sin respuesta UDP")

func (l *udpLink) probe(ctx context.Context, kind, seq, expected uint16) error {
	p := l.packet(headerSize, kind, seq)
	if err := l.send(p); err != nil {
		return err
	}
	retry := time.NewTicker(350 * time.Millisecond)
	defer retry.Stop()
	deadline := time.NewTimer(packetTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errNoResponse
		case <-retry.C:
			if err := l.send(p); err != nil {
				return err
			}
		case d := <-l.incoming:
			reply, err := l.receive(d)
			if err != nil {
				return err
			}
			if len(reply) == headerSize && little.Uint16(reply[4:]) == expected {
				l.radioID = [4]byte(reply[8:12])
				return nil
			}
		}
	}
}
