package icomlan

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"github.com/LuislopezMartinez/IC-RADIO/internal/audioopus"
	"net"
	"net/netip"
	"strconv"
	"time"
)

const DefaultPort = 50001
const DefaultCIV = 0xb6

// Protocol substitution table for printable ASCII, as documented at
// https://github.com/prstoetzer/CardSat/blob/main/docs/interfaces/ICOM_LAN_PROTOCOL.md.
const credentialTable = "G]LBf #FNWE=gv`Ab9Y-h~|e}I)rsx!nZ^J>q,*T<:cOCu'y[5pHkVo42l0am{/Kd8+.P@?U37%w$&tj(SMi\"\\D16X;zQ_R"

func ValidCredential(value string) bool {
	if len(value) == 0 || len(value) > 16 {
		return false
	}
	for i := range len(value) {
		if value[i] < 32 || value[i] > 126 {
			return false
		}
	}
	return true
}

func encodeCredential(value string) [16]byte {
	var encoded [16]byte
	for i := range len(value) {
		index := int(value[i]) + i
		if index > 126 {
			index = 32 + index%127
		}
		encoded[i] = credentialTable[index-32]
	}
	return encoded
}

type controlSession struct {
	*udpLink
	seq         uint16
	token       [6]byte // request ID followed by the four-byte token, copied from the radio
	usbBridge   bool
	audioRate   uint32
	peerOpus    bool
	opus        *audioopus.Codec
	bridgeSWR   bool
	bridgePower bool
}

func (s *controlSession) request(size int, action byte) []byte {
	p := s.packet(size, 0, 0)
	big.PutUint32(p[16:], uint32(size-headerSize))
	p[20], p[21] = 1, action
	big.PutUint16(p[22:], s.seq)
	s.seq++
	copy(p[26:32], s.token[:])
	return p
}

func (s *controlSession) updateToken(action byte) error {
	p := s.request(0x40, action)
	big.PutUint16(p[36:], 0x0798)
	return s.tracked(p)
}

func (s *controlSession) negotiate(ctx context.Context, cfg Config, serial, audio *udpLink) (uint16, error) {
	if _, err := rand.Read(s.token[:2]); err != nil {
		return 0, err
	}
	user, password := encodeCredential(cfg.Username), encodeCredential(cfg.Password)
	login := s.request(0x80, 0)
	copy(login[64:80], user[:])
	copy(login[80:96], password[:])
	copy(login[96:112], "IC-RADIO")
	if err := s.tracked(login); err != nil {
		return 0, err
	}

	var guid [16]byte
	var fallbackGUID [16]byte
	requested := false
	acknowledged := false
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-deadline.C:
			return 0, errors.New("la emisora no completó la sesión Icom")
		case now := <-tick.C:
			if err := s.keepAlive(now); err != nil {
				return 0, err
			}
			// Some firmware sends the radio ID in capabilities instead of ConnInfo.
			if guid == [16]byte{} {
				guid = fallbackGUID
			}
		case d := <-s.incoming:
			p, err := s.receive(d)
			if err != nil {
				return 0, err
			}
			switch len(p) {
			case 0x60:
				if acknowledged || !bytes.Equal(p[26:28], s.token[:2]) {
					continue
				}
				if code := little.Uint32(p[48:52]); code != 0 {
					if code == 0xfeffffff {
						return 0, errors.New("usuario o contraseña Icom incorrectos")
					}
					return 0, fmt.Errorf("inicio de sesión Icom rechazado (%08X)", code)
				}
				copy(s.token[:], p[26:32])
				acknowledged = true
				if err := s.updateToken(2); err != nil {
					return 0, err
				}
			case 0x90:
				copy(guid[:], p[32:48])
				s.usbBridge = string(bytes.TrimRight(p[64:96], "\x00")) == bridgeName
				s.bridgeSWR = s.usbBridge && p[96] == 1
				s.bridgePower = s.usbBridge && p[97] == 1
				s.peerOpus = s.usbBridge && p[98] == 1
			case 0xa8:
				copy(fallbackGUID[:], p[66:82])
			case 0x50:
				if requested {
					code, port := little.Uint32(p[48:52]), big.Uint16(p[66:68])
					if code != 0 || p[64] != 0 || port == 0 {
						return 0, fmt.Errorf("la emisora rechazó el canal CI-V (%08X)", code)
					}
					if audioPort := big.Uint16(p[70:72]); audioPort != 0 {
						audio.peer = netip.AddrPortFrom(s.peer.Addr(), audioPort)
					}
					if s.opus != nil && p[68] != 1 {
						s.opus.Close()
						s.opus = nil
					}
					return port, nil
				}
			}
		}
		if acknowledged && !requested && guid != [16]byte{} {
			p := s.request(0x90, 3)
			copy(p[32:48], guid[:])
			copy(p[64:96], "IC-7300MK2")
			copy(p[96:112], user[:])
			// Request mono PCM16 in both directions. PTT is controlled over CI-V.
			p[112], p[113], p[114], p[115] = 1, 1, 4, 4
			s.audioRate = mk2Rate
			if s.usbBridge {
				s.audioRate = dspRate
			}
			if s.peerOpus {
				if codec, err := audioopus.New(); err == nil {
					s.opus = codec
					p[137] = 1
				}
			}
			big.PutUint32(p[116:], s.audioRate)
			big.PutUint32(p[120:], s.audioRate)
			big.PutUint32(p[124:], serial.localPort())
			big.PutUint32(p[128:], audio.localPort())
			big.PutUint32(p[132:], 150)
			p[136] = 1
			if err := s.tracked(p); err != nil {
				return 0, err
			}
			requested = true
		}
	}
}

func routedIPv4(ctx context.Context, host string, port uint16) (netip.AddrPort, net.IP, error) {
	var dialer net.Dialer
	dialer.Timeout = packetTimeout
	probe, err := dialer.DialContext(ctx, "udp4", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		return netip.AddrPort{}, nil, err
	}
	defer probe.Close()
	return probe.RemoteAddr().(*net.UDPAddr).AddrPort(), probe.LocalAddr().(*net.UDPAddr).IP, nil
}
