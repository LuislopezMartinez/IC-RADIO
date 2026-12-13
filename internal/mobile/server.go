// Package mobile connects the Android microphone to the local radio console.
package mobile

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	hello byte = iota + 1
	Press
	Release
	Cancel
	heartbeat
	micAudio
	radioAudio
	radioStatus
)

const (
	Unavailable byte = iota
	Receiving
	Starting
	Transmitting
	ReceiveOnly
	StartingPC
	TransmittingPC
	ReceivingPC
)

const (
	maxPCM       = 4096
	audioTimeout = 1250 * time.Millisecond
)

var micClockStart = time.Now()

type Server struct {
	listener net.Listener
	key      [32]byte
	keyV2    [32]byte
	peer     atomic.Pointer[Peer]
	status   atomic.Uint32
	done     chan struct{}
}

type Peer struct {
	conn    net.Conn
	pcMic   bool
	Events  chan byte
	rx      chan []byte
	closed  atomic.Bool
	lastMic atomic.Int64
	mu      sync.Mutex
	mic     []byte
}

func Listen(address, key string) (*Server, error) {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, err
	}
	s := &Server{
		listener: listener,
		key:      sha256.Sum256([]byte("IC-RADIO/1 " + key)),
		keyV2:    sha256.Sum256([]byte("IC-RADIO/2 " + key)),
		done:     make(chan struct{}),
	}
	go s.serve()
	return s, nil
}

func (s *Server) Close() {
	close(s.done)
	_ = s.listener.Close()
	if p := s.Peer(); p != nil {
		p.close()
	}
}

func (s *Server) Peer() *Peer           { return s.peer.Load() }
func (s *Server) SetStatus(status byte) { s.status.Store(uint32(status)) }
func (s *Server) receiving() bool {
	status := byte(s.status.Load())
	return status == Receiving || status == ReceiveOnly || status == ReceivingPC
}
func (p *Peer) Closed() bool        { return p.closed.Load() }
func (p *Peer) SupportsPCMic() bool { return p.pcMic }

func (p *Peer) close() {
	p.closed.Store(true)
	_ = p.conn.Close()
}

func (s *Server) serve() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		if s.Peer() != nil {
			_ = conn.Close()
			continue
		}
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		var buffer [maxPCM]byte
		kind, data, err := readFrame(conn, buffer[:])
		key := sha256.Sum256(data)
		v1 := subtle.ConstantTimeCompare(key[:], s.key[:])
		v2 := subtle.ConstantTimeCompare(key[:], s.keyV2[:])
		if err != nil || kind != hello || v1|v2 != 1 {
			_ = conn.Close()
			continue
		}
		p := &Peer{conn: conn, pcMic: v2 == 1, Events: make(chan byte, 8), rx: make(chan []byte, 3)}
		s.peer.Store(p)
		select {
		case <-s.done:
			p.close()
			return
		default:
		}
		go s.runPeer(p)
	}
}

func (s *Server) runPeer(p *Peer) {
	defer s.peer.CompareAndSwap(p, nil)
	defer p.close()
	go s.writePeer(p)
	var buffer [maxPCM]byte
	for {
		_ = p.conn.SetReadDeadline(time.Now().Add(time.Second))
		kind, data, err := readFrame(p.conn, buffer[:])
		if err != nil {
			return
		}
		switch {
		case kind == heartbeat && len(data) == 0:
		case (kind == Press || kind == Release || kind == Cancel) && len(data) == 0:
			select {
			case p.Events <- kind:
			default:
				return
			}
		case kind == micAudio && len(data) > 0 && len(data)%2 == 0:
			status := byte(s.status.Load())
			if status == Starting || status == Transmitting {
				p.receiveMic(data)
			}
		default:
			return
		}
	}
}

func (s *Server) writePeer(p *Peer) {
	defer p.close()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for !p.Closed() {
		var kind byte
		var data []byte
		select {
		case <-s.done:
			return
		case <-ticker.C:
			status := byte(s.status.Load())
			if !p.pcMic && status >= StartingPC {
				status = Unavailable
			}
			kind, data = radioStatus, []byte{status}
		case pcm := <-p.rx:
			if !s.receiving() {
				continue
			}
			kind, data = radioAudio, pcm
		}
		_ = p.conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
		if writeFrame(p.conn, kind, data) != nil {
			return
		}
	}
}

func readFrame(r io.Reader, buffer []byte) (byte, []byte, error) {
	var header [3]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := int(binary.BigEndian.Uint16(header[1:]))
	if size > len(buffer) {
		return 0, nil, io.ErrShortBuffer
	}
	_, err := io.ReadFull(r, buffer[:size])
	return header[0], buffer[:size], err
}

func writeFrame(w io.Writer, kind byte, data []byte) error {
	frame := make([]byte, 3+len(data))
	frame[0] = kind
	binary.BigEndian.PutUint16(frame[1:3], uint16(len(data)))
	copy(frame[3:], data)
	_, err := w.Write(frame)
	return err
}

func (s *Server) PublishRX(samples []float32) {
	p := s.Peer()
	if p == nil || p.Closed() || !s.receiving() {
		return
	}
	for len(samples) > 0 {
		count := min(len(samples), maxPCM/2)
		pcm := make([]byte, count*2)
		for i, sample := range samples[:count] {
			binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(max(-32768, min(32767, sample*32768)))))
		}
		select {
		case p.rx <- pcm:
		default:
			// Drop audio when the receiver falls behind.
		}
		samples = samples[count:]
	}
}

func (p *Peer) receiveMic(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.mic)+len(data) > 2*maxPCM {
		p.mic = p.mic[:0]
	}
	p.mic = append(p.mic, data...)
	p.lastMic.Store(int64(time.Since(micClockStart)))
}

func (p *Peer) ResetMic() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mic = p.mic[:0]
	p.lastMic.Store(int64(time.Since(micClockStart)))
}

func (p *Peer) MicExpired() bool {
	return time.Since(micClockStart)-time.Duration(p.lastMic.Load()) > audioTimeout
}

func (p *Peer) HasMic() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.mic) > 0
}

func (p *Peer) FillMic(samples []float32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	count := min(len(samples), len(p.mic)/2)
	for i := range samples[:count] {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(p.mic[i*2:]))) / 32768
	}
	clear(samples[count:])
	p.mic = p.mic[:copy(p.mic, p.mic[count*2:])]
}
