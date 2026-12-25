package icomlan

import (
	"bytes"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

type bridgePower interface {
	SetRadioPower(bool) bool
}

func decodeCredential(encoded []byte) (string, bool) {
	raw := bytes.TrimRight(encoded, "\x00")
	var password []byte
	for i, b := range raw {
		found := false
		for c := 32; c <= 126; c++ {
			index := c + i
			if index > 126 {
				index = 32 + index%127
			}
			if credentialTable[index-32] == b {
				password = append(password, byte(c))
				found = true
				break
			}
		}
		if !found {
			return "", false
		}
	}
	return string(password), ValidCredential(string(password))
}

func bridgeCommand(p []byte) []byte {
	if int(little.Uint16(p[17:])) != len(p)-21 || p[21] != 0xfe || p[22] != 0xfe ||
		p[23] != DefaultCIV || p[24] != 0xe0 || p[len(p)-1] != 0xfd {
		return nil
	}
	return p[25 : len(p)-1]
}

func (s *Server) sendCIV(session *bridgeSession, data []byte) {
	if len(data) == 0 {
		return
	}
	frame := append([]byte{0xfe, 0xfe, 0xe0, session.address}, data...)
	frame = append(frame, 0xfd)
	packet := s.serial.packet(21+len(frame), 0, 0)
	packet[16] = 0xc1
	little.PutUint16(packet[17:], uint16(len(frame)))
	big.PutUint16(packet[19:], session.serialSeq)
	session.serialSeq++
	copy(packet[21:], frame)
	_ = s.serial.tracked(packet)
}

func bridgeWrite(model byte, cmd []byte) bool {
	if _, write := civ.BackupCommand(model, cmd); write {
		return true
	}
	readback := civ.NetworkReadback(cmd)
	return len(readback) != 0 && !bytes.Equal(readback, cmd) ||
		len(cmd) == 2 && cmd[0] == 0x18
}

// Keep the bridge limited to the commands exposed by the IC-RADIO client.
func bridgeSupported(model byte, cmd []byte) bool {
	if allowed, _ := civ.BackupCommand(model, cmd); allowed {
		return true
	}
	n := len(cmd)
	switch cmd[0] {
	case 3, 4:
		return n == 1
	case 5:
		_, valid := civ.DecodeFrequency(cmd[1:])
		return n == 6 && valid
	case 6:
		return n == 2 && cmd[1] <= 8 && cmd[1] != 6
	case 7:
		return n == 2 && (cmd[1] <= 1 || cmd[1] == 0xa0)
	case 0x0f:
		return n == 1 || n == 2 && cmd[1] <= 1
	case 0x11:
		return n == 1 || n == 2 && (cmd[1] == 0 || cmd[1] == 0x20)
	case 0x14:
		if n != 2 && n != 4 {
			return false
		}
		return cmd[1] == 1 || cmd[1] == 2 || cmd[1] == 3 || cmd[1] == 6 || cmd[1] == 7 || cmd[1] == 8 || cmd[1] == 0x0a
	case 0x15:
		return n == 2 && (cmd[1] == 2 || cmd[1] >= 0x11 && cmd[1] <= 0x16)
	case 0x16:
		if n != 2 && n != 3 {
			return false
		}
		switch cmd[1] {
		case 2, 0x12, 0x22, 0x40, 0x41:
			return true
		}
	case 0x18:
		return n == 2 && cmd[1] == 1
	case 0x19:
		return n == 2 && cmd[1] == 0
	case 0x1a:
		return n >= 2 && (cmd[1] == 1 && n == 4 || cmd[1] == 3 && (n == 2 || n == 3))
	case 0x1c:
		return n == 2 && cmd[1] <= 1 || n == 3 && cmd[1] == 1 && cmd[2] <= 2
	case 0x21:
		return n >= 2 && (cmd[1] == 0 && (n == 2 || n == 5) || cmd[1] >= 1 && cmd[1] <= 2 && (n == 2 || n == 3))
	case 0x25:
		return (n == 2 || n == 7) && cmd[1] == 1
	case 0x26:
		return n == 2 && cmd[1] <= 1 || n == 5 && cmd[1] == 0
	case 0x27:
		if n >= 2 {
			switch cmd[1] {
			case 0x14:
				return (n == 3 || n == 4 && cmd[3] <= 3) && cmd[2] == 0
			case 0x15:
				return (n == 3 || n == 8) && cmd[2] == 0
			case 0x19:
				return n == 3 && cmd[2] == 0
			case 0x1b:
				return n == 2
			}
		}
	}
	return false
}

func (s *Server) localCIV(session *bridgeSession, cmd []byte) []byte {
	switch {
	case bytes.Equal(cmd, []byte{3}):
		state := s.cfg.Radio.Snapshot()
		if !state.PoweredOff && state.Error == "" && time.Since(state.FrequencyAt) < 2*time.Second {
			return append([]byte{3}, civ.EncodeFrequency(state.Frequency)...)
		}
		return []byte{}
	case bytes.Equal(cmd, []byte{0x1c, 0}):
		state := s.cfg.Radio.Snapshot()
		if state.TXKnown && state.Error == "" && !state.PoweredOff && time.Since(state.TXAt) < time.Second &&
			(session.txStarted.IsZero() || state.TXAt.After(session.txStarted)) {
			value := byte(0)
			if state.TX {
				value = 1
			}
			return []byte{0x1c, 0, value}
		}
		return []byte{}
	case len(cmd) == 3 && cmd[0] == 0x27 && (cmd[1] == 0x10 || cmd[1] == 0x11) && cmd[2] <= 1:
		if cmd[1] == 0x10 {
			session.scope = cmd[2] == 1
		} else {
			session.waveform = cmd[2] == 1
		}
		return []byte{0xfb}
	case len(cmd) == 3 && cmd[0] == 0x1c && cmd[1] == 0:
		if cmd[2] == 0 {
			if s.releaseTX(session) {
				return []byte{0xfb}
			}
		} else if cmd[2] == 1 && s.startTX(session) {
			return []byte{0xfb}
		}
		return []byte{0xfa}
	case bytes.Equal(cmd, []byte{0x1a, 5, 1, 9}):
		var supported byte
		if _, ok := s.cfg.Radio.(bridgePower); ok {
			supported = 1
		}
		return []byte{0x1a, 5, 1, 9, supported}
	case bytes.Equal(cmd, []byte{0x18, 0}):
		state := s.cfg.Radio.Snapshot()
		if radio, ok := s.cfg.Radio.(bridgePower); ok && state.TXKnown && !state.TX && state.Tuner != 2 &&
			session.txStarted.IsZero() && radio.SetRadioPower(false) {
			session.powerOffAt = time.Now()
			return []byte{}
		}
		return []byte{0xfa}
	case bytes.Equal(cmd, []byte{0x18, 1}):
		if radio, ok := s.cfg.Radio.(bridgePower); ok {
			state := s.cfg.Radio.Snapshot()
			if time.Since(state.FrequencyAt) < 2*time.Second && !state.PoweredOff || radio.SetRadioPower(true) {
				return []byte{0xfb}
			}
			return []byte{0xfa}
		}
	case !bridgeSupported(session.radioModel, cmd):
		if cmd[0] == 0x1a && len(cmd) >= 2 && cmd[1] == 5 {
			// Leave unsupported settings unanswered during normal telemetry.
			return []byte{}
		}
		return []byte{0xfa}
	case bridgeWrite(session.radioModel, cmd):
		state := s.cfg.Radio.Snapshot()
		_, backupWrite := civ.BackupCommand(session.radioModel, cmd)
		if backupWrite &&
			(!state.TXKnown || time.Since(state.TXAt) >= time.Second || state.PoweredOff ||
				state.Tuner == 2 || !session.txStarted.IsZero()) {
			return []byte{0xfa}
		}
		if state.TX && cmd[0] != 0x27 || state.PowerPending {
			return []byte{0xfa}
		}
	}
	return nil
}

func (s *Server) startTX(session *bridgeSession) bool {
	if !session.txStarted.IsZero() {
		return true
	}
	tx := s.cfg.TX
	if tx == nil || !session.audioReady || !tx.Ready() || tx.Start() != nil {
		return false
	}
	now := time.Now()
	session.txStarted, session.txAudioAt = now, now
	session.haveAudioSeq = false
	if session.opus != nil {
		session.opus.ResetDecoder()
		session.opus.ResetEncoder()
	}
	if tx.Ready() && tx.Key(true) == nil {
		return true
	}
	s.releaseTX(session)
	return false
}

func (s *Server) releaseTX(session *bridgeSession) bool {
	if session.txStarted.IsZero() {
		return true
	}
	session.txStarted = time.Time{}
	tx := s.cfg.TX
	defer tx.Stop()
	if tx.Key(false) == nil {
		return true
	}
	if err := tx.Key(false); err != nil {
		if tx.ReleaseFailed != nil {
			tx.ReleaseFailed(err)
		}
		return false
	}
	return true
}

func (s *Server) publishSweep(session *bridgeSession) {
	if !session.serialReady || !session.scope || !session.waveform {
		return
	}
	state := s.cfg.Radio.Snapshot()
	sweep, last := state.Sweep, &session.rxSweep
	if state.TX {
		sweep, last = state.TXSweep, &session.txSweep
	}
	if !sweep.At.After(*last) || time.Since(sweep.At) >= 2*time.Second || sweep.High <= sweep.Low {
		return
	}
	*last = sweep.At
	left, right := sweep.Low, sweep.High
	if sweep.Mode == 0 {
		left, right = sweep.Center, (sweep.High-sweep.Low)/2
	}
	data := append([]byte{0x27, 0, 0, 1, 1, sweep.Mode}, civ.EncodeFrequency(left)...)
	data = append(data, civ.EncodeFrequency(right)...)
	data = append(data, 0)
	data = append(data, sweep.Levels[:]...)
	s.sendCIV(session, data)
}
