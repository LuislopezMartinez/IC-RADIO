package icomlan

import (
	"bytes"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestFrequencyOverNegotiatedUDPPort(t *testing.T) {
	control := listenTestUDP(t)
	serial := listenTestUDP(t)
	serialPort := uint16(serial.LocalAddr().(*net.UDPAddr).Port)
	advertised := make(chan uint16, 1)
	closed := make(chan struct{})
	unexpected := make(chan string, 4)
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
				status := testReply(p, 80, 0, 3)
				big.PutUint16(status[66:68], serialPort)
				control.WriteToUDPAddrPort(status, peer)
			}
		}
	}()
	go func() {
		frequency := []byte{0x00, 0x40, 0x07, 0x14, 0x00} // 14.074 MHz
		seq := uint16(10)
		open := false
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
				open = p[21] == 4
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
			case 3:
				data = append([]byte{3}, frequency...)
			case 5:
				if !bytes.Equal(p[26:len(p)-1], []byte{0x00, 0x00, 0x20, 0x07, 0x00}) {
					unexpected <- "incorrect frequency written to CI-V"
					return
				}
				frequency = append([]byte(nil), p[26:len(p)-1]...)
				data = []byte{0xfb}
			default:
				unexpected <- "unexpected CI-V command"
				return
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
	c := Connect(Config{Host: "127.0.0.1", Port: uint16(control.LocalAddr().(*net.UDPAddr).Port), Address: 0xb6, Username: "radio", Password: "test1234"})
	defer c.Close()
	awaitTestState(t, c, unexpected, func(s State) bool { return s.Ready && s.Frequency == 14074000 })
	if c.Tune(0) || !c.Tune(7200000) {
		t.Fatal("tuning validation failed")
	}
	awaitTestState(t, c, unexpected, func(s State) bool { return s.Ready && !s.Tuning && s.Frequency == 7200000 })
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
