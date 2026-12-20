package icomlan

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/audioopus"
	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

const bridgeName = "IC-RADIO USB"

type BridgeRadio interface {
	Snapshot() civ.State
	Exchange(context.Context, []byte) ([]byte, error)
}

type BridgeTX struct {
	Ready, Keyed  func() bool
	Key           func(bool) error
	Start         func() error
	Stop          func()
	Write         func([]float32)
	ReleaseFailed func(error)
}

type ServerConfig struct {
	Port         uint16
	Username     string
	Authenticate func(string) bool
	Radio        BridgeRadio
	RX           <-chan []byte
	TX           *BridgeTX
	Activity     func()
	Sweep        func(context.Context, swr.Request, func(swr.Report)) error
}

type Server struct {
	cfg                    ServerConfig
	control, serial, audio *udpLink
	guid                   [16]byte
	opusAvailable          bool
}

func Listen(cfg ServerConfig) (*Server, error) {
	if cfg.Port == 0 || cfg.Port > 65533 || cfg.Radio == nil || cfg.Authenticate == nil || !ValidCredential(cfg.Username) {
		return nil, errors.New("configuración del puente Icom inválida")
	}
	s := &Server{cfg: cfg}
	if codec, err := audioopus.New(); err == nil {
		s.opusAvailable = true
		codec.Close()
	}
	if _, err := rand.Read(s.guid[:]); err != nil {
		return nil, err
	}
	for i, entry := range []**udpLink{&s.control, &s.serial, &s.audio} {
		link, err := listenLink(&net.UDPAddr{IP: net.IPv4zero, Port: int(cfg.Port) + i})
		if err != nil {
			s.Close()
			return nil, fmt.Errorf("puerto Icom UDP %d: %w", int(cfg.Port)+i, err)
		}
		*entry = link
	}
	return s, nil
}

// Close is called after Serve returns.
func (s *Server) Close() {
	for _, l := range []*udpLink{s.control, s.serial, s.audio} {
		if l != nil {
			l.close()
		}
	}
}

type bridgeSession struct {
	token                                  [6]byte
	auth, streams, serialReady, audioReady bool
	scope, waveform                        bool
	address                                byte
	radioModel                             byte
	last                                   time.Time
	serialSeq, audioSeq, incomingAudioSeq  uint16
	haveAudioSeq                           bool
	rxSweep, txSweep                       time.Time
	txStarted, txAudioAt                   time.Time
	powerOffAt                             time.Time
	sweepID                                uint32
	sweepReport                            []byte
	opus                                   *audioopus.Codec
}

type bridgeReply struct {
	session *bridgeSession
	data    []byte
}

