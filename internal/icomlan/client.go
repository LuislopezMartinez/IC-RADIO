package icomlan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"sync"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

type Config struct {
	Host, Username, Password string
	Port                     uint16
	Address                  byte
	WakeOnConnect            bool
}

type State struct {
	Frequency                         int64
	FrequencyAt                       time.Time
	TXAudioAt                         time.Time
	Sweep                             civ.Sweep
	Mode                              byte
	ModeKnown, DataMode, ChangingMode bool
	Connecting, Ready, Tuning         bool
	TXKnown, TX, AudioReady           bool
	TXReleasing                       bool
	PowerPending, Standby             bool
	USBBridge, BridgeSWR, BridgePower bool
	OpusAudio                         bool
	radioModel                        byte
	standbyAllowedAt                  time.Time
	Message                           string
	modulation                        modulationSettings
}

type Client struct {
	cancel     context.CancelFunc
	done       chan struct{}
	tune       chan int64
	mode       chan byte
	audio      chan []float32
	tx         chan txRequest
	txPCM      chan txPCMBlock
	mu         sync.Mutex
	state      State
	controls   *civ.NetworkControls
	commands   chan []byte
	modulation chan modulationRequest
	standby    chan struct{}
	sweeps     chan sweepRequest
}

func Connect(cfg Config) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{cancel: cancel, done: make(chan struct{}), tune: make(chan int64, 1),
		mode: make(chan byte, 1), audio: make(chan []float32, 4), tx: make(chan txRequest),
		txPCM: make(chan txPCMBlock, 2), state: State{Connecting: true}, commands: make(chan []byte, 4), standby: make(chan struct{}, 1), sweeps: make(chan sweepRequest)}
	c.modulation = make(chan modulationRequest)
	c.controls = civ.NewNetworkControls(cfg.Address, c.queueControl)
	go func() {
		defer close(c.done)
		defer close(c.audio)
		err := c.run(ctx, cfg)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.state = State{}
		if errors.Is(err, errStandby) {
			c.state.Standby = true
		} else if err != nil && ctx.Err() == nil {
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
	if !c.state.Ready || c.state.PowerPending || c.state.TX || c.state.Tuning || c.state.ChangingMode {
		return false
	}
	c.state.Tuning = true
	c.state.Message = ""
	c.tune <- hz
	return true
}

func (c *Client) SetMode(mode byte) bool {
	if mode > 8 || mode == 6 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.state.Ready || c.state.PowerPending || c.state.TX || !c.state.ModeKnown || c.state.Tuning || c.state.ChangingMode {
		return false
	}
	c.state.ChangingMode, c.state.Message = true, ""
	c.mode <- mode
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
	if control.opus != nil {
		defer control.opus.Close()
	}
	if control.token[2] != 0 || control.token[3] != 0 || control.token[4] != 0 || control.token[5] != 0 {
		defer func() { _ = control.updateToken(1) }()
	}
	if err != nil {
		return err
	}
	serial.peer = netip.AddrPortFrom(peer.Addr(), port)
	c.mu.Lock()
	c.state.USBBridge = control.usbBridge
	c.state.BridgeSWR = control.bridgeSWR
	c.state.BridgePower = control.bridgePower
	c.state.OpusAudio = control.opus != nil
	c.mu.Unlock()
	if audio.peer.IsValid() {
		audioCtx, cancel := context.WithCancel(ctx)
		audioDone := make(chan struct{})
		go func() {
			defer close(audioDone)
			c.receiveAudio(audioCtx, audio, control.audioRate, control.opus)
		}()
		defer func() {
			cancel()
			<-audioDone
		}()
	}
	if err := serial.handshake(ctx); err != nil {
		return fmt.Errorf("puerto CI-V %d: %w", port, err)
	}
	address := cfg.Address
	if control.usbBridge {
		// The bridge has a fixed network address, independent of the physical
		// radio's USB address or the client's last direct-radio settings.
		address = DefaultCIV
	}
	stream := civStream{udpLink: serial, address: address}
	defer func() { _ = stream.openClose(0) }()
	return c.poll(ctx, &control, &stream, cfg.WakeOnConnect)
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

func (s *civStream) setPTT(value byte) error {
	err := s.command(0x1c, 0, value)
	// A delayed retransmission request must never replay a PTT transition.
	s.sent[int(s.udpLink.seq)%len(s.sent)] = nil
	return err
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

func (c *Client) poll(ctx context.Context, control *controlSession, stream *civStream, wakeOnConnect bool) error {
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
	var modeDeadline, lastMode time.Time
	var modeTarget byte
	var lastSeq uint16
	var haveSeq, gotFrequency, triedAlternateOpen bool
	var scopeStage int
	var txScope civ.TXScopeMode
	var vfos vfoObservation
	var scopeWriteUntil time.Time
	var tx txRequest
	var decimator txDecimator
	var txDeadline, txRetry time.Time
	var releasing, confirmed, releaseSent bool
	var lastPTTPoll time.Time
	var lastPTTReply time.Time
	var lastBridgeTelemetry time.Time
	var lastBridgeFilterProbe time.Time
	var pendingCommand []byte
	var pendingMod modulationRequest
	var modDeadline time.Time
	var commandDeadline time.Time
	var standbyDeadline time.Time
	var sweep clientSweep
	var wakeSent bool
	var telemetryIndex, meterIndex, auxiliaryMeter int
	txTick := time.NewTicker(60 * time.Millisecond)
	defer txTick.Stop()
	defer func() {
		if tx.done != nil {
			for range 3 {
				_ = stream.setPTT(0)
			}
		}
		if command := txScope.RestoreCommand(); command != nil {
			_ = stream.command(command[0], command[1:]...)
		}
	}()
	defer func() {
		if scopeStage == 2 {
			_ = stream.command(0x27, 0x11, 0)
		}
	}()
	if err := stream.command(3); err != nil {
		return err
	}
	waitForRead = time.Now().Add(400 * time.Millisecond)
	for {
		now := time.Now()
		if pendingMod.reply != nil && (pendingMod.ctx.Err() != nil || !now.Before(modDeadline)) {
			pendingMod.reply <- nil
			pendingMod = modulationRequest{}
		}
		if pendingCommand != nil && !now.Before(commandDeadline) {
			pendingCommand = nil
			c.setMessage("La emisora no confirmó el ajuste")
		}
		if tx.done != nil && !releasing && tx.ctx.Err() != nil {
			releasing, confirmed = true, false
			txDeadline, txRetry = now.Add(2*time.Second), now
		}
		var blocks <-chan []byte
		if confirmed && !releasing {
			blocks = tx.blocks
		}
		if pendingTune != 0 && standbyDeadline.IsZero() && pendingCommand == nil && pendingMod.reply == nil && modeDeadline.IsZero() && scopeStage == 2 &&
			!now.Before(waitForRead) && !now.Before(scopeWriteUntil) {
			target, pendingTune = pendingTune, 0
			waitForAck, tuneDeadline = now.Add(500*time.Millisecond), now.Add(2*time.Second)
			if err := stream.command(5, civ.EncodeFrequency(target)...); err != nil {
				return err
			}
		}
		var commands <-chan []byte
		var modCommands <-chan modulationRequest
		var modes <-chan byte
		state := c.Snapshot()
		idle := target == 0 && pendingTune == 0 && pendingCommand == nil && pendingMod.reply == nil &&
			modeDeadline.IsZero() && scopeStage == 2 && !now.Before(waitForRead) && !now.Before(scopeWriteUntil)
		if idle && state.TXKnown && !state.TX && !state.PowerPending && tx.done == nil {
			commands, modes = c.commands, c.mode
			if sweep.reports == nil && c.controls.Snapshot().Tuner != 2 &&
				now.Sub(lastPTTReply) < time.Second && standbyDeadline.IsZero() {
				modCommands = c.modulation
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case request := <-c.sweeps:
			if sweep.reports != nil {
				request.reports <- swr.Report{Status: "Ya hay un barrido en curso", Final: true}
				continue
			}
			sweep = clientSweep{sweepRequest: request}
			if err := sweep.send(control.udpLink); err != nil {
				return err
			}
		case <-c.standby:
			state := c.Snapshot()
			if tx.done != nil || c.controls.Snapshot().Tuner == 2 || !state.TXKnown || state.TX ||
				now.Sub(lastPTTReply) >= time.Second || pendingCommand != nil || pendingMod.reply != nil || !modeDeadline.IsZero() ||
				!waitForAck.IsZero() || now.Before(scopeWriteUntil) || now.Sub(state.standbyAllowedAt) >= 4*time.Second {
				c.finishStandby("Standby no disponible en este momento")
				continue
			}
			if err := stream.command(0x18, 0); err != nil {
				return err
			}
			stream.sent[int(stream.udpLink.seq)%len(stream.sent)] = nil
			standbyDeadline = now.Add(1500 * time.Millisecond)
			if state.BridgePower {
				standbyDeadline = now.Add(5500 * time.Millisecond)
			}
		case request := <-modCommands:
			if request.ctx.Err() == nil {
				if err := stream.command(request.data[0], request.data[1:]...); err != nil {
					return err
				}
				stream.sent[int(stream.udpLink.seq)%len(stream.sent)] = nil
				pendingMod, modDeadline = request, time.Now().Add(700*time.Millisecond)
			}
		case command := <-commands:
			c.setMessage("")
			if err := stream.command(command[0], command[1:]...); err != nil {
				return err
			}
			if civ.NetworkReadback(command) != nil {
				// Do not replay an adjustment after the user has moved on.
				stream.sent[int(stream.udpLink.seq)%len(stream.sent)] = nil
				pendingCommand, commandDeadline = command, now.Add(500*time.Millisecond)
			}
		case request := <-c.tx:
			state := c.Snapshot()
			if request.ctx.Err() != nil || tx.done != nil || !state.Ready || !state.TXKnown ||
				state.TX || state.PowerPending || !state.AudioReady || state.Tuning || state.ChangingMode ||
				pendingCommand != nil || pendingMod.reply != nil || len(c.commands) > 0 || c.controls.Snapshot().Tuner == 2 ||
				time.Since(lastPTTReply) > time.Second {
				request.done <- errors.New("PTT no disponible en la emisora")
				continue
			}
			tx, releasing, confirmed, releaseSent = request, false, false, false
			decimator = txDecimator{}
			c.mu.Lock()
			c.state.TXAudioAt = time.Time{}
			c.state.TXReleasing = false
			c.mu.Unlock()
			txDeadline = time.Now().Add(700 * time.Millisecond)
			if err := stream.setPTT(1); err != nil {
				return err
			}
		case pcm, ok := <-blocks:
			if !ok {
				releasing, confirmed = true, false
				txDeadline, txRetry = now.Add(2*time.Second), now
				continue
			}
			if tx.ctx.Err() == nil && time.Now().Before(txDeadline) {
				txDeadline = time.Now().Add(350 * time.Millisecond)
				if control.audioRate == mk2Rate {
					pcm = decimator.convert(pcm)
				}
				if len(pcm) == 0 {
					continue
				}
				c.queueTXAudio(txPCMBlock{pcm: pcm, transmission: tx.done, ctx: tx.ctx})
			}
		case now := <-txTick.C:
			if !standbyDeadline.IsZero() {
				if now.After(standbyDeadline) {
					standbyDeadline = time.Time{}
					c.finishStandby("La MK2 no confirmó la orden de standby")
				}
				continue
			}
			if tx.done != nil {
				if releasing && !now.Before(txDeadline) {
					return errors.New("la emisora no confirmó la liberación del PTT")
				}
				if !releasing && (!now.Before(txDeadline) || !c.Snapshot().AudioReady || now.Sub(lastPTTReply) > time.Second) {
					releasing, confirmed = true, false
					tx.err = errors.New("se perdió la confirmación de TX o el flujo de audio")
					if control.usbBridge {
						switch {
						case now.Sub(lastPTTReply) > time.Second:
							tx.err = errors.New("se perdió el estado RX/TX por CI-V")
						case !c.Snapshot().AudioReady:
							tx.err = errors.New("se perdió el enlace de audio TX")
						case blocks == nil:
							tx.err = errors.New("la emisora no confirmó TX")
						default:
							tx.err = errors.New("se interrumpió el audio TX del micrófono")
						}
					}
					txDeadline, txRetry = now.Add(2*time.Second), now
				}
				if releasing && !now.Before(txRetry) {
					c.mu.Lock()
					c.state.TXReleasing = true
					c.mu.Unlock()
					if err := stream.setPTT(0); err != nil {
						return err
					}
					txRetry = now.Add(180 * time.Millisecond)
					releaseSent = true
				}
			}
			pttInterval := 300 * time.Millisecond
			if control.usbBridge {
				pttInterval = 180 * time.Millisecond
			}
			if (pendingCommand == nil || control.usbBridge) && (now.Sub(lastPTTPoll) >= pttInterval ||
				!control.usbBridge && tx.done != nil && !confirmed) {
				if err := stream.command(0x1c, 0); err != nil {
					return err
				}
				lastPTTPoll = now
			}
			if gotFrequency && pendingCommand == nil && pendingMod.reply == nil && waitForAck.IsZero() {
				if scopeStage == 2 && target == 0 && modeDeadline.IsZero() && now.Sub(lastPTTReply) < time.Second {
					if scopeCommand := txScope.Command(c.controls.Snapshot(), now); scopeCommand != nil {
						if err := stream.command(scopeCommand[0], scopeCommand[1:]...); err != nil {
							return err
						}
						if len(scopeCommand) == 4 {
							// Scope writes use an anonymous ACK. Leave room for it before issuing a user write.
							scopeWriteUntil = now.Add(300 * time.Millisecond)
							stream.sent[int(stream.udpLink.seq)%len(stream.sent)] = nil
						}
					}
				}
				if control.usbBridge && !state.TX {
					if now.Sub(lastBridgeTelemetry) < 120*time.Millisecond {
						continue
					}
					lastBridgeTelemetry = now
				}
				var command []byte
				if control.usbBridge && !state.TX && now.Sub(lastBridgeFilterProbe) >= 500*time.Millisecond {
					filter := c.controls.Snapshot().IF
					if filter.SSB() && filter.WidthAt.IsZero() {
						lastBridgeFilterProbe = now
						if err := stream.command(0x1a, 3); err != nil {
							return err
						}
						continue
					}
				}
				switch {
				case state.TX:
					switch meterIndex % 4 {
					case 0, 2:
						command = []byte{0x15, 0x11}
					case 1:
						command = c.controls.MeterCommand(true)
						if command[1] == 0x11 {
							command = []byte{0x15, 0x13}
						}
					case 3:
						command = []byte{0x15, txTelemetry[auxiliaryMeter%len(txTelemetry)]}
						auxiliaryMeter++
					}
					meterIndex++
				case telemetryIndex%4 == 0:
					command = c.controls.MeterCommand(false)
				default:
					index := telemetryIndex - telemetryIndex/4 - 1
					command = rxTelemetry[index%len(rxTelemetry)]
					if control.usbBridge {
						command = bridgeTelemetryCommand(index)
					}
				}
				if !state.TX {
					telemetryIndex++
					meterIndex = 0
				}
				if err := stream.command(command[0], command[1:]...); err != nil {
					return err
				}
			}
		case <-renew.C:
			if err := control.updateToken(5); err != nil {
				return err
			}
		case now := <-tick.C:
			if !modeDeadline.IsZero() && !now.Before(modeDeadline) {
				c.mu.Lock()
				c.state.ChangingMode = false
				c.state.Message = "La emisora no confirmó el modo solicitado"
				c.mu.Unlock()
				modeDeadline = time.Time{}
			}
			if target != 0 && !now.Before(tuneDeadline) {
				c.finishTune("La emisora no confirmó la frecuencia solicitada")
				target = 0
			}
			frequencyTimeout := 5 * time.Second
			if wakeOnConnect && !gotFrequency {
				frequencyTimeout = 1200*time.Millisecond + civ.RadioWakeTimeout
			}
			if control.usbBridge && gotFrequency {
				if now.Sub(bridgeCIVAt(c.controls.Snapshot(), c.Snapshot())) > frequencyTimeout {
					return errors.New("el servidor dejó de recibir datos CI-V de la emisora")
				}
			} else if now.Sub(lastFrequency) > frequencyTimeout {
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
			if err := sweep.send(control.udpLink); err != nil {
				return err
			}
			if err := stream.keepAlive(now); err != nil {
				return err
			}
			if !standbyDeadline.IsZero() {
				continue
			}
			if wakeOnConnect && !gotFrequency && !wakeSent && now.Sub(lastFrequency) >= 1200*time.Millisecond {
				if err := stream.command(0x18, 1); err != nil {
					return err
				}
				wakeSent = true
			}
			if gotFrequency && scopeStage < 2 && target == 0 &&
				modeDeadline.IsZero() && !now.Before(waitForRead) && !now.Before(waitForAck) {
				if err := stream.command(0x27, 0x10+byte(scopeStage), 1); err != nil {
					return err
				}
				scopeStage++
				waitForRead = now.Add(400 * time.Millisecond)
				continue
			}
			if pendingTune == 0 && !now.Before(waitForRead) && !now.Before(waitForAck) {
				if err := stream.command(3); err != nil {
					return err
				}
				waitForRead = now.Add(400 * time.Millisecond)
			}
			if gotFrequency && pendingTune == 0 && target == 0 && pendingCommand == nil && now.Sub(lastMode) >= 750*time.Millisecond {
				if err := stream.command(0x26, 0); err != nil {
					return err
				}
				lastMode = now
			}
		case hz := <-c.tune:
			pendingTune = hz
		case mode := <-modes:
			modeTarget, modeDeadline = mode, time.Now().Add(2*time.Second)
			if err := stream.command(0x06, mode); err != nil {
				return err
			}
			lastMode = time.Time{}
		case d := <-control.incoming:
			p, err := control.receive(d)
			if err != nil {
				return err
			}
			if len(p) >= sweepHeader && little.Uint16(p[4:]) == sweepPacket {
				sweep.receive(p)
				continue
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
			replyAt := time.Now()
			if model, ok := physicalRadioModel(reply); ok {
				c.mu.Lock()
				c.state.radioModel = model
				c.mu.Unlock()
			}
			if pendingMod.reply != nil &&
				(len(reply) > len(pendingMod.data) && bytes.HasPrefix(reply, pendingMod.data) ||
					len(reply) == 1 && (reply[0] == 0xfa || reply[0] == 0xfb && pendingMod.write)) {
				pendingMod.reply <- append([]byte(nil), reply...)
				pendingMod = modulationRequest{}
				if len(reply) == 1 {
					continue
				}
			}
			if len(reply) == 1 && !standbyDeadline.IsZero() {
				switch reply[0] {
				case 0xfb:
					return errStandby
				case 0xfa:
					standbyDeadline = time.Time{}
					c.finishStandby("La MK2 rechazó la orden de standby")
				}
				continue
			}
			if len(reply) == 5 && reply[0] == 0x1a && reply[1] == 5 && reply[2] == 1 && reply[3] == 9 && reply[4] <= 1 {
				c.mu.Lock()
				c.state.standbyAllowedAt = time.Time{}
				if reply[4] == 1 {
					c.state.standbyAllowedAt = replyAt
				}
				c.mu.Unlock()
			}
			if len(reply) == 1 && pendingCommand != nil && (reply[0] == 0xfb || reply[0] == 0xfa) {
				if reply[0] == 0xfb {
					c.controls.Confirm(pendingCommand, replyAt)
					read := civ.NetworkReadback(pendingCommand)
					if err := stream.command(read[0], read[1:]...); err != nil {
						return err
					}
				} else {
					c.setMessage("La emisora rechazó el ajuste")
				}
				pendingCommand = nil
				continue
			}
			if reply[0] != 0x27 || len(reply) < 2 || reply[1] != 0 {
				c.controls.Reply(reply, replyAt)
			}
			if len(reply) == 7 && reply[0] == 0x25 && reply[1] == 1 &&
				vfos.swapped(c.controls.Snapshot(), replyAt) {
				c.controls.ObserveVFOSwap()
			}
			if len(reply) >= 5 && reply[0] == 0x1a && reply[1] == 5 {
				c.mu.Lock()
				c.state.modulation.receive(reply)
				c.mu.Unlock()
			}
			if len(reply) == 3 && reply[0] == 0x1c && reply[1] == 0 && reply[2] <= 1 {
				lastPTTReply = time.Now()
				on := reply[2] == 1
				c.mu.Lock()
				c.state.TXKnown, c.state.TX = true, on
				if !on && releasing && releaseSent {
					c.state.TXReleasing = false
				}
				c.mu.Unlock()
				if tx.done != nil {
					switch {
					case on && !releasing && !confirmed:
						confirmed = true
						txDeadline = time.Now().Add(350 * time.Millisecond)
					case !on && releasing && releaseSent:
						tx.done <- tx.err
						tx = txRequest{}
					case !on && confirmed:
						err := errors.New("la emisora interrumpió el PTT")
						if control.usbBridge {
							releasing, confirmed = true, false
							tx.err = err
							txDeadline, txRetry = time.Now().Add(2*time.Second), time.Now()
						} else {
							tx.done <- err
							tx = txRequest{}
						}
					}
				}
				continue
			}
			if len(reply) >= 2 && reply[0] == 0x27 && reply[1] == 0 {
				if sweep, ok := civ.DecodeLANSweep(reply[2:], time.Now()); ok {
					c.controls.Sweep(sweep)
					c.mu.Lock()
					c.state.Sweep = sweep
					c.mu.Unlock()
				}
				continue
			}
			if len(reply) == 5 && reply[0] == 0x26 && reply[1] == 0 &&
				reply[2] <= 8 && reply[3] <= 1 && reply[4] >= 1 && reply[4] <= 3 {
				c.mu.Lock()
				c.state.Mode, c.state.ModeKnown, c.state.DataMode = reply[2], true, reply[3] == 1
				if !modeDeadline.IsZero() && modeTarget == reply[2] {
					c.state.ChangingMode = false
					modeDeadline = time.Time{}
				}
				c.mu.Unlock()
			}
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
					if state := c.Snapshot(); state.TXKnown && !state.TX {
						if err := stream.command(0x25, 1); err != nil {
							return err
						}
					}
				}
				hz, valid := civ.DecodeFrequency(reply[1:])
				if valid {
					lastFrequency, gotFrequency = time.Now(), true
					c.mu.Lock()
					c.state.Frequency, c.state.Ready, c.state.Connecting = hz, true, false
					c.state.FrequencyAt = lastFrequency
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

func (c *Client) setMessage(message string) {
	c.mu.Lock()
	c.state.Message = message
	c.mu.Unlock()
}

func (c *Client) finishTune(message string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Tuning, c.state.Message = false, message
}
