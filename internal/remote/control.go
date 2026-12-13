package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

// Radio is the control surface shared by the USB and network connections.
type Radio interface {
	SetSplit(bool) bool
	SetIncrementalTuning(bool, bool) bool
	SetTuningOffset(int) bool
	TuneOtherVFO(int64) bool
	Snapshot() civ.State
	TakeDisplaySnapshot() (civ.State, [civ.Samples]byte)
	EnsureRadioOn() bool
	SetRadioPower(bool) bool
	Tune(int64) bool
	SetMode(byte) bool
	SetFilterSlot(byte) bool
	SetFilterWidth(int) bool
	SetSpan(int64) bool
	SetScopeCenter() bool
	SetScopeMode(byte) bool
	SelectMeter(byte)
	SelectVFO(byte) bool
	EqualizeVFO() bool
	ReadBandMemory(byte, byte) bool
	RestoreBandMode(civ.BandMemory) bool
	SetPower(int) bool
	SetTuner(byte) bool
	SetRXControl(civ.RXControl, byte) bool
}

const (
	Path          = "/control/v1"
	DefaultPort   = "7300"
	PasswordError = "Contraseña incorrecta"
)

type request struct {
	Action string
	Value  int64
	Extra  byte
	Memory civ.BandMemory
}

type display struct {
	State     civ.State
	Peaks     [civ.Samples]byte
	Audio     AudioDevices
	SampledAt time.Time
}

type AudioDevices struct {
	RXInput, TXOutput string
}

func Handler(radio Radio, authenticate func(string) bool, onActivity func(), audio http.Handler, tx *TXAudio, sweep http.Handler, devices ...AudioDevices) http.Handler {
	var displayMu sync.Mutex
	var lastDisplay time.Time
	var cached display
	var audioDevices AudioDevices
	if len(devices) > 0 {
		audioDevices = devices[0]
	}
	mux := http.NewServeMux()
	if audio != nil {
		mux.Handle(audioPath, audio)
	}
	if tx != nil {
		mux.Handle(txPath, tx)
	}
	if sweep != nil {
		mux.Handle(sweepPath, sweep)
	}
	mux.HandleFunc(Path, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			displayMu.Lock()
			if time.Since(lastDisplay) >= 30*time.Millisecond {
				state, peaks := radio.TakeDisplaySnapshot()
				lastDisplay = time.Now()
				cached = display{State: state, Peaks: peaks, Audio: audioDevices, SampledAt: lastDisplay}
			}
			snapshot := cached
			displayMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(snapshot)
		case http.MethodPost:
			// A browser on another site cannot send this content type
			// without a successful CORS preflight.
			if r.Header.Get("Content-Type") != "application/json" {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				return
			}
			var cmd request
			body := http.MaxBytesReader(w, r.Body, 1024)
			decoder := json.NewDecoder(body)
			if decoder.Decode(&cmd) != nil || decoder.Decode(new(any)) != io.EOF {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if tx != nil {
				if !tx.mu.TryLock() {
					w.WriteHeader(http.StatusConflict)
					return
				}
				defer tx.mu.Unlock()
			}
			if !cmd.apply(radio) {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		peer := net.ParseIP(host)
		if peer == nil || !(peer.IsLoopback() || peer.IsPrivate() || peer.IsLinkLocalUnicast()) || r.Header.Get("Origin") != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || user != "ic-radio" || !authenticate(password) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		onActivity()
		mux.ServeHTTP(w, r)
	})
}

func (cmd request) apply(r Radio) bool {
	value := cmd.Value
	switch cmd.Action {
	case "wake":
		return r.EnsureRadioOn()
	case "shutdown":
		return r.SetRadioPower(false)
	case "split":
		return (value == 0 || value == 1) && r.SetSplit(value == 1)
	case "incremental-tuning":
		return cmd.Extra <= 1 && (value == 0 || value == 1) && r.SetIncrementalTuning(cmd.Extra == 1, value == 1)
	case "tuning-offset":
		return value >= -civ.MaxTuningOffset && value <= civ.MaxTuningOffset && r.SetTuningOffset(int(value))
	case "tune-other-vfo":
		return r.TuneOtherVFO(value)
	case "tune":
		return r.Tune(value)
	case "mode":
		return value >= 0 && value <= 8 && r.SetMode(byte(value))
	case "filter-slot":
		return value >= 1 && value <= 3 && r.SetFilterSlot(byte(value))
	case "filter-width":
		return value >= 50 && value <= 3600 && r.SetFilterWidth(int(value))
	case "span":
		return value >= 2500 && value <= 500000 && r.SetSpan(value)
	case "scope-center":
		return r.SetScopeCenter()
	case "scope-mode":
		return value >= 0 && value <= 3 && r.SetScopeMode(byte(value))
	case "meter":
		if value < 0 || value > 0x16 {
			return false
		}
		r.SelectMeter(byte(value))
		return true
	case "vfo":
		return value >= 0 && value <= 1 && r.SelectVFO(byte(value))
	case "equalize":
		return r.EqualizeVFO()
	case "read-band":
		return value >= 0 && value <= 255 && r.ReadBandMemory(byte(value), cmd.Extra)
	case "band-mode":
		return r.RestoreBandMode(cmd.Memory)
	case "power-level":
		return value >= 0 && value <= 255 && r.SetPower(int(value))
	case "tuner":
		return value >= 0 && value <= 2 && r.SetTuner(byte(value))
	case "rx-control":
		return value >= int64(civ.Preamp) && value <= int64(civ.AGC) &&
			r.SetRXControl(civ.RXControl(value), cmd.Extra)
	}
	return false
}

type pendingCommand struct {
	request
	queuedAt time.Time
}

type Client struct {
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	endpoint     string
	password     string
	http         *http.Client
	commands     []pendingCommand
	commandReady chan struct{}
	commandError string
	mu           sync.Mutex
	display      display
	connecting   bool
	lastSnapshot time.Time
	clock        snapshotClock
	meter        byte
}

var _ Radio = (*Client)(nil)
var _ Radio = (*civ.Session)(nil)

func Connect(endpoint, password string) *Client {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		ctx: ctx, cancel: cancel, done: make(chan struct{}),
		endpoint:   "http://" + endpoint,
		password:   password,
		connecting: true,
		http: &http.Client{Timeout: time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 1, ResponseHeaderTimeout: time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		commandReady: make(chan struct{}, 1),
	}
	go c.run()
	return c
}

func (c *Client) Close() {
	c.cancel()
	<-c.done
}

func (c *Client) run() {
	defer close(c.done)
	defer c.http.CloseIdleConnections()
	commandDone := make(chan struct{})
	go func() {
		defer close(commandDone)
		c.runCommands()
	}()
	defer func() { <-commandDone }()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	c.refresh()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-tick.C:
			c.refresh()
		}
	}
}