func (s *Server) Serve(ctx context.Context) error {
	var session *bridgeSession
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	var exchangeCancel context.CancelFunc
	var pending bool
	var pendingWrite bool
	var pendingCommand []byte
	replies := make(chan bridgeReply, 1)
	var queuedWrite []byte
	var queuedReads [][]byte
	var sweep *serverSweep
	startExchange := func(current *bridgeSession, command []byte) {
		work, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
		exchangeCancel, pending = cancel, true
		pendingWrite = bridgeWrite(current.radioModel, command)
		pendingCommand = command
		go func(data []byte, write bool) {
			defer cancel()
			reply, _ := s.cfg.Radio.Exchange(work, data)
			if len(reply) == 0 && write {
				reply = []byte{0xfa}
			}
			select {
			case replies <- bridgeReply{current, reply}:
			case <-ctx.Done():
			}
		}(append([]byte(nil), command...), pendingWrite)
	}
	reset := func() {
		if sweep != nil {
			sweep.cancel()
		}
		if exchangeCancel != nil {
			exchangeCancel()
		}
		if session != nil {
			s.releaseTX(session)
			if session.opus != nil {
				session.opus.Close()
			}
		}
		for _, l := range []*udpLink{s.control, s.serial, s.audio} {
			l.peer, l.radioID, l.seq = netip.AddrPort{}, [4]byte{}, 0
			l.sent = [64][]byte{}
		}
		session, pending, pendingWrite, queuedWrite = nil, false, false, nil
		pendingCommand, queuedReads = nil, nil
	}
	defer func() {
		reset()
		if sweep != nil {
			<-sweep.done
		}
	}()
	rx := s.cfg.RX
	for {
		var sweepUpdates <-chan swr.Report
		if sweep != nil {
			sweepUpdates = sweep.updates
		}
		select {
		case <-ctx.Done():
			return nil
		case update, ok := <-sweepUpdates:
			if !ok {
				sweep = nil
			} else if sweep.owner == session {
				s.sendSweepReport(session, sweep.id, update)
			}
		case now := <-tick.C:
			if sweep != nil && now.Sub(sweep.last) > 1500*time.Millisecond {
				sweep.cancel()
			}
			if session == nil {
				continue
			}
			if now.Sub(session.last) > 5*time.Second {
				reset()
				continue
			}
			if !session.powerOffAt.IsZero() {
				state := s.cfg.Radio.Snapshot()
				if state.PoweredOff || state.PowerError != "" || now.Sub(session.powerOffAt) > 5*time.Second {
					reply := byte(0xfa)
					if state.PoweredOff {
						reply = 0xfb
					}
					s.sendCIV(session, []byte{reply})
					session.powerOffAt = time.Time{}
				}
			}
			if !session.txStarted.IsZero() {
				if now.Sub(session.txStarted) > 3*time.Minute || now.Sub(session.txAudioAt) > 700*time.Millisecond ||
					now.Sub(session.txStarted) > time.Second && !s.cfg.TX.Keyed() {
					s.releaseTX(session)
				}
			}
			s.publishSweep(session)
		case pcm, ok := <-rx:
			if !ok {
				rx = nil
			} else if session != nil && session.audioReady && session.txStarted.IsZero() && !s.cfg.Radio.Snapshot().TX {
				if session.opus != nil {
					_ = session.opus.Encode(pcm, func(packet []byte) error {
						return sendOpusAudio(s.audio, packet, &session.audioSeq)
					})
				} else {
					_ = sendTXAudio(s.audio, pcm, &session.audioSeq)
				}
			}
		case result := <-replies:
			if result.session == session {
				pending, pendingWrite = false, false
				pendingCommand = nil
				if model, ok := physicalRadioModel(result.data); ok {
					session.radioModel = model
				}
				s.sendCIV(session, result.data)
				if queuedWrite != nil {
					if reply := s.localCIV(session, queuedWrite); reply != nil {
						s.sendCIV(session, reply)
					} else {
						startExchange(session, queuedWrite)
					}
					queuedWrite = nil
				}
				for !pending && len(queuedReads) > 0 {
					next := queuedReads[0]
					queuedReads[0] = nil
					queuedReads = queuedReads[1:]
					if reply := s.localCIV(session, next); reply != nil {
						s.sendCIV(session, reply)
					} else {
						startExchange(session, next)
					}
				}
			}
		case d := <-s.control.incoming:
			if d.err != nil {
				return d.err
			}
			if session == nil && isProbe(d.data) {
				session = &bridgeSession{last: time.Now(), address: DefaultCIV}
				s.control.peer = d.from
			}
			if session == nil || d.from != s.control.peer {
				continue
			}
			p, ready, err := acceptBridgePacket(s.control, d)
			if err != nil {
				reset()
				continue
			}
			if ready {
				session.last = time.Now()
			}
			if session.auth && ready && s.cfg.Activity != nil {
				s.cfg.Activity()
			}
			if session.auth && session.streams && len(p) >= sweepHeader && little.Uint16(p[4:]) == sweepPacket {
				sweep = s.handleSweep(ctx, session, sweep, p, pendingWrite || queuedWrite != nil)
				continue
			}
			if len(p) > headerSize && !s.handleControl(session, p) {
				reset()
			}
		case d := <-s.serial.incoming:
			if d.err != nil {
				return d.err
			}
			if session == nil || !session.streams || d.from != s.serial.peer {
				continue
			}
			p, ready, err := acceptBridgePacket(s.serial, d)
			if err != nil {
				reset()
				continue
			}
			if ready && len(p) == headerSize && little.Uint16(p[4:]) == 6 {
				session.serialReady = true
			}
			if !session.serialReady || len(p) < 27 || p[16] != 0xc1 {
				continue
			}
			command := bridgeCommand(p)
			if command == nil {
				continue
			}
			session.address = p[23]
			if sweep != nil && (bridgeWrite(session.radioModel, command) ||
				len(command) == 3 && command[0] == 0x1c && command[1] == 0) {
				s.sendCIV(session, []byte{0xfa})
				continue
			}
			if reply := s.localCIV(session, command); reply != nil {
				s.sendCIV(session, reply)
				continue
			}
			if pending {
				if bridgeWrite(session.radioModel, command) {
					if queuedWrite == nil {
						queuedWrite = append([]byte(nil), command...)
					}
				} else if !bytes.Equal(command, pendingCommand) && len(queuedReads) < 8 {
					duplicate := false
					for _, queued := range queuedReads {
						if bytes.Equal(command, queued) {
							duplicate = true
							break
						}
					}
					if !duplicate {
						queuedReads = append(queuedReads, append([]byte(nil), command...))
					}
				}
				continue
			}
			startExchange(session, command)
		case d := <-s.audio.incoming:
			if d.err != nil {
				return d.err
			}
			if session == nil || !session.streams || d.from != s.audio.peer {
				continue
			}
			p, ready, err := acceptBridgePacket(s.audio, d)
			if err != nil {
				session.audioReady = false
				s.releaseTX(session)
				continue
			}
			if ready && len(p) == headerSize && little.Uint16(p[4:]) == 6 {
				session.audioReady = true
			}
			if session.audioReady && !session.txStarted.IsZero() {
				if len(p) < audioHeaderSize {
					continue
				}
				seq := little.Uint16(p[6:])
				if session.haveAudioSeq && int16(seq-session.incomingAudioSeq) <= 0 {
					continue
				}
				var pcm []float32
				if session.opus != nil {
					if samples, err := session.opus.Decode(opusAudioPayload(p)); err == nil {
						pcm = audioopus.Floats(samples)
					}
				} else {
					pcm = decodeRXAudio(p)
				}
				if len(pcm) != 0 {
					session.incomingAudioSeq, session.haveAudioSeq = seq, true
					session.txAudioAt = time.Now()
					s.cfg.TX.Write(pcm)
				}
			}
		}
	}
}

