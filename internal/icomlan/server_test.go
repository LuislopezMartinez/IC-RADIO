package icomlan

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/audioopus"
	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
)

type bridgeTestRadio struct {
	mu            sync.Mutex
	frequency     int64
	mode          byte
	tx            bool
	hideTX        bool
	hideFrequency bool
	off           bool
	modSource     byte
	model         byte
	nrLevel       [2]byte
}

func (r *bridgeTestRadio) SetRadioPower(on bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.off = !on
	return true
}

func (r *bridgeTestRadio) Snapshot() civ.State {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	frequencyAt := now
	sweep := civ.Sweep{Low: r.frequency - 5000, High: r.frequency + 5000, Center: r.frequency, At: now}
	sweep.Levels[3] = 92
	if r.hideFrequency {
		frequencyAt = time.Time{}
		sweep = civ.Sweep{}
	}
	return civ.State{Frequency: r.frequency, FrequencyAt: frequencyAt, TXKnown: !r.tx || !r.hideTX, TX: r.tx, TXAt: now,
		PoweredOff: r.off, Sweep: sweep, TXSweep: sweep}
}

func (r *bridgeTestRadio) Exchange(_ context.Context, data []byte) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch data[0] {
	case 5:
		r.frequency, _ = civ.DecodeFrequency(data[1:])
		return []byte{0xfb}, nil
	case 6:
		r.mode = data[1]
		return []byte{0xfb}, nil
	case 0x0f:
		return []byte{0x0f, 0}, nil
	case 0x14:
		if len(data) >= 2 && data[1] == 6 {
			if len(data) == 4 {
				r.nrLevel = [2]byte{data[2], data[3]}
				return []byte{0xfb}, nil
			}
			return []byte{0x14, 6, r.nrLevel[0], r.nrLevel[1]}, nil
		}
	case 0x19:
		return []byte{0x19, 0, r.model}, nil
	case 0x1a:
		if len(data) >= 4 {
			switch data[3] {
			case 0x65, 0x81:
				return append(data[:4:4], 1, 0x28), nil
			case 0x66, 0x84:
				if len(data) == 5 {
					r.modSource = data[4]
					return []byte{0xfb}, nil
				}
				return append(data[:4:4], r.modSource), nil
			}
			if data[1] == 0 && len(data) == 4 && data[2] == 0 {
				return append(data[:4:4], 0xff), nil
			}
		}
	case 0x26:
		return []byte{0x26, 0, r.mode, 0, 1}, nil
	case 0x15:
		return []byte{0x15, data[1], 0, 0x50}, nil
	}
	return nil, errors.New("sin respuesta de prueba")
}

func TestRemoteIPClientAgainstUSBBridge(t *testing.T) {
	t.Run("PCM", func(t *testing.T) { testRemoteIPClientAgainstUSBBridge(t, false, 0x94) })
	t.Run("MK2 by USB", func(t *testing.T) { testRemoteIPClientAgainstUSBBridge(t, false, 0xb6) })
	t.Run("Opus", func(t *testing.T) {
		codec, err := audioopus.New()
		if err != nil {
			t.Skip(err)
		}
		codec.Close()
		testRemoteIPClientAgainstUSBBridge(t, true, 0x94)
	})
}