func (c *Client) runCommands() {
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var sentMeter byte
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.commandReady:
			c.mu.Lock()
			cmd := c.commands[0]
			c.commands = c.commands[1:]
			if len(c.commands) > 0 {
				c.commandReady <- struct{}{}
			}
			c.mu.Unlock()
			if time.Since(cmd.queuedAt) >= time.Second {
				c.mu.Lock()
				c.commandError = "Orden remota caducada. Vuelve a intentarlo."
				c.mu.Unlock()
				continue
			}
			if c.exchange(http.MethodPost, &cmd.request, nil) != http.StatusNoContent {
				c.mu.Lock()
				c.commandError = "La orden remota no fue aceptada. Comprueba el estado de la emisora."
				c.mu.Unlock()
			}
		case <-tick.C:
			c.mu.Lock()
			meter, connected := c.meter, c.display.State.Error == "" && !c.connecting
			c.mu.Unlock()
			if !connected {
				sentMeter = 0
			} else if meter != sentMeter && c.exchange(http.MethodPost, &request{Action: "meter", Value: int64(meter)}, nil) == http.StatusNoContent {
				sentMeter = meter
			}
		}
	}
}

func (c *Client) TakeCommandError() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	message := c.commandError
	c.commandError = ""
	return message
}

func (c *Client) refresh() bool {
	var next display
	status := c.exchange(http.MethodGet, nil, &next)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connecting = false
	if status != http.StatusOK {
		if (status == 0 || status >= 500) && time.Since(c.lastSnapshot) < 2*time.Second {
			return false
		}
		message := "Servidor remoto sin respuesta"
		if status == http.StatusUnauthorized {
			message = PasswordError
		}
		c.display = display{State: civ.State{Error: message}}
		return false
	}
	c.lastSnapshot = time.Now()
	if next.State.Sweep.Low == c.display.State.Sweep.Low && next.State.Sweep.High == c.display.State.Sweep.High {
		for i, level := range c.display.Peaks {
			next.Peaks[i] = max(next.Peaks[i], level)
		}
	}
	c.display = next
	return true
}

