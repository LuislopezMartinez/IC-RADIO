package icomlan

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestFrequencyOverNegotiatedUDPPort(t *testing.T) {
	control := listenTestUDP(t)
	serial := listenTestUDP(t)
	audio := listenTestUDP(t)
	serialPort := uint16(serial.LocalAddr().(*net.UDPAddr).Port)
	audioPort := uint16(audio.LocalAddr().(*net.UDPAddr).Port)
	advertised := make(chan uint16, 1)
	advertisedAudio := make(chan uint16, 1)
	closed := make(chan struct{})
	unexpected := make(chan string, 4)
	txPackets := make(chan []byte, 2)
	swapVFO := make(chan struct{}, 1)
	guid := [16]byte{0x21, 0x43, 0x65, 0x87, 0x09}
	go func() {
		for {
			p, peer, ok := readTestUDP(control)
			if !ok {
				return
			}
			if replyTestHandshake(control, p, peer) {
				continue
			}
			switch len(p) {
			case 128:
				if !bytes.Equal(p[64:69], []byte{0x4d, 0x2b, 0x3f, 0x24, 0x69}) ||
					!bytes.Equal(p[80:88], []byte{0x22, 0x3f, 0x5c, 0x31, 0x7e, 0x65, 0x49, 0x72}) {
					unexpected <- "incorrect credential encoding"
					return
				}
				// The radio may send ConnInfo before the authentication reply.
				info := testReply(p, 144, 0, 1)
				copy(info[32:48], guid[:])
				control.WriteToUDPAddrPort(info, peer)
				reply := testReply(p, 96, 0, 2)
				copy(reply[26:28], p[26:28])
				copy(reply[28:32], []byte{1, 2, 3, 4})
				control.WriteToUDPAddrPort(reply, peer)
			case 144:
				if !bytes.Equal(p[32:48], guid[:]) || !bytes.Equal(p[28:32], []byte{1, 2, 3, 4}) {
					unexpected <- "incorrect token or radio identity in stream request"
					return
				}
				advertised <- uint16(big.Uint32(p[124:]))
				if p[112] != 1 || p[113] != 1 || p[114] != 4 || p[115] != 4 ||
					big.Uint32(p[116:]) != mk2Rate || big.Uint32(p[120:]) != mk2Rate {
					unexpected <- "incorrect MK2 audio negotiation"
					return
				}
				advertisedAudio <- uint16(big.Uint32(p[128:]))
				status := testReply(p, 80, 0, 3)
				big.PutUint16(status[66:68], serialPort)
				big.PutUint16(status[70:72], audioPort)
				control.WriteToUDPAddrPort(status, peer)
			}
		}
	}()
	go func() {
		for {
			p, peer, ok := readTestUDP(audio)
			if !ok {
				return
			}
			switch little.Uint16(p[4:6]) {
			case 3:
				if peer.Port() != <-advertisedAudio {
					unexpected <- "audio arrived from an unadvertised local port"
					return
				}
				replyTestHandshake(audio, p, peer)
			case 6:
				// The radio may begin audio immediately, without a Ready echo.
				reply := testReply(p, 28, 0, 6)
				big.PutUint16(reply[22:24], 4)
				copy(reply[24:], []byte{0, 0x80, 0, 0x40})
				audio.WriteToUDPAddrPort(reply, peer)
			case 0:
				if len(p) > audioHeaderSize && len(txPackets) < cap(txPackets) {
					txPackets <- p
				}
			}
		}
	}()
	go func() {
		frequency := []byte{0x00, 0x40, 0x07, 0x14, 0x00} // 14.074 MHz
		otherFrequency := civ.EncodeFrequency(7150000)
		mode, dataMode := byte(1), byte(1)
		seq := uint16(10)
		open := false
		awake := false
		var keyed byte
		var split byte
		var scopeMode byte
		power := []byte{1, 0x28}
		slot := byte(1)
		var clientPort uint16
		for {
			p, peer, ok := readTestUDP(serial)
			if !ok {
				return
			}
			if replyTestHandshake(serial, p, peer) {
				if little.Uint16(p[4:]) == 3 {
					if clientPort == 0 {
						clientPort = <-advertised
					}
					if peer.Port() != clientPort {
						unexpected <- "CI-V handshake arrived from an unadvertised local port"
						return
					}
				}
				continue
			}
			if len(p) == 22 && p[16] == 0xc0 {
				if p[21] == 0 {
					close(closed)
					return
				}
				open = p[21] == 4 || p[21] == 5
				continue
			}
			if !open || len(p) < 27 || p[16] != 0xc1 {
				continue
			}
			if !bytes.Equal(p[21:25], []byte{0xfe, 0xfe, 0xb6, 0xe0}) || p[len(p)-1] != 0xfd {
				unexpected <- "invalid CI-V frame"
				return
			}
			var data []byte
			switch p[25] {
			case 0x18:
				awake = p[26] == 1
				data = []byte{0xfb}
			case 0x1c:
				if p[26] == 1 {
					data = []byte{0x1c, 1, 0}
				} else if len(p) == 29 {
					keyed = p[27]
					data = []byte{0xfb}
				} else {
					data = []byte{0x1c, 0, keyed}
				}
			case 3:
				if !awake {
					continue
				}
				select {
				case <-swapVFO:
					frequency, otherFrequency = otherFrequency, frequency
				default:
				}
				data = append([]byte{3}, frequency...)
			case 0x25:
				if len(p) == 28 && p[26] == 1 {
					data = append([]byte{0x25, 1}, otherFrequency...)
				}
			case 5:
				if !bytes.Equal(p[26:len(p)-1], []byte{0x00, 0x00, 0x20, 0x07, 0x00}) {
					unexpected <- "incorrect frequency written to CI-V"
					return
				}
				frequency = append([]byte(nil), p[26:len(p)-1]...)
				data = []byte{0xfb}
			case 0x26:
				if len(p) == 31 {
					mode, dataMode, slot = p[27], p[28], p[29]
					data = []byte{0xfb}
				} else {
					data = []byte{0x26, 0, mode, dataMode, slot}
				}
			case 0x06:
				mode, dataMode = p[26], 0
				data = []byte{0xfb}
			case 7:
				data = []byte{0xfb}
			case 0x0f:
				if len(p) == 28 {
					split = p[26]
					data = []byte{0xfb}
				} else {
					data = []byte{0x0f, split}
				}
			case 0x14:
				if p[26] == 0x0a {
					if len(p) == 30 {
						power = append([]byte(nil), p[27:29]...)
						data = []byte{0xfb}
					} else {
						data = append([]byte{0x14, 0x0a}, power...)
					}
				}
			case 0x15:
				data = []byte{0x15, p[26], 0, 0x73}
			case 0x1a:
				if len(p) == 30 && p[26] == 5 && p[27] == 1 && p[28] == 9 {
					data = []byte{0x1a, 5, 1, 9, 1}
				}
				if len(p) == 30 && p[26] == 5 && p[27] == 0 {
					switch p[28] {
					case 0x83:
						data = []byte{0x1a, 5, 0, 0x83, 1, 0x28}
					case 0x84:
						data = []byte{0x1a, 5, 0, 0x84, 5}
					case 0x85:
						data = []byte{0x1a, 5, 0, 0x85, 1}
					}
				}
			case 0x11, 0x16, 0x21:
				continue
			case 0x27:
				switch p[26] {
				case 0x10:
					data = []byte{0xfb}
				case 0x11:
					if p[27] == 0 {
						continue
					}
					data = append([]byte{0x27, 0, 0, 1, 1, 0}, frequency...)
					data = append(data, 0, 0x50, 0, 0, 0, 0)
					data = append(data, bytes.Repeat([]byte{73}, civ.Samples)...)
				case 0x14:
					if len(p) == 30 {
						scopeMode = p[28]
						data = []byte{0xfb}
					} else if keyed == 1 && scopeMode == 0 {
						data = append([]byte{0x27, 0, 0, 1, 1, 0}, frequency...)
						data = append(data, 0, 0x50, 0, 0, 0, 0)
						data = append(data, bytes.Repeat([]byte{112}, civ.Samples)...)
					} else {
						data = []byte{0x27, 0x14, 0, scopeMode}
					}
				case 0x1b:
					data = []byte{0x27, 0x1b, 1}
				default:
					continue
				}
			default:
				unexpected <- "unexpected CI-V command"
				return
			}
			if len(data) == 0 {
				continue
			}
			seq++
			frame := append([]byte{0xfe, 0xfe, 0xe0, 0xb6}, data...)
			frame = append(frame, 0xfd)
			reply := testReply(p, 21+len(frame), 0, seq)
			reply[16] = 0xc1
			little.PutUint16(reply[17:], uint16(len(frame)))
			copy(reply[21:], frame)
			serial.WriteToUDPAddrPort(reply, peer)
		}
	}()
	c := Connect(Config{Host: "127.0.0.1", Port: uint16(control.LocalAddr().(*net.UDPAddr).Port), Address: 0xb6, Username: "radio", Password: "test1234", WakeOnConnect: true})
	defer c.Close()
	select {
	case samples := <-c.RXAudio():
		if len(samples) != 6 || samples[0] != -1 || samples[3] != -.5 || samples[4] != 0 || samples[5] != .5 {
			t.Fatalf("incorrect RX samples: %v", samples)
		}
	case err := <-unexpected:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("no RX audio received")
	}
	awaitTestState(t, c, unexpected, func(s State) bool { return s.Ready && s.Frequency == 14074000 })
	if c.Tune(0) || !c.Tune(7200000) {
		t.Fatal("tuning validation failed")
	}
	awaitTestState(t, c, unexpected, func(s State) bool { return s.Ready && !s.Tuning && s.Frequency == 7200000 })
	awaitTestState(t, c, unexpected, func(s State) bool {
		return s.Sweep.High-s.Sweep.Low == 10000 && s.Sweep.Levels[3] == 73
	})
	awaitTestState(t, c, unexpected, func(s State) bool { return s.ModeKnown && s.Mode == 1 && s.DataMode })
	if !c.SetMode(0) {
		t.Fatal("mode change was not accepted")
	}
	awaitTestState(t, c, unexpected, func(s State) bool { return s.ModeKnown && s.Mode == 0 && !s.DataMode && !s.ChangingMode })
	operation := c.Operation()
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.PowerSetting == 128 && display.Meters[2] == 73
	})
	if !operation.SelectVFO(1) || !operation.SetPower(97) || !operation.SetSplit(true) || !operation.SetFilterSlot(3) {
		t.Fatal("console command was not accepted")
	}
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.VFOKnown && display.VFO == 1 && display.PowerSetting == 97 && display.Split && display.Filter == 3
	})
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.Tuning.OtherVFO == 7150000 && display.Tuning.OtherVFOAt.After(display.VFOAt)
	})
	swapVFO <- struct{}{}
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.VFO == 0 && display.Frequency == 7150000 && display.Tuning.OtherVFO == 7200000
	})
	awaitTestState(t, c, unexpected, func(s State) bool { return s.TXKnown && !s.TX && s.AudioReady })
	awaitTestState(t, c, unexpected, func(State) bool { return operation.Snapshot().ScopeDuringTX })
	if !operation.SetScopeMode(1) {
		t.Fatal("could not select FIX before transmission")
	}
	awaitTestState(t, c, unexpected, func(State) bool { return operation.Snapshot().ScopeMode == 1 })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blocks := make(chan []byte, 2)
	blocks <- []byte{0, 0}
	txDone := make(chan error, 1)
	go func() { txDone <- c.Transmit(ctx, blocks) }()
	awaitTestState(t, c, unexpected, func(s State) bool { return s.TX })
	pcm := bytes.Repeat([]byte{0x12, 0x34}, 960)
	blocks <- pcm
	select {
	case packet := <-txPackets:
		const payloadSize = 320 * 2
		if big.Uint16(packet[18:20]) != 0 || big.Uint16(packet[22:24]) != payloadSize ||
			len(packet) != audioHeaderSize+payloadSize ||
			!bytes.Equal(packet[audioHeaderSize+40:], bytes.Repeat([]byte{0x12, 0x34}, 300)) {
			t.Fatal("MK2 did not receive a 20 ms block of S16LE at 16 kHz")
		}
	case <-time.After(time.Second):
		t.Fatal("no TX audio received")
	}
	awaitTestState(t, c, unexpected, func(s State) bool { return !s.TXAudioAt.IsZero() })
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.TX && display.MeterAt[0x11].After(display.TXSince) && display.Meters[0x11] == 73
	})
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return display.TX && display.ScopeMode == 0 && display.TXSweep.At.After(display.TXSince) &&
			display.TXSweep.Levels[3] == 112 && display.Sweep.Levels[3] == 73
	})
	cancel()
	select {
	case err := <-txDone:
		if err != nil || c.Snapshot().TX {
			t.Fatalf("PTT did not release: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("PTT release timed out")
	}
	awaitTestState(t, c, unexpected, func(State) bool {
		display := operation.Snapshot()
		return !display.TX && display.ScopeMode == 1 && display.TXSweep.At.IsZero()
	})
	stalled := make(chan []byte, 1)
	stalled <- []byte{0, 0}
	go func() { txDone <- c.Transmit(context.Background(), stalled) }()
	awaitTestState(t, c, unexpected, func(s State) bool { return s.TX })
	select {
	case err := <-txDone:
		if err == nil || c.Snapshot().TX {
			t.Fatalf("audio watchdog did not release PTT: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("audio watchdog timed out")
	}
	awaitTestState(t, c, unexpected, func(s State) bool {
		return !s.TX && operation.Snapshot().ScopeMode == 1 && time.Since(s.standbyAllowedAt) < time.Second
	})
	awaitTestState(t, c, unexpected, func(s State) bool { return c.RequestStandby() || s.PowerPending })
	awaitTestState(t, c, unexpected, func(s State) bool { return s.Standby && !s.Ready })
	c.Close()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("CI-V stream was not closed")
	}
}

func TestRejectedLogin(t *testing.T) {
	control := listenTestUDP(t)
	go func() {
		for {
			p, peer, ok := readTestUDP(control)
			if !ok {
				return
			}
			if replyTestHandshake(control, p, peer) || len(p) != 128 {
				continue
			}
			reply := testReply(p, 96, 0, 1)
			copy(reply[26:28], p[26:28])
			little.PutUint32(reply[48:], 0xfeffffff)
			control.WriteToUDPAddrPort(reply, peer)
			return
		}
	}()
	c := Connect(Config{Host: "127.0.0.1", Port: uint16(control.LocalAddr().(*net.UDPAddr).Port), Address: 0xb6, Username: "radio", Password: "wrong"})
	defer c.Close()
	awaitTestState(t, c, nil, func(s State) bool {
		return !s.Ready && !s.Connecting && strings.Contains(s.Message, "incorrectos")
	})
	if c.Tune(7200000) {
		t.Fatal("accepted a tune on a rejected session")
	}
}

func listenTestUDP(t *testing.T) *net.UDPConn {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func readTestUDP(conn *net.UDPConn) ([]byte, netip.AddrPort, bool) {
	p := make([]byte, 2048)
	n, peer, err := conn.ReadFromUDPAddrPort(p)
	return p[:n], peer, err == nil && n >= 16
}

func testReply(request []byte, size int, kind, seq uint16) []byte {
	p := make([]byte, size)
	little.PutUint32(p, uint32(size))
	little.PutUint16(p[4:], kind)
	little.PutUint16(p[6:], seq)
	copy(p[8:12], []byte{9, 8, 7, 6})
	copy(p[12:16], request[8:12])
	return p
}

func replyTestHandshake(conn *net.UDPConn, request []byte, peer netip.AddrPort) bool {
	switch little.Uint16(request[4:]) {
	case 3:
		conn.WriteToUDPAddrPort(testReply(request, 16, 4, 0), peer)
	case 6:
		conn.WriteToUDPAddrPort(testReply(request, 16, 6, 1), peer)
	default:
		return false
	}
	return true
}

func awaitTestState(t *testing.T, c *Client, unexpected <-chan string, match func(State) bool) {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case msg := <-unexpected:
			t.Fatal(msg)
		case <-tick.C:
			if match(c.Snapshot()) {
				return
			}
		case <-timeout.C:
			t.Fatalf("unexpected client state: %+v", c.Snapshot())
		}
	}
}