func testRemoteIPClientAgainstUSBBridge(t *testing.T, useOpus bool, model byte) {
	radio := &bridgeTestRadio{frequency: 7100000, mode: 1, model: model}
	source, level := "MIC", byte(0x65)
	if model == 0xb6 {
		radio.modSource = 5
		source, level = "LAN", 0x81
	}
	rx := make(chan []byte, 1)
	writes := make(chan []float32, 4)
	tx := &BridgeTX{
		Ready: func() bool { return !radio.Snapshot().TX },
		Keyed: func() bool { return radio.Snapshot().TX },
		Key: func(on bool) error {
			radio.mu.Lock()
			defer radio.mu.Unlock()
			radio.tx = on
			return nil
		},
		Start: func() error { return nil },
		Stop:  func() {},
		Write: func(samples []float32) {
			select {
			case writes <- samples:
			default:
			}
		},
	}
	const secret = "radioTest~9"
	cfg := ServerConfig{Username: "ic-radio", Authenticate: func(password string) bool { return password == secret },
		Radio: radio, RX: rx, TX: tx, Sweep: func(ctx context.Context, request swr.Request, report func(swr.Report)) error {
			report(swr.Report{Status: "Midiendo"})
			if request.Count == 5 {
				<-ctx.Done()
				report(swr.Report{Status: "Barrido detenido", Final: true})
			} else {
				report(swr.Report{Points: request.ValidatedPoints(), Status: "Barrido completado", Final: true})
			}
			return nil
		}}
	var server *Server
	for range 10 {
		probe := listenTestUDP(t)
		cfg.Port = uint16(probe.LocalAddr().(*net.UDPAddr).Port)
		_ = probe.Close()
		if candidate, err := Listen(cfg); err == nil {
			server = candidate
			break
		}
	}
	if server == nil {
		t.Fatal("no hay tres puertos UDP consecutivos libres")
	}
	defer server.Close()
	server.opusAvailable = useOpus
	serverCtx, cancelServer := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(serverCtx) }()
	defer func() {
		cancelServer()
		if err := <-serverDone; err != nil {
			t.Error(err)
		}
	}()
	// A user switching from a direct radio may have left its CI-V address stored.
	clientCfg := Config{Host: "127.0.0.1", Port: cfg.Port, Address: 0x94, Username: cfg.Username, Password: "incorrect"}
	rejected := Connect(clientCfg)
	awaitTestState(t, rejected, nil, func(s State) bool { return !s.Connecting && !s.Ready && s.Message != "" })
	rejected.Close()
	clientCfg.Password = secret
	c := Connect(clientCfg)
	defer c.Close()
	awaitTestState(t, c, nil, func(s State) bool {
		return s.USBBridge && s.Ready && s.Frequency == 7100000 && s.AudioReady && s.TXKnown
	})
	awaitTestState(t, c, nil, func(s State) bool { return s.Sweep.Levels[3] == 92 && s.ModeKnown })
	if !c.Operation().SetRXControl(civ.NoiseReductionLevel, 102) {
		t.Fatal("NR level write rejected")
	}
	awaitTestState(t, c, nil, func(s State) bool {
		return c.Operation().Snapshot().RX[civ.NoiseReductionLevel].Value == 102
	})
	if !c.Operation().Tune(7200000) {
		t.Fatal("tune rejected")
	}
	awaitTestState(t, c, nil, func(s State) bool { return s.Frequency == 7200000 && !s.Tuning })
	if !c.Operation().SetMode(0) {
		t.Fatal("mode rejected")
	}
	awaitTestState(t, c, nil, func(s State) bool { return s.Mode == 0 && !s.ChangingMode })
	if !useOpus {
		modCtx, cancel := context.WithTimeout(serverCtx, 15*time.Second)
		defer cancel()
		changes, err := civ.ReadModulation(modCtx, c.ModulationExchange, false)
		if err != nil || len(changes) != 1 || changes[0].Before != source || changes[0].After != "USB" {
			t.Fatalf("USB modulation setup: %+v, %v", changes, err)
		}
		if err := civ.ApplyModulation(modCtx, c.ModulationExchange, false, changes); err != nil {
			t.Fatal(err)
		}
		if data, err := c.BackupExchange(modCtx, []byte{0x1a, 5, 0, level}); err != nil || len(data) != 6 {
			t.Fatalf("USB MOD level backup: % X, %v", data, err)
		}
		memory, err := c.BackupExchange(modCtx, []byte{0x1a, 0, 0, 1})
		if err != nil || len(memory) != 5 || memory[4] != 0xff {
			t.Fatalf("memory backup through bridge: % X, %v", memory, err)
		}
	}
	if c.Snapshot().OpusAudio != useOpus {
		t.Fatal("unexpected negotiated codec")
	}
	pcm := []byte{0, 64, 0, 192}
	if useOpus {
		pcm = make([]byte, 1920)
		for i := 0; i < len(pcm)/2; i++ {
			sample := int16(14000 * math.Sin(2*math.Pi*440*float64(i)/48000))
			binary.LittleEndian.PutUint16(pcm[2*i:], uint16(sample))
		}
	}
	checkAudio := func(direction string, samples []float32) {
		t.Helper()
		if !useOpus {
			if len(samples) != 2 || samples[0] != .5 || samples[1] != -.5 {
				t.Fatalf("%s: %v", direction, samples)
			}
			return
		}
		var peak float32
		for _, sample := range samples {
			peak = max(peak, sample, -sample)
		}
		if len(samples) != 960 || peak < .1 {
			t.Fatalf("%s: %d samples with peak %.3f", direction, len(samples), peak)
		}
	}
	rx <- pcm
	select {
	case samples := <-c.RXAudio():
		checkAudio("RX", samples)
	case <-time.After(2 * time.Second):
		t.Fatal("no RX audio")
	}
	ctx, cancel := context.WithCancel(serverCtx)
	defer cancel()
	blocks := make(chan []byte, 2)
	blocks <- []byte{0, 0}
	done := make(chan error, 1)
	go func() { done <- c.Transmit(ctx, blocks) }()
	awaitTestState(t, c, nil, func(s State) bool { return s.TX })
	blocks <- pcm
	select {
	case samples := <-writes:
		checkAudio("TX", samples)
	case <-time.After(time.Second):
		t.Fatal("no TX audio")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil || radio.Snapshot().TX {
			t.Fatalf("PTT no liberado: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sin confirmación de RX")
	}
	if !useOpus && model == 0x94 {
		lossCtx, cancelLoss := context.WithCancel(serverCtx)
		defer cancelLoss()
		lossBlocks := make(chan []byte)
		lossDone := make(chan error, 1)
		go func() { lossDone <- c.Transmit(lossCtx, lossBlocks) }()
		// Keep sending audio so that only the CI-V confirmation can expire.
		go func() {
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-lossCtx.Done():
					return
				case <-tick.C:
					select {
					case lossBlocks <- pcm:
					case <-lossCtx.Done():
						return
					}
				}
			}
		}()
		awaitTestState(t, c, nil, func(s State) bool { return s.TX })
		select {
		case <-writes:
		case <-time.After(time.Second):
			t.Fatal("sin audio antes de simular la pérdida de confirmación")
		}
		radio.mu.Lock()
		radio.hideFrequency = true
		radio.mu.Unlock()
		select {
		case err := <-lossDone:
			t.Fatalf("se cortó TX mientras seguía llegando CI-V sin frecuencia: %v", err)
		case <-time.After(5500 * time.Millisecond):
		}
		if state := c.Operation().Snapshot(); !state.TXKnown || !state.TX ||
			time.Since(state.LastReply) >= time.Second || time.Since(state.FrequencyAt) < 5*time.Second {
			t.Fatal("el enlace CI-V no siguió activo durante la pérdida de lecturas de frecuencia")
		}
		radio.mu.Lock()
		radio.hideFrequency = false
		radio.mu.Unlock()
		awaitTestState(t, c, nil, func(s State) bool { return s.TX && time.Since(s.FrequencyAt) < time.Second })
		radio.mu.Lock()
		radio.hideTX = true
		radio.mu.Unlock()
		select {
		case err := <-lossDone:
			if err == nil || err.Error() != "se perdió el estado RX/TX por CI-V" || radio.Snapshot().TX {
				t.Fatalf("pérdida de CI-V: error %v, TX físico %v", err, radio.Snapshot().TX)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("el PTT no volvió a RX tras perder CI-V")
		}
		cancelLoss()
		radio.mu.Lock()
		radio.hideTX = false
		radio.mu.Unlock()

		silentBlocks := make(chan []byte, 2)
		silentBlocks <- pcm
		silentBlocks <- pcm
		silentDone := make(chan error, 1)
		go func() { silentDone <- c.Transmit(serverCtx, silentBlocks) }()
		awaitTestState(t, c, nil, func(s State) bool { return s.TX })
		select {
		case err := <-silentDone:
			if err == nil || err.Error() != "se interrumpió el audio TX del micrófono" ||
				radio.Snapshot().TX || !c.Snapshot().Ready {
				t.Fatalf("corte de audio: error %v, TX físico %v, conectado %v", err, radio.Snapshot().TX, c.Snapshot().Ready)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("el PTT no volvió a RX tras perder el audio")
		}
	}
	awaitTestState(t, c, nil, func(s State) bool { return s.BridgeSWR && s.BridgePower && !s.TX })
	for _, count := range []int{3, 5} {
		sweepCtx, cancelSweep := context.WithTimeout(serverCtx, 4*time.Second)
		var final swr.Report
		err := c.Sweep(sweepCtx, swr.Request{Center: 7200000, Step: 10000, Count: count}, func(report swr.Report) {
			if report.Status == "Midiendo" && count == 5 {
				cancelSweep()
			}
			if report.Final {
				final = report
			}
		})
		cancelSweep()
		if err != nil || !final.Final || count == 3 && len(final.Points) != count ||
			count == 5 && final.Status != "Barrido detenido" {
			t.Fatalf("barrido %d: %+v, %v", count, final, err)
		}
	}
	awaitTestState(t, c, nil, func(s State) bool { return time.Since(s.standbyAllowedAt) < 3*time.Second })
	awaitTestState(t, c, nil, func(s State) bool { return c.RequestStandby() || s.PowerPending })
	awaitTestState(t, c, nil, func(s State) bool { return s.Standby })
	if !radio.Snapshot().PoweredOff {
		t.Fatal("el puente confirmó apagado sin confirmación USB")
	}
	c.Close()
	clientCfg.WakeOnConnect = true
	reconnected := Connect(clientCfg)
	defer reconnected.Close()
	awaitTestState(t, reconnected, nil, func(s State) bool { return s.Ready && s.Frequency == 7200000 })
	if radio.Snapshot().PoweredOff {
		t.Fatal("la orden de despertar no llegó al puerto USB")
	}
}