func (c *Client) exchange(method string, cmd *request, result *display) int {
	var body io.Reader
	if cmd != nil {
		data, err := json.Marshal(cmd)
		if err != nil {
			return 0
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(c.ctx, method, c.endpoint+Path, body)
	if err != nil {
		return 0
	}
	req.SetBasicAuth("ic-radio", c.password)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if result != nil && resp.StatusCode == http.StatusOK {
		if json.NewDecoder(io.LimitReader(resp.Body, 32768)).Decode(result) != nil {
			return 0
		}
		c.clock.localize(result, time.Now(), resp.Header.Get("Date"))
	}
	return resp.StatusCode
}

type snapshotClock struct {
	server, client time.Time
}

func (c *snapshotClock) localize(d *display, received time.Time, httpDate string) {
	serverTime := d.SampledAt
	if serverTime.IsZero() {
		if date, err := http.ParseTime(httpDate); err == nil {
			// Older servers only supply a Date header rounded to whole seconds.
			serverTime = date.Add(500 * time.Millisecond)
		} else {
			return
		}
	}
	// Keep the same mapping across polls so an unchanged sweep continues
	// to have the same timestamp for the waterfall and peak processing.
	drift := serverTime.Sub(c.server) - received.Sub(c.client)
	if c.server.IsZero() || drift > 2*time.Second || drift < -2*time.Second {
		c.server, c.client = serverTime, received
	}
	s := &d.State
	shift := func(at *time.Time) {
		if !at.IsZero() {
			*at = c.client.Add(at.Sub(c.server))
		}
	}
	for _, at := range []*time.Time{
		&s.LastReply, &s.FrequencyAt, &s.Sweep.At, &s.TXSweep.At, &s.TXSince,
		&s.TunerAt, &s.PowerAt, &s.SplitAt, &s.TXAt, &s.VFOAt, &s.VFOEqualizedAt, &s.Band.At,
		&s.ScopeDuringTXAt, &s.ScopeModeAt, &s.ScopeRefAt,
		&s.IF.ModeAt, &s.IF.WidthAt,
		&s.Tuning.OffsetAt, &s.Tuning.RITAt, &s.Tuning.DeltaTXAt, &s.Tuning.OtherVFOAt,
	} {
		shift(at)
	}
	for i := range s.MeterAt {
		shift(&s.MeterAt[i])
	}
	for i := range s.RX {
		shift(&s.RX[i].At)
	}
	for i := range s.IF.PBTAt {
		shift(&s.IF.PBTAt[i])
	}
}

func (c *Client) Snapshot() civ.State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.display.State
}

func (c *Client) Connecting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connecting
}

func (c *Client) AudioDevices() AudioDevices {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.display.Audio
}

func (c *Client) TakeDisplaySnapshot() (civ.State, [civ.Samples]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	peaks := c.display.Peaks
	c.display.Peaks = [civ.Samples]byte{}
	return c.display.State, peaks
}

func (c *Client) send(cmd request) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil {
		return false
	}
	next := pendingCommand{request: cmd, queuedAt: time.Now()}
	if end := len(c.commands) - 1; end >= 0 &&
		(cmd.Action == "tune" || cmd.Action == "tune-other-vfo") && c.commands[end].Action == cmd.Action {
		c.commands[end] = next
		return true
	}
	if len(c.commands) >= 16 {
		return false
	}
	if len(c.commands) == 0 {
		c.commandReady <- struct{}{}
	}
	c.commands = append(c.commands, next)
	return true
}

func (c *Client) EnsureRadioOn() bool { return c.send(request{Action: "wake"}) }
func (c *Client) SetRadioPower(on bool) bool {
	if on {
		return c.EnsureRadioOn()
	}
	return c.send(request{Action: "shutdown"})
}
func (c *Client) Tune(hz int64) bool      { return c.send(request{Action: "tune", Value: hz}) }
func (c *Client) SetMode(mode byte) bool  { return c.send(request{Action: "mode", Value: int64(mode)}) }
func (c *Client) SetSpan(span int64) bool { return c.send(request{Action: "span", Value: span}) }
func (c *Client) SetScopeCenter() bool    { return c.send(request{Action: "scope-center"}) }
func (c *Client) SetScopeMode(mode byte) bool {
	return mode <= 3 && c.send(request{Action: "scope-mode", Value: int64(mode)})
}
func (c *Client) SelectMeter(meter byte) {
	c.mu.Lock()
	c.meter = meter
	c.mu.Unlock()
}
func (c *Client) SelectVFO(vfo byte) bool { return c.send(request{Action: "vfo", Value: int64(vfo)}) }
func (c *Client) EqualizeVFO() bool       { return c.send(request{Action: "equalize"}) }
func (c *Client) ReadBandMemory(band, register byte) bool {
	return c.send(request{Action: "read-band", Value: int64(band), Extra: register})
}
func (c *Client) RestoreBandMode(memory civ.BandMemory) bool {
	return c.send(request{Action: "band-mode", Memory: memory})
}
func (c *Client) SetPower(level int) bool {
	return c.send(request{Action: "power-level", Value: int64(level)})
}
func (c *Client) SetTuner(tuner byte) bool {
	return c.send(request{Action: "tuner", Value: int64(tuner)})
}
func (c *Client) SetRXControl(control civ.RXControl, value byte) bool {
	return c.send(request{Action: "rx-control", Value: int64(control), Extra: value})
}

func (c *Client) SetSplit(on bool) bool {
	return c.send(request{Action: "split", Value: boolValue(on)})
}

func (c *Client) SetIncrementalTuning(transmit, on bool) bool {
	return c.send(request{Action: "incremental-tuning", Value: boolValue(on), Extra: byte(boolValue(transmit))})
}

func (c *Client) SetTuningOffset(hz int) bool {
	return c.send(request{Action: "tuning-offset", Value: int64(hz)})
}

func (c *Client) SetFilterSlot(slot byte) bool {
	return c.send(request{Action: "filter-slot", Value: int64(slot)})
}

func (c *Client) SetFilterWidth(hz int) bool {
	return c.send(request{Action: "filter-width", Value: int64(hz)})
}

func (c *Client) TuneOtherVFO(hz int64) bool {
	return c.send(request{Action: "tune-other-vfo", Value: hz})
}

func boolValue(on bool) int64 {
	if on {
		return 1
	}
	return 0
}