func isProbe(p []byte) bool {
	return len(p) == headerSize && little.Uint32(p) == headerSize && little.Uint16(p[4:]) == 3 && [4]byte(p[8:12]) != [4]byte{}
}

func acceptBridgePacket(l *udpLink, d datagram) ([]byte, bool, error) {
	p := d.data
	if isProbe(p) {
		id := [4]byte(p[8:12])
		if l.radioID != [4]byte{} && l.radioID != id {
			return nil, false, nil
		}
		l.radioID = id
		return nil, true, l.send(l.packet(headerSize, 4, little.Uint16(p[6:])))
	}
	if len(p) < headerSize || l.radioID == [4]byte{} || [4]byte(p[8:12]) != l.radioID ||
		[4]byte(p[12:16]) != l.localID || little.Uint32(p) != uint32(len(p)) {
		return nil, false, nil
	}
	if len(p) == headerSize && little.Uint16(p[4:]) == 6 {
		return p, true, l.send(l.packet(headerSize, 6, little.Uint16(p[6:])))
	}
	reply, err := l.receive(d)
	return reply, true, err
}

func (s *Server) handleControl(session *bridgeSession, p []byte) bool {
	if len(p) < 32 || p[20] != 1 {
		return true
	}
	if len(p) == 0x80 && p[21] == 0 && !session.auth {
		user := encodeCredential(s.cfg.Username)
		password, ok := decodeCredential(p[80:96])
		copy(session.token[:2], p[26:28])
		reply := s.control.packet(0x60, 0, 0)
		if !bytes.Equal(p[64:80], user[:]) || !ok || !s.cfg.Authenticate(password) {
			copy(reply[26:28], session.token[:2])
			little.PutUint32(reply[48:], 0xfeffffff)
			_ = s.control.tracked(reply)
			return false
		}
		if _, err := rand.Read(session.token[2:]); err != nil {
			return false
		}
		session.auth = true
	}
	if !session.auth {
		return true
	}
	switch {
	case len(p) == 0x80:
		// Resend the login reply and radio identity if the initial datagrams were lost.
		if bytes.Equal(p[26:28], session.token[:2]) {
			login := s.control.packet(0x60, 0, 0)
			copy(login[26:32], session.token[:])
			_ = s.control.tracked(login)
			info := s.control.packet(0x90, 0, 0)
			copy(info[32:48], s.guid[:])
			copy(info[64:96], bridgeName)
			if s.cfg.Sweep != nil {
				info[96] = 1
			}
			if _, ok := s.cfg.Radio.(bridgePower); ok {
				info[97] = 1
			}
			if s.opusAvailable {
				info[98] = 1
			}
			_ = s.control.tracked(info)
		}
	case !bytes.Equal(p[26:32], session.token[:]):
		return true
	case len(p) == 0x40 && p[21] == 1:
		return false
	case len(p) == 0x40 && (p[21] == 2 || p[21] == 5):
		reply := s.control.packet(0x40, 0, 0)
		reply[21] = p[21]
		copy(reply[26:32], session.token[:])
		_ = s.control.tracked(reply)
	case len(p) == 0x90 && p[21] == 3 && bytes.Equal(p[32:48], s.guid[:]):
		serialPort, audioPort := big.Uint32(p[124:]), big.Uint32(p[128:])
		reply := s.control.packet(0x50, 0, 0)
		if serialPort == 0 || serialPort > 65535 || audioPort == 0 || audioPort > 65535 ||
			p[114] != 4 || p[115] != 4 || big.Uint32(p[116:]) != 48000 || big.Uint32(p[120:]) != 48000 {
			little.PutUint32(reply[48:], 1)
		} else {
			if !session.streams {
				ip := s.control.peer.Addr()
				s.serial.peer = netip.AddrPortFrom(ip, uint16(serialPort))
				s.audio.peer = netip.AddrPortFrom(ip, uint16(audioPort))
				session.streams = true
				if p[137] == 1 && s.opusAvailable {
					session.opus, _ = audioopus.New()
				}
			}
			if session.opus != nil {
				reply[68] = 1
			}
			big.PutUint16(reply[66:], uint16(s.serial.localPort()))
			big.PutUint16(reply[70:], uint16(s.audio.localPort()))
		}
		_ = s.control.tracked(reply)
	}
	return true
}
