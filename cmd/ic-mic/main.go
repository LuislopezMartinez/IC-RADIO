package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/LuislopezMartinez/IC-RADIO/internal/swr"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	audio "github.com/LuislopezMartinez/IC-DSP/audio-processing-core"
	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	appfonts "github.com/LuislopezMartinez/IC-RADIO/assets/fonts"
	"github.com/LuislopezMartinez/IC-RADIO/internal/mobile"
	"github.com/LuislopezMartinez/IC-RADIO/internal/ptt"
	"github.com/LuislopezMartinez/IC-RADIO/internal/wdsp"
	rl "github.com/gen2brain/raylib-go/raylib"
)

const (
	viewW              = 1600
	viewH              = 900
	spectrumMinHz      = 100.0
	spectrumMaxHz      = 10000.0
	spectrumVisualBars = 96
	stateRX            = "rx_listening"
	stateTXReady       = "tx_ready"
	stateTransmitting  = "transmitting"
	stateError         = "error"
	maxTXDuration      = 3 * time.Minute
)

var color = struct {
	bg, panel, panel2, border, text, muted, signal, green, amber, red rl.Color
}{
	rl.NewColor(8, 8, 9, 255), rl.NewColor(12, 12, 14, 255), rl.NewColor(23, 23, 26, 255),
	rl.NewColor(80, 80, 85, 255), rl.NewColor(246, 248, 248, 255), rl.NewColor(169, 170, 175, 255),
	rl.NewColor(111, 227, 112, 255), rl.NewColor(110, 242, 74, 255), rl.NewColor(255, 190, 40, 255), rl.NewColor(240, 38, 56, 255),
}

var dspColor = struct {
	text, muted, amber, border rl.Color
}{
	rl.NewColor(241, 241, 243, 255), rl.NewColor(172, 173, 178, 255),
	rl.NewColor(255, 90, 103, 255), rl.NewColor(82, 82, 88, 225),
}

var controlColor = struct {
	well, track, inactive, active, activeEdge, eqLine rl.Color
}{
	rl.NewColor(19, 19, 22, 255), rl.NewColor(40, 40, 44, 255), rl.NewColor(52, 52, 57, 255),
	rl.NewColor(255, 90, 103, 255), rl.NewColor(162, 26, 41, 255), rl.NewColor(239, 240, 241, 255),
}

// RX and TX share the same controls, with green and red accents respectively.
var editorColor = struct {
	accent, edge, fill, outline rl.Color
}{
	accent:  rl.NewColor(255, 90, 103, 255),
	edge:    rl.NewColor(162, 26, 41, 255),
	fill:    rl.NewColor(66, 16, 24, 255),
	outline: rl.NewColor(255, 90, 103, 95),
}

func selectEditorColors(mode string) {
	if mode == "rx" {
		editorColor.accent = rl.NewColor(121, 231, 101, 255)
		editorColor.edge = rl.NewColor(52, 118, 47, 255)
		editorColor.fill = rl.NewColor(25, 57, 26, 255)
		editorColor.outline = rl.NewColor(121, 231, 101, 95)
		return
	}
	editorColor.accent = rl.NewColor(255, 74, 89, 255)
	editorColor.edge = rl.NewColor(162, 26, 41, 255)
	editorColor.fill = rl.NewColor(68, 18, 26, 255)
	editorColor.outline = rl.NewColor(255, 74, 89, 95)
}

var regularFont, semiboldFont, militaryFont, displayFont rl.Font

type testToneProcessor struct {
	capture          *captureRecorder
	captureTX        func() bool
	mobileMic        atomic.Pointer[mobile.Peer]
	swrRunning       atomic.Bool
	swrToneUntil     atomic.Int64
	base             *audio.Processor
	monitor          sampleMonitor
	enabled          atomic.Bool
	frequencyHz      atomic.Int64
	phase            float64
	fadeMu           sync.Mutex
	fadeRemaining    int64
	fadeTotal        int64
	safetyHighFrames int
	safetyLowFrames  int
	safetyGain       float64
	safetyActive     atomic.Bool
	safetyReset      atomic.Bool
	sequencer        *signalSequencer
}

type sampleMonitor interface {
	Write([]float32)
}

func (p *testToneProcessor) Process(samples []float32) {
	p.process(samples, p.monitor)
	if p.capture != nil && p.capture.active.Load() != nil && p.captureTX() {
		p.capture.add(samples, true)
	}
}

func (p *testToneProcessor) process(samples []float32, monitor sampleMonitor) {
	if p.swrRunning.Load() {
		clear(samples)
		if time.Now().UnixNano() < p.swrToneUntil.Load() {
			const step = 2 * math.Pi * swr.ToneHz / audio.DefaultSampleRate
			for i := range samples {
				samples[i] = float32(.15 * math.Sin(p.phase))
				p.phase += step
				if p.phase >= 2*math.Pi {
					p.phase -= 2 * math.Pi
				}
			}
		}
		return
	}
	signaling := p.sequencer != nil && p.sequencer.Render(samples)
	if !signaling && p.enabled.Load() {
		frequency := max(int64(0), min(int64(5000), p.frequencyHz.Load()))
		phaseStep := 2 * math.Pi * float64(frequency) / audio.DefaultSampleRate
		for i := range samples {
			if frequency == 0 {
				samples[i] = 0
			} else {
				samples[i] = float32(.1 * math.Sin(p.phase))
			}
			p.phase += phaseStep
			if p.phase >= 2*math.Pi {
				p.phase -= 2 * math.Pi
			}
		}
	}
	if signaling {
		// Keep the voice DSP advancing towards silence, but do not pass its old
		// filter/echo state into a freshly started signaling tone. That state
		// transition otherwise produces an audible click when PTT opens.
		decay := make([]float32, len(samples))
		p.base.Process(decay)
	} else {
		p.base.Process(samples)
	}
	energy := 0.0
	for _, sample := range samples {
		energy += float64(sample * sample)
	}
	rms := 0.0
	if len(samples) > 0 {
		rms = math.Sqrt(energy / float64(len(samples)))
	}
	if p.safetyReset.Swap(false) {
		p.safetyHighFrames, p.safetyLowFrames, p.safetyGain = 0, 0, 1
		p.safetyActive.Store(false)
	}
	if rms >= .86 {
		p.safetyHighFrames += len(samples)
		p.safetyLowFrames = 0
	} else if p.safetyActive.Load() && rms < .65 {
		p.safetyLowFrames += len(samples)
		p.safetyHighFrames = 0
	} else if !p.safetyActive.Load() {
		p.safetyHighFrames = 0
	}
	if p.safetyHighFrames >= int(audio.DefaultSampleRate*.3) {
		p.safetyActive.Store(true)
	}
	if p.safetyActive.Load() && p.safetyLowFrames >= int(audio.DefaultSampleRate*.25) {
		p.safetyActive.Store(false)
		p.safetyLowFrames = 0
	}
	if p.safetyGain == 0 {
		p.safetyGain = 1
	}
	targetSafetyGain := 1.0
	if p.safetyActive.Load() {
		targetSafetyGain = max(.3, min(1.0, .70/max(rms, .001)))
	}
	rate := .025
	if targetSafetyGain < p.safetyGain {
		rate = .15
	}
	p.safetyGain += rate * (targetSafetyGain - p.safetyGain)
	for i := range samples {
		samples[i] *= float32(p.safetyGain)
	}
	p.fadeMu.Lock()
	for i := range samples {
		if p.fadeRemaining <= 0 || p.fadeTotal <= 0 {
			break
		}
		gain := 1 - float64(p.fadeRemaining)/float64(p.fadeTotal)
		samples[i] *= float32(max(0.0, min(1.0, gain)))
		p.fadeRemaining--
	}
	p.fadeMu.Unlock()
	if monitor != nil {
		if signaling {
			preview := make([]float32, len(samples))
			gain := float32(p.sequencer.CueVolume())
			for i := range samples {
				preview[i] = samples[i] * gain
			}
			monitor.Write(preview)
		} else {
			monitor.Write(samples)
		}
	}
}

func (p *testToneProcessor) startFade(milliseconds float64) {
	p.fadeMu.Lock()
	defer p.fadeMu.Unlock()
	p.fadeTotal = int64(max(0.0, milliseconds) * audio.DefaultSampleRate / 1000)
	p.fadeRemaining = p.fadeTotal
}

func (p *testToneProcessor) cancelFade() {
	p.fadeMu.Lock()
	p.fadeRemaining, p.fadeTotal = 0, 0
	p.fadeMu.Unlock()
}

func (p *testToneProcessor) resetSafety() {
	p.safetyReset.Store(true)
}

type settings struct {
	WindowsTXOutput         string                     `json:"windows_tx_output,omitempty"`
	RemoteIPWindowsTXOutput string                     `json:"remote_ip_windows_tx_output,omitempty"`
	RFNoiseFloor            map[byte][2]rfNoiseProfile `json:"rf_noise_floor,omitempty"`
	RFNoiseByBand           map[byte]rfNoiseProfile    `json:"rf_noise_floor_by_band,omitempty"`
	SWRHistory              map[byte]swrSavedSweep     `json:"swr_history,omitempty"`
	SWROverlay              bool                       `json:"swr_overlay,omitempty"`
	CIVAddress              string                     `json:"civ_address"`
	RemoteMode              bool                       `json:"remote_mode"`
	ConnectionMode          connectionMode             `json:"connection_mode,omitempty"`
	IcomLANHost             string                     `json:"icom_lan_host,omitempty"`
	IcomLANPort             string                     `json:"icom_lan_port,omitempty"`
	IcomLANUser             string                     `json:"icom_lan_user,omitempty"`
	IcomLANSecret           []byte                     `json:"icom_lan_secret,omitempty"`
	IcomLANAddress          string                     `json:"icom_lan_civ,omitempty"`
	RemoteHost              string                     `json:"remote_host"`
	RemotePort              string                     `json:"remote_port"`
	RemoteRXOutput          string                     `json:"remote_rx_output,omitempty"`
	RemoteTXInput           string                     `json:"remote_tx_input,omitempty"`
	RemoteIPMobileTX        bool                       `json:"remote_ip_mobile_tx,omitempty"`
	RemoteIPMobileRX        bool                       `json:"remote_ip_mobile_rx,omitempty"`
	RemoteMonitor           bool                       `json:"remote_monitor_enabled,omitempty"`
	MobileEnabled           bool                       `json:"mobile_enabled,omitempty"`
	MobileKey               string                     `json:"mobile_key,omitempty"`
	MobileTXInput           bool                       `json:"mobile_tx_input,omitempty"`
	MobileRXOutput          bool                       `json:"mobile_rx_output,omitempty"`
	DisableCIV              bool                       `json:"disable_civ"`
	Version                 int                        `json:"version"`
	Input                   string                     `json:"input"`
	Output                  string                     `json:"output"`
	COM                     string                     `json:"com"`
	Config                  audio.Config               `json:"dsp"`
	FiltersEnabled          bool                       `json:"filters_enabled"`
	GainEnabled             bool                       `json:"gain_enabled"`
	PTTMode                 string                     `json:"ptt_mode"`
	PTTKey                  int32                      `json:"ptt_key"`
	PTTCtrl                 bool                       `json:"ptt_ctrl"`
	PTTAlt                  bool                       `json:"ptt_alt"`
	PTTShift                bool                       `json:"ptt_shift"`
	RXInput                 string                     `json:"rx_input"`
	RXOutput                string                     `json:"rx_output"`
	RXFollowDefault         bool                       `json:"rx_follow_default_output"`
	RXConfig                audio.Config               `json:"rx_dsp"`
	RXFilters               bool                       `json:"rx_filters_enabled"`
	RXGain                  bool                       `json:"rx_gain_enabled"`
	RXEmphasis              bool                       `json:"rx_emphasis_enabled"`
	RXEmphasisMode          string                     `json:"rx_emphasis_mode"`
	RXEmphasisMix           float64                    `json:"rx_emphasis_amount"`
	RXWDSP                  wdsp.Config                `json:"rx_wdsp"`
	TXActiveTab             int                        `json:"tx_active_tab"`
	RXActiveTab             int                        `json:"rx_active_tab"`
	MonitorEnabled          bool                       `json:"tx_monitor_enabled"`
	AlwaysOnTop             bool                       `json:"always_on_top"`
	USBDial                 usbDialSettings            `json:"usb_dial"`
	TestToneHz              float64                    `json:"test_tone_hz"`
	TXFadeEnabled           bool                       `json:"tx_fade_enabled"`
	TXFadeMS                float64                    `json:"tx_fade_ms"`
	GlobalPresets           [3]globalPreset            `json:"global_presets"`
	Signaling               signalingSettings          `json:"signaling"`
}

type globalPreset struct {
	Saved          bool         `json:"saved"`
	Name           string       `json:"name"`
	TXConfig       audio.Config `json:"tx_dsp"`
	TXFilters      bool         `json:"tx_filters_enabled"`
	TXGain         bool         `json:"tx_gain_enabled"`
	RXConfig       audio.Config `json:"rx_dsp"`
	RXFilters      bool         `json:"rx_filters_enabled"`
	RXGain         bool         `json:"rx_gain_enabled"`
	RXEmphasis     bool         `json:"rx_emphasis_enabled"`
	RXEmphasisMode string       `json:"rx_emphasis_mode"`
	RXEmphasisMix  float64      `json:"rx_emphasis_amount"`
	TestToneHz     float64      `json:"test_tone_hz"`
	TXFadeEnabled  bool         `json:"tx_fade_enabled"`
	TXFadeMS       float64      `json:"tx_fade_ms"`
}

type viewState struct {
	processor      *audio.Processor
	engine         *audioio.Engine
	config         audio.Config
	inputs         []audioio.Device
	outputs        []audioio.Device
	inIndex        int
	outIndex       int
	spectrum       []float32
	filtersEnabled bool
	gainEnabled    bool
	activeTab      int
}

type app struct {
	captures                capturePanel
	closeWindowsCapture     func()
	usbDial                 usbDial
	updates                 appUpdates
	radio                   radioPanel
	processor               *audio.Processor
	engine                  *audioio.Engine
	ptt                     ptt.Controller
	config                  audio.Config
	settings                settings
	inputs                  []audioio.Device
	outputs                 []audioio.Device
	ports                   []ptt.Port
	inIndex                 int
	outIndex                int
	comIndex                int
	message                 string
	txSince                 time.Time
	spectrum                []float32
	spectrumDisplay         []float32
	spectrumAverage         []float32
	spectrumPeak            []float32
	spectrumPeakHold        []float32
	activeTab               int
	dragEQ                  int
	cutoffDrag              int
	controlDrag             int
	notchDrag               int
	echoDrag                int
	txGainDrag              bool
	presetOverwrite         int
	presetNameDraft         string
	configPanel             configPanel
	capturingPTTKey         bool
	keyPTTActive            bool
	mousePTTActive          bool
	openDeviceMenu          int
	deviceMenuScroll        int
	mode                    string
	txView                  viewState
	rxView                  viewState
	radioState              string
	pttStartedFromRX        bool
	txSignal                *testToneProcessor
	monitor                 *audioio.PlaybackMonitor
	defaultOutputName       string
	lastDefaultEndpointName string
	lastDefaultCheck        time.Time
	safetyWasMuted          bool
	voiceOriginalPreview    bool
	rxWDSP                  *wdsp.Chain
	localRXAudio            connectedRXAudio
	mobile                  mobileMic
	signalTab               string
	signalSelected          int
	signalDrag              int
	signalPaletteDrag       string
	signalPianoBase         int
	signalSequencer         *signalSequencer
	signalPreview           bool
	signalEnding            bool
	signalEndDeadline       time.Time
	signalMonitorTemporary  bool
	signalEditingCallsign   bool
}

func main() {
	p := audio.NewProcessor(audio.DefaultSampleRate)
	monitor, monitorErr := audioio.NewPlaybackMonitor()
	signalSequencer := newSignalSequencer()
	txSignal := &testToneProcessor{base: p, monitor: monitor, sequencer: signalSequencer}
	e, err := audioio.New(txSignal)
	if err != nil {
		panic(err)
	}
	a := &app{processor: p, engine: e, config: audio.DefaultConfig(), spectrum: make([]float32, 257), dragEQ: -1, cutoffDrag: -1, controlDrag: -1, notchDrag: -1, echoDrag: -1, presetOverwrite: -1, openDeviceMenu: -1, mode: "tx", radioState: stateTXReady, txSignal: txSignal, monitor: monitor, signalSequencer: signalSequencer, signalSelected: -1, signalDrag: -1, signalPianoBase: 48}
	txSignal.capture, txSignal.captureTX = &a.captures.recorder, a.ptt.TX
	a.localRXAudio.capture = &a.captures.recorder
	defer a.captures.close()
	defer func() {
		a.radio.swr.close()
		a.consumeSWRReports()
		a.closeRemoteMonitor()
		a.stopRemoteTX()
		a.stopRemoteAudio()
		if a.radio.remote != nil {
			a.radio.remote.Close()
		}
		if a.radio.remoteIP != nil {
			a.radio.remoteIP.Close()
		}
		_ = a.ptt.SetTX(false)
		a.ptt.Close()
		a.stopLocalWindowsAudio()
		if a.txView.engine != nil {
			a.txView.engine.Close()
		} else {
			e.Close()
		}
		if a.rxView.engine != nil {
			a.rxView.engine.Close()
		}
		if a.rxWDSP != nil {
			a.rxWDSP.Close()
		}
		if a.monitor != nil {
			a.monitor.Close()
		}
	}()
	a.load()
	a.localRXAudio.toMobile.Store(a.settings.MobileRXOutput)
	a.startMobile()
	defer a.stopMobile()
	a.radio.swr.history = a.settings.SWRHistory
	a.radio.swr.show = a.settings.SWROverlay
	a.signalSequencer.SetCueVolume(a.settings.Signaling.RXCueVolume)
	a.txSignal.frequencyHz.Store(int64(math.Round(a.settings.TestToneHz)))
	a.refreshDevices()
	a.applyDSP()
	a.activeTab = validTab(a.settings.TXActiveTab)
	a.txView = a.snapshotView()
	rxProcessor := audio.NewProcessor(audio.DefaultSampleRate)
	a.rxWDSP = wdsp.NewChain(rxProcessor)
	a.rxWDSP.Configure(a.settings.RXWDSP)
	a.localRXAudio.dsp = a.rxWDSP
	rxEngine, err := audioio.New(&a.localRXAudio)
	if err != nil {
		panic(err)
	}
	rxConfig := a.settings.RXConfig
	if rxConfig.HighCutHz == 0 {
		rxConfig = audio.DefaultConfig()
		rxConfig.LowCutHz, rxConfig.HighCutHz = 100, 4000
	}
	rxConfig.LowCutHz = max(spectrumMinHz, rxConfig.LowCutHz)
	applyRXEmphasis(&rxConfig, a.settings.RXEmphasis, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix)
	rxInputs, rxOutputs := rxEngine.Inputs(), rxEngine.Outputs()
	rxOutputIndex := namedDevice(rxOutputs, a.settings.RXOutput)
	if a.settings.RXFollowDefault {
		rxOutputIndex = defaultDeviceIndex(rxOutputs)
		if len(rxOutputs) > 0 {
			a.defaultOutputName = rxOutputs[rxOutputIndex].Name
		}
	}
	a.rxView = viewState{processor: rxProcessor, engine: rxEngine, config: rxConfig, inputs: rxInputs, outputs: rxOutputs,
		inIndex: namedDevice(rxInputs, a.settings.RXInput), outIndex: rxOutputIndex, spectrum: make([]float32, 257),
		filtersEnabled: a.settings.RXFilters, gainEnabled: a.settings.RXGain, activeTab: validTab(a.settings.RXActiveTab)}
	if a.settings.Version < 4 {
		a.rxView.filtersEnabled, a.rxView.gainEnabled = true, true
	}
	rxEffective := a.rxView.config
	if !a.rxView.filtersEnabled {
		rxEffective.LowCutHz, rxEffective.HighCutHz = 20, audio.DefaultSampleRate*.45
	}
	if !a.rxView.gainEnabled {
		rxEffective.OutputGainDB = 0
	}
	if a.settings.RXWDSP.Engine == wdsp.EngineWDSP {
		// WDSP owns RX noise reduction from the first audio block. Without this,
		// RX starts with both reducers active. This also keeps BYPASS truly dry:
		// disabling WDSP must never reveal the classic reducer underneath it.
		rxEffective.NoiseEnabled = false
	}
	rxProcessor.Configure(rxEffective)
	if a.mobile.server != nil && !a.settings.isRemote() && a.mobileTXRouteConfigured() {
		a.reconnectAudio()
	}
	if a.settings.connection() == connectionRemoteIP {
		startupMessage := a.message
		a.switchMode("rx")
		a.stopRemoteAudio()
		a.message = startupMessage
	}
	if a.settings.isRemote() {
		a.refreshRemoteMonitor()
	}
	if !a.settings.isRemote() && a.settings.RXInput != "" && (a.settings.RXOutput != "" || a.settings.MobileRXOutput) {
		if err := a.startRXMonitor(); err != nil {
			a.message = "RX monitor: " + err.Error()
		}
	}
	if monitorErr != nil {
		a.settings.MonitorEnabled = false
		a.message = "TX monitor unavailable: " + monitorErr.Error()
	} else if !a.settings.isRemote() && a.settings.MonitorEnabled {
		if err := a.startOutputMonitor(); err != nil {
			a.settings.MonitorEnabled = false
			a.message = "TX monitor: " + err.Error()
		}
	}
	defer a.save()

	windowFlags := uint32(rl.FlagWindowResizable | rl.FlagVsyncHint | rl.FlagMsaa4xHint | rl.FlagWindowHighdpi)
	if a.settings.USBDial.backgroundTuningEnabled() {
		windowFlags |= rl.FlagWindowAlwaysRun
	}
	if a.settings.AlwaysOnTop {
		windowFlags |= rl.FlagWindowTopmost
	}
	rl.SetConfigFlags(windowFlags)
	rl.InitWindow(1280, 720, "IC-RADIO · RX/TX Transceiver Console · By EA3IWW")
	defer rl.CloseWindow()
	a.openUSBDial()
	defer a.usbDial.input.close()
	defer a.usbDial.stopWinUSB()
	defer a.radio.unload()
	codepoints := latinCodepoints()
	regularFont = rl.LoadFontFromMemory(".ttf", appfonts.InterRegular, 64, codepoints)
	semiboldFont = rl.LoadFontFromMemory(".ttf", appfonts.InterSemiBold, 72, codepoints)
	militaryFont = rl.LoadFontFromMemory(".ttf", appfonts.BlackOpsOne, 96, codepoints)
	displayFont = rl.LoadFontFromMemory(".ttf", appfonts.RajdhaniBold, 120, codepoints)
	rl.GenTextureMipmaps(&displayFont.Texture)
	rl.SetTextureFilter(displayFont.Texture, rl.FilterTrilinear)
	defer rl.UnloadFont(displayFont)
	rl.SetTextureFilter(regularFont.Texture, rl.FilterBilinear)
	rl.SetTextureFilter(semiboldFont.Texture, rl.FilterBilinear)
	rl.SetTextureFilter(militaryFont.Texture, rl.FilterBilinear)
	defer rl.UnloadFont(regularFont)
	defer rl.UnloadFont(semiboldFont)
	defer rl.UnloadFont(militaryFont)
	rl.SetWindowMinSize(960, 540)
	rl.SetTargetFPS(60)

	updateContext, cancelUpdate := context.WithCancel(context.Background())
	defer cancelUpdate()
	a.updates.ctx = updateContext
	a.updates.startCheck(true)
	customEscape := a.settings.connection() == connectionRemoteIP
	if customEscape {
		rl.SetExitKey(rl.KeyNull)
	}
	for !rl.WindowShouldClose() && !a.updates.restart {
		mouse := virtualMouse()
		a.pollUSBDial()
		a.updateMobile()
		if !a.updateSoftware() {
			a.update(mouse)
			a.updateBackgroundUSBDial(time.Now(), rl.IsWindowFocused() && !rl.IsWindowMinimized())
		}
		if handleEscape := a.settings.connection() == connectionRemoteIP || a.captures.editing(); handleEscape != customEscape {
			customEscape = handleEscape
			exitKey := int32(rl.KeyEscape)
			if handleEscape {
				exitKey = rl.KeyNull
			}
			rl.SetExitKey(exitKey)
		}
		a.usbDial.input.setVolumeBlock(a.radio.page == pageOperation && a.settings.USBDial.BlockVolume && !a.settings.USBDial.WinUSB && rl.IsWindowFocused())
		rl.BeginDrawing()
		rl.ClearBackground(rl.Black)
		destination := destinationRect()
		camera := rl.NewCamera2D(rl.NewVector2(destination.X, destination.Y), rl.Vector2{}, 0, destination.Width/viewW)
		rl.BeginMode2D(camera)
		drawConsoleChassis()
		a.draw(mouse)
		a.captures.drawRename()
		a.drawModulationSetup(mouse)
		a.drawStartupUpdateNotice(mouse)
		rl.EndMode2D()
		rl.EndDrawing()
	}
}

func (a *app) refreshDevices() {
	a.inputs, a.outputs, a.ports = a.engine.Inputs(), a.engine.Outputs(), ptt.Ports()
	a.inIndex = namedDevice(a.inputs, a.settings.Input)
	a.outIndex = namedDevice(a.outputs, a.settings.Output)
	a.comIndex = namedPort(a.ports, a.settings.COM)
	if a.settings.isRemote() {
		return
	}
	if (len(a.inputs) > 0 || a.settings.MobileTXInput || a.settings.WindowsTXOutput != "") && len(a.outputs) > 0 {
		a.prepareTXPlayback()
		if err := a.startAudioRoute(); err != nil {
			a.message, a.radioState = err.Error(), stateError
		}
	} else {
		a.radioState = stateError
	}
}

func (a *app) snapshotView() viewState {
	return viewState{processor: a.processor, engine: a.engine, config: a.config, inputs: a.inputs, outputs: a.outputs,
		inIndex: a.inIndex, outIndex: a.outIndex, spectrum: a.spectrum,
		filtersEnabled: a.settings.FiltersEnabled, gainEnabled: a.settings.GainEnabled, activeTab: a.activeTab}
}

func (a *app) storeActiveView() {
	view := a.snapshotView()
	if a.mode == "rx" {
		a.rxView = view
	} else {
		a.txView = view
	}
}

func (a *app) loadView(view viewState) {
	a.processor, a.engine, a.config = view.processor, view.engine, view.config
	a.inputs, a.outputs = view.inputs, view.outputs
	a.inIndex, a.outIndex, a.spectrum = view.inIndex, view.outIndex, view.spectrum
	a.settings.FiltersEnabled, a.settings.GainEnabled = view.filtersEnabled, view.gainEnabled
	a.activeTab = validTab(view.activeTab)
	a.spectrumDisplay, a.spectrumAverage, a.spectrumPeak, a.spectrumPeakHold = nil, nil, nil, nil
}

func (a *app) switchMode(mode string) {
	if mode == a.mode {
		return
	}
	// RX/TX selects the profile being edited; it must not alter live audio.
	// Stream lifecycle and the physical radio direction belong exclusively to
	// setTX, reconnectAudio and the explicit monitor controls.
	a.storeActiveView()
	if mode == "rx" {
		a.loadView(a.rxView)
	} else {
		a.loadView(a.txView)
	}
	a.mode = mode
	a.applyDSP()
	a.message = strings.ToUpper(mode) + " controls"
	a.openDeviceMenu = -1
}

func (a *app) startRXMonitor() error {
	if a.rxView.engine == nil {
		return fmt.Errorf("RX engine unavailable")
	}
	if a.rxView.engine.Status().Running {
		return nil
	}
	if a.settings.MobileRXOutput {
		return a.rxView.engine.StartCapture(a.rxView.inIndex)
	}
	if len(a.rxView.inputs) == 0 || len(a.rxView.outputs) == 0 {
		return fmt.Errorf("select RX input and output")
	}
	return a.rxView.engine.Start(a.rxView.inIndex, a.rxView.outIndex)
}

func (a *app) stopRXMonitor() {
	if a.rxView.engine != nil {
		a.rxView.engine.Stop()
	}
}

func (a *app) startOutputMonitor() error {
	if a.settings.WindowsTXOutput != "" {
		return fmt.Errorf("MON no está disponible con Audio de Windows")
	}
	if a.monitor == nil {
		return fmt.Errorf("monitor engine unavailable")
	}
	if a.settings.MobileRXOutput {
		return fmt.Errorf("selecciona altavoces del PC para MON")
	}
	if a.rxView.outIndex < 0 || a.rxView.outIndex >= len(a.rxView.outputs) {
		return fmt.Errorf("select the RX speakers first")
	}
	inputName := deviceName(a.txView.inputs, a.txView.inIndex)
	monitorName := a.rxView.outputs[a.rxView.outIndex].Name
	if reason := monitorRouteRisk(inputName, monitorName); reason != "" {
		return fmt.Errorf("MON blocked: %s", reason)
	}
	return a.monitor.StartNamed(a.rxView.outputs[a.rxView.outIndex].Name)
}

func (a *app) toggleOutputMonitor() {
	if a.settings.isRemote() {
		a.toggleRemoteMonitor()
		return
	}
	if a.settings.MonitorEnabled {
		a.monitor.Stop()
		a.settings.MonitorEnabled = false
		a.message = "TX audio monitor disabled"
		a.save()
		return
	}
	if err := a.startOutputMonitor(); err != nil {
		a.settings.MonitorEnabled = false
		a.message = "Could not enable MON: " + err.Error()
		return
	}
	a.settings.MonitorEnabled = true
	a.message = "MON active · listening to processed TX audio"
	a.save()
}

func (a *app) reconnectAudio() {
	defer a.save()
	if err := a.startAudioRoute(); err != nil {
		a.message, a.radioState = err.Error(), stateError
		return
	}
	if a.mode == "rx" {
		a.rxView = a.snapshotView()
		if a.settings.MonitorEnabled {
			if err := a.startOutputMonitor(); err != nil {
				a.settings.MonitorEnabled = false
				a.message = "TX monitor: " + err.Error()
			}
		}
	} else {
		a.settings.Output = deviceName(a.outputs, a.outIndex)
		a.prepareTXPlayback()
		a.txView = a.snapshotView()
	}
	a.message = "Audio connected"
	if a.mode == "rx" {
		a.radioState = stateRX
	} else {
		a.radioState = stateTXReady
	}
}

func (a *app) prepareTXPlayback() {
	if a.mode != "tx" || a.outIndex < 0 || a.outIndex >= len(a.outputs) {
		return
	}
	name := a.outputs[a.outIndex].Name
	if isConfiguredRadioOutput(name, a.settings.Output) {
		_ = audioio.PreparePlaybackEndpoint(name)
	}
}

func (a *app) connectPTT() {
	if len(a.ports) == 0 {
		a.message = "No COM ports found"
		return
	}
	a.openRadioPort(a.ports[a.comIndex].Name, false)
}

func (a *app) openRadioPort(port string, forceCIV bool) bool {
	a.radio.session = nil
	a.radio.initialVFOPending = false
	if err := a.ptt.Connect(port, ptt.DTR); err != nil {
		a.message = err.Error()
		return false
	}
	if (forceCIV || !a.settings.DisableCIV) && !a.startRadioCIV() {
		a.ptt.Close()
		return false
	}
	a.settings.COM = port
	a.message = "PTT connected on " + a.settings.COM + " · DTR"
	a.save()
	return true
}

func (a *app) startRadioCIV() bool {
	session, err := a.ptt.StartCIV(a.civAddress())
	if err != nil {
		a.message = err.Error()
		return false
	}
	a.radio.session = session
	a.radio.requestInitialVFO()
	return true
}

func (a *app) toggleTX() {
	a.setTX(!a.transmitting())
}

func (a *app) setTX(enabled bool) bool {
	if a.settings.isRemote() {
		return a.setRemoteTX(enabled)
	}
	if !enabled && a.mobile.owner != nil {
		a.stopMobileTX(false)
		return true
	}
	if enabled && a.settings.MobileTXInput {
		return a.startMobilePTTFromPC()
	}
	return a.setLocalTX(enabled)
}

func (a *app) setLocalTX(enabled bool) bool {
	if enabled && a.settings.WindowsTXOutput != "" && a.closeWindowsCapture == nil {
		a.message = "Audio de Windows no está disponible"
		return false
	}
	if enabled && (a.radio.modulation.visible || a.updates.noticeOpen || a.radio.backup.done != nil) {
		return false
	}
	if !a.ptt.Connected() {
		a.message = "Connect the PTT control first"
		a.radioState = stateError
		return false
	}
	if enabled && a.signalEnding {
		return false
	}
	if enabled && a.radio.session != nil {
		state, online := a.radio.snapshot()
		if state.PowerPending || state.PoweredOff {
			a.message = "La emisora debe estar encendida para transmitir"
			return false
		}
		pendingTune := !a.radio.output.tunerRequested.IsZero() &&
			a.radio.output.tunerTarget == 2 && time.Since(a.radio.output.tunerRequested) < 2*time.Second
		if pendingTune || online && state.Tuner == 2 {
			a.message = "El acoplador esta ajustando"
			return false
		}
	}
	startedFromRX := enabled && a.mode == "rx"
	if startedFromRX {
		a.pttStartedFromRX = true
		a.switchMode("tx")
		if !a.engine.Status().Running {
			a.pttStartedFromRX = false
			a.message, a.radioState = "Could not prepare the TX route", stateError
			a.switchMode("rx")
			return false
		}
	}
	if enabled {
		a.stopRXMonitor()
		if a.settings.Signaling.StartEnabled && len(a.settings.Signaling.Start) > 0 {
			a.txSignal.cancelFade()
		} else if a.settings.TXFadeEnabled {
			a.txSignal.startFade(a.settings.TXFadeMS)
		} else {
			a.txSignal.cancelFade()
		}
	} else if a.ptt.TX() && a.startLocalEndSignal() {
		return true
	} else {
		a.txSignal.cancelFade()
	}
	if err := a.ptt.SetTX(enabled); err != nil {
		a.txSignal.cancelFade()
		errorText := err.Error()
		a.message, a.radioState = errorText, stateError
		if enabled && a.pttStartedFromRX {
			a.pttStartedFromRX = false
			_ = a.startRXMonitor()
			a.switchMode("rx")
			a.message = errorText
		} else if enabled {
			_ = a.startRXMonitor()
		}
		return false
	}
	if enabled {
		if a.settings.Signaling.StartEnabled && len(a.settings.Signaling.Start) > 0 {
			a.ensureSignalMonitor()
			// The short hidden pause gives the radio time to key before the first note.
			sequence := append([]signalBlock{{Type: signalPause, DurationMS: 80}}, a.settings.Signaling.Start...)
			a.signalSequencer.Start(sequence)
		}
		a.txSince = time.Now()
		a.message, a.radioState = "Radio transmitting", stateTransmitting
	} else {
		a.txSignal.enabled.Store(false)
		a.signalEnding = false
		a.signalEndDeadline = time.Time{}
		a.signalSequencer.Stop()
		a.stopTemporarySignalMonitor()
		if err := a.startRXMonitor(); err != nil {
			a.message, a.radioState = "Radio in RX, but monitoring failed: "+err.Error(), stateError
			return false
		}
		a.message, a.radioState = "Radio receiving · RX monitor active", stateTXReady
		if a.pttStartedFromRX {
			a.pttStartedFromRX = false
			a.switchMode("rx")
		}
	}
	return true
}

func (a *app) update(mouse rl.Vector2) {
	a.pollCaptures()
	a.rememberRemoteIPPassword()
	state, _ := a.radio.snapshot()
	if a.radio.remote != nil {
		if message := a.radio.remote.TakeCommandError(); message != "" {
			a.message = message
		}
	}
	a.localRXAudio.enabled.Store(!a.settings.isRemote() && !a.ptt.TX() && radioRXAudioReady(state))
	a.updateRemoteTX()
	now := time.Now()
	if a.radio.swr.cancel == nil && a.ptt.TX() && !a.txSince.IsZero() && now.Sub(a.txSince) >= maxTXDuration {
		if a.finishLocalPTT() {
			a.message = "PTT liberado por el límite de transmisión"
		}
	}
	a.updateSignalCompletion(now)
	if a.pollRadioBackup() {
		return
	}
	if a.updateModulationSetup(mouse) {
		return
	}
	if a.updateStartupNotice(mouse) {
		return
	}
	if a.updateVFOEqualize(mouse, state) {
		return
	}
	if a.radio.txAudio.active.Load() && !rl.IsWindowFocused() {
		if a.radio.remoteIP != nil {
			a.releaseRemoteTX()
		} else {
			a.stopRemoteTX()
			a.message = "PTT remoto liberado al perder el foco de la ventana"
		}
	}
	if a.updateSWR(mouse) {
		return
	}
	a.applyInitialVFO()
	a.updateDefaultRXOutput()
	active := a.txSignal != nil && a.txSignal.safetyActive.Load()
	if active && !a.safetyWasMuted {
		a.message = "PROTECTION: TX level reduced after sustained saturation"
	}
	if !active && a.safetyWasMuted {
		a.message = "Protection reset · TX level is safe"
	}
	a.safetyWasMuted = active
	if a.captures.renamePath != "" {
		a.releaseCaptureTypingPTT()
		a.captures.updateRename(mouse)
		return
	}
	if a.presetOverwrite >= 0 {
		a.updateGlobalPresetModal(mouse)
		a.processor.Spectrum(a.spectrum, 10000)
		return
	}
	captureTyping := a.radio.page == pageAudio && a.captures.visible && a.captures.searchFocused
	if captureTyping {
		a.releaseCaptureTypingPTT()
	}
	if !captureTyping && rl.IsKeyPressed(rl.KeyEscape) {
		stopped := true
		if a.radio.txAudio.active.Load() && a.radio.remoteIP != nil {
			a.releaseRemoteTX()
			stopped = false
		} else if a.radio.txAudio.active.Load() {
			a.stopRemoteTX()
		} else if a.mobile.owner != nil || a.ptt.TX() {
			stopped = a.finishLocalPTT()
		} else {
			a.signalSequencer.Stop()
		}
		a.signalEnding = false
		a.signalPreview = false
		a.stopTemporarySignalMonitor()
		a.keyPTTActive, a.mousePTTActive = false, false
		if stopped {
			a.message = "TX stopped"
		}
		a.capturingPTTKey = false
		a.openDeviceMenu = -1
		a.radio.cancelInput()
	}
	if !captureTyping && a.radio.page != pageConfig && !a.radio.editing && !a.radio.cancelled && !a.radio.cluster.login && !a.radio.modeMenu && !a.radio.bands.open && a.radio.bands.requestAt.IsZero() {
		a.updateKeyboardPTT()
	}
	if a.openDeviceMenu >= 0 {
		a.updateDeviceMenu(mouse)
		a.processor.Spectrum(a.spectrum, 10000)
		return
	}
	if !rl.IsMouseButtonPressed(rl.MouseLeftButton) && !rl.IsMouseButtonDown(rl.MouseLeftButton) {
		a.dragEQ = -1
		a.cutoffDrag = -1
		a.controlDrag = -1
		a.notchDrag = -1
		a.echoDrag = -1
		a.txGainDrag = false
	}
	if a.updateNavigation(mouse) {
		return
	}
	if a.radio.page == pageOperation {
		a.updateOperation(mouse)
		return
	}
	if a.radio.page == pageConfig {
		a.updateRadioConfig(mouse)
		return
	}
	if clicked(mouse, audioProfileRect(0)) {
		a.captures.hide()
		a.radio.rxAudio.menu = 0
		a.switchMode("tx")
		return
	}
	if clicked(mouse, audioProfileRect(1)) {
		a.captures.hide()
		a.radio.rxAudio.menu = 0
		a.switchMode("rx")
		return
	}
	if clicked(mouse, captureTabRect) && !a.captures.visible {
		a.radio.rxAudio.menu = 0
		a.captures.visible = true
		a.captures.load()
		return
	}
	if a.captures.visible {
		a.updateCaptures(mouse, state)
		return
	}
	if a.settings.isRemote() && a.updateRemoteAudio(mouse) {
		return
	}
	if !a.settings.isRemote() {
		for selector := range 2 {
			if clicked(mouse, audioDeviceRect(selector)) {
				choices, selected := a.localAudioChoices(selector)
				if len(choices) > 0 {
					a.openDeviceMenu, a.deviceMenuScroll = selector, initialDeviceScroll(selected, len(choices))
				}
			}
		}
	}
	for i := 0; i < 5; i++ {
		if clicked(mouse, tabRectangle(i)) {
			a.activeTab = i
		}
	}
	a.updateCutoffs(mouse)
	a.updateNotchFromSpectrum(mouse)
	a.updateRXEmphasis(mouse)
	a.updateTXFilterControls(mouse)
	a.updatePersistentTXGain(mouse)
	if a.mode == "tx" && clicked(mouse, rl.NewRectangle(1460, 403, 82, 40)) {
		a.toggleOutputMonitor()
	}
	if a.mode == "tx" && clicked(mouse, safetyResetRectangle()) {
		a.txSignal.resetSafety()
		a.message = "TX protection manually reset"
	}
	if a.activeTab != 1 && !(a.mode == "tx" && (a.activeTab == 0 || a.activeTab == 4)) && !(a.mode == "rx" && a.activeTab == 3) && clicked(mouse, rl.NewRectangle(1370, 665, 180, 46)) {
		a.toggleActiveSection()
	}
	if a.activeTab == 1 {
		a.updateEQ(mouse)
	}
	a.updatePanelControls(mouse)
	a.processor.Spectrum(a.spectrum, 10000)
}

func (a *app) updateDefaultRXOutput() {
	if a.settings.isRemote() || a.settings.MobileRXOutput || !a.settings.RXFollowDefault || time.Since(a.lastDefaultCheck) < time.Second {
		return
	}
	a.lastDefaultCheck = time.Now()
	name, err := audioio.DefaultPlaybackEndpointName()
	if err != nil || name == "" || name == a.lastDefaultEndpointName {
		return
	}

	view := &a.rxView
	if a.mode == "rx" {
		view = nil
	}
	engine := a.rxView.engine
	inputs, outputs := a.rxView.inputs, a.rxView.outputs
	inIndex := a.rxView.inIndex
	wasRunning := engine != nil && engine.Status().Running
	if a.mode == "rx" {
		engine, inputs, outputs, inIndex = a.engine, a.inputs, a.outputs, a.inIndex
		wasRunning = engine != nil && engine.Status().Running
	}
	if engine == nil {
		return
	}
	inputName := deviceName(inputs, inIndex)
	if err := engine.Refresh(); err != nil {
		a.message = "Could not refresh the default output: " + err.Error()
		return
	}
	inputs, outputs = engine.Inputs(), engine.Outputs()
	if len(inputs) == 0 || len(outputs) == 0 {
		a.message = "The Windows default output is unavailable"
		return
	}
	inIndex = namedDevice(inputs, inputName)
	outIndex := namedDevice(outputs, name)
	if wasRunning {
		if err := engine.Start(inIndex, outIndex); err != nil {
			a.message = "Change RX output: " + err.Error()
			return
		}
	}
	if view == nil {
		a.inputs, a.outputs, a.inIndex, a.outIndex = inputs, outputs, inIndex, outIndex
		a.rxView = a.snapshotView()
	} else {
		view.inputs, view.outputs, view.inIndex, view.outIndex = inputs, outputs, inIndex, outIndex
	}
	a.defaultOutputName = outputs[outIndex].Name
	a.lastDefaultEndpointName = name
	a.settings.RXOutput = a.defaultOutputName
	if a.settings.MonitorEnabled {
		if err := a.startOutputMonitor(); err != nil {
			a.settings.MonitorEnabled = false
			a.message = "RX output changed, but MON failed: " + err.Error()
			return
		}
	}
	a.message = "Default RX output → " + a.defaultOutputName
	a.save()
}

func (a *app) updateDeviceMenu(mouse rl.Vector2) {
	selector := audioDeviceRect(a.openDeviceMenu)
	choices, _ := a.localAudioChoices(a.openDeviceMenu)
	count := len(choices)
	visible := min(8, count)
	maxScroll := max(0, count-visible)
	if wheel := rl.GetMouseWheelMove(); wheel != 0 {
		a.deviceMenuScroll = max(0, min(maxScroll, a.deviceMenuScroll-int(math.Copysign(1, float64(wheel)))))
	}
	list := rl.NewRectangle(selector.X, 160, selector.Width, float32(visible*44+8))
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		if rl.CheckCollisionPointRec(mouse, selector) {
			a.openDeviceMenu = -1
			return
		}
		if rl.CheckCollisionPointRec(mouse, list) {
			row := int((mouse.Y - list.Y - 4) / 44)
			if row >= 0 && row < visible {
				a.selectLocalAudio(a.openDeviceMenu, choices[a.deviceMenuScroll+row])
				a.openDeviceMenu = -1
			}
			return
		}
		a.openDeviceMenu = -1
	}
}

func initialDeviceScroll(selected, count int) int {
	return max(0, min(max(0, count-8), selected-3))
}

func (a *app) updateKeyboardPTT() {
	if a.mobile.owner != nil && !a.mobile.pcPTT {
		return
	}
	if !rl.IsWindowFocused() {
		if a.keyPTTActive {
			a.setTX(false)
			a.keyPTTActive = false
		}
		return
	}
	key := a.effectivePTTKey()
	modifiers := (!a.settings.PTTCtrl || ctrlDown()) && (!a.settings.PTTAlt || altDown()) && (!a.settings.PTTShift || shiftDown())
	dialKey := !a.settings.USBDial.WinUSB && a.usbDial.usesKeyboard(a.settings.USBDial.Bindings)
	if a.settings.PTTMode == "hold" {
		down := modifiers && rl.IsKeyDown(key)
		networkPTT := a.settings.isRemote() || a.settings.MobileTXInput
		if down && !dialKey && !a.keyPTTActive && (!networkPTT || rl.IsKeyPressed(key)) {
			a.keyPTTActive = a.setTX(true)
			if networkPTT {
				// A failed remote transmission requires a fresh key press.
				a.keyPTTActive = true
			}
		}
		if !down && a.keyPTTActive {
			a.setTX(false)
			a.keyPTTActive = false
		}
	} else if modifiers && !dialKey && rl.IsKeyPressed(key) {
		a.toggleTX()
	}
}

var (
	pttShortcutRect = rl.NewRectangle(88, 548, 600, 60)
	pttResetRect    = rl.NewRectangle(88, 633, 225, 48)
	pttHoldRect     = rl.NewRectangle(787, 524, 719, 105)
	pttLockRect     = rl.NewRectangle(787, 647, 719, 105)
)

func (a *app) updatePTTSettings(mouse rl.Vector2) {
	if a.capturingPTTKey {
		for key := rl.GetKeyPressed(); key != 0; key = rl.GetKeyPressed() {
			if validBindingKey(key) {
				if key == rl.KeyF4 && altDown() {
					a.message = "Alt+F4 is reserved by Windows"
					return
				}
				if slices.Contains(a.settings.USBDial.Keys[:], key) {
					a.message = "Esa tecla está asignada a la sintonía"
					return
				}
				a.settings.PTTKey = key
				a.settings.PTTCtrl, a.settings.PTTAlt, a.settings.PTTShift = ctrlDown(), altDown(), shiftDown()
				a.capturingPTTKey = false
				a.save()
				break
			}
		}
	}
	if clicked(mouse, pttShortcutRect) {
		a.capturingPTTKey = true
	}
	if clicked(mouse, pttResetRect) {
		if slices.Contains(a.settings.USBDial.Keys[:], int32(rl.KeySpace)) {
			a.message = "La barra espaciadora está asignada a la sintonía"
			return
		}
		a.settings.PTTKey, a.settings.PTTCtrl, a.settings.PTTAlt, a.settings.PTTShift = rl.KeySpace, false, false, false
		a.capturingPTTKey = false
		a.save()
	}
	if clicked(mouse, pttHoldRect) {
		if a.ptt.TX() {
			a.setTX(false)
		}
		a.settings.PTTMode = "hold"
		a.save()
	}
	if clicked(mouse, pttLockRect) {
		if a.ptt.TX() {
			a.setTX(false)
		}
		a.settings.PTTMode = "lock"
		a.save()
	}
}

func validBindingKey(key int32) bool {
	switch key {
	case rl.KeyEscape, rl.KeyLeftControl, rl.KeyRightControl, rl.KeyLeftAlt, rl.KeyRightAlt,
		rl.KeyLeftShift, rl.KeyRightShift, rl.KeyLeftSuper, rl.KeyRightSuper:
		return false
	}
	return true
}

func ctrlDown() bool  { return rl.IsKeyDown(rl.KeyLeftControl) || rl.IsKeyDown(rl.KeyRightControl) }
func altDown() bool   { return rl.IsKeyDown(rl.KeyLeftAlt) || rl.IsKeyDown(rl.KeyRightAlt) }
func shiftDown() bool { return rl.IsKeyDown(rl.KeyLeftShift) || rl.IsKeyDown(rl.KeyRightShift) }

func (a *app) updateCutoffs(mouse rl.Vector2) {
	graph := rl.NewRectangle(98, 195, 1454, 148)
	lowX := spectrumFrequencyX(graph, a.config.LowCutHz)
	highX := spectrumFrequencyX(graph, a.config.HighCutHz)
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, graph) {
		lowDistance := float32(math.Abs(float64(mouse.X - lowX)))
		highDistance := float32(math.Abs(float64(mouse.X - highX)))
		if lowDistance <= 16 || highDistance <= 16 {
			if lowDistance < highDistance {
				a.cutoffDrag = 0
			} else {
				a.cutoffDrag = 1
			}
		}
	}
	if a.cutoffDrag >= 0 && rl.IsMouseButtonDown(rl.MouseLeftButton) {
		hz := math.Round(spectrumXFrequency(graph, mouse.X)/10) * 10
		if a.cutoffDrag == 0 {
			a.config.LowCutHz = max(spectrumMinHz, min(a.config.HighCutHz-50, hz))
		} else {
			a.config.HighCutHz = max(a.config.LowCutHz+50, min(10000, hz))
		}
		a.settings.FiltersEnabled = true
		a.applyDSPAndSave()
	}
}

func (a *app) updateNotchFromSpectrum(mouse rl.Vector2) {
	if a.mode != "rx" {
		return
	}
	graph := rl.NewRectangle(98, 195, 1454, 148)
	centerX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz)
	leftX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz-a.config.Notch.WidthHz/2)
	rightX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz+a.config.Notch.WidthHz/2)
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) && a.cutoffDrag < 0 && rl.CheckCollisionPointRec(mouse, graph) {
		distances := []float32{
			float32(math.Abs(float64(mouse.X - centerX))),
			float32(math.Abs(float64(mouse.X - leftX))),
			float32(math.Abs(float64(mouse.X - rightX))),
		}
		best := 0
		for i := 1; i < len(distances); i++ {
			if distances[i] < distances[best] {
				best = i
			}
		}
		if distances[best] <= 14 {
			a.notchDrag = best
		}
	}
	if a.notchDrag >= 0 && rl.IsMouseButtonDown(rl.MouseLeftButton) {
		hz := max(spectrumMinHz, min(8000.0, spectrumXFrequency(graph, mouse.X)))
		switch a.notchDrag {
		case 0:
			a.config.Notch.FrequencyHz = math.Round(hz/5) * 5
		case 1:
			a.config.Notch.WidthHz = max(20, min(2000, 2*(a.config.Notch.FrequencyHz-hz)))
		case 2:
			a.config.Notch.WidthHz = max(20, min(2000, 2*(hz-a.config.Notch.FrequencyHz)))
		}
		a.config.Notch.Enabled = true
		a.applyDSPAndSave()
	}
	if rl.CheckCollisionPointRec(mouse, graph) && mouse.X >= leftX-12 && mouse.X <= rightX+12 {
		if wheel := rl.GetMouseWheelMove(); wheel != 0 {
			if shiftDown() {
				a.config.Notch.DepthDB = max(-60, min(-6, a.config.Notch.DepthDB-float64(wheel)*2))
			} else {
				a.config.Notch.WidthHz = max(20, min(2000, a.config.Notch.WidthHz+float64(wheel)*20))
			}
			a.config.Notch.Enabled = true
			a.applyDSPAndSave()
		}
	}
}

func (a *app) updateEQ(mouse rl.Vector2) {
	graph := eqGraphRectangle()
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, graph) {
		best, distance := 0, float32(1e9)
		for i := 0; i < audio.EQBandCount; i++ {
			x := eqBandX(graph, i)
			if d := float32(math.Abs(float64(mouse.X - x))); d < distance {
				best, distance = i, d
			}
		}
		a.dragEQ = best
	}
	if a.dragEQ >= 0 && rl.IsMouseButtonDown(rl.MouseLeftButton) {
		gain := 12 - float64((mouse.Y-graph.Y)/graph.Height)*24
		a.config.EQGainsDB[a.dragEQ] = max(-12, min(12, gain))
		a.config.EQEnabled = true
		a.applyDSPAndSave()
	}
	if clicked(mouse, rl.NewRectangle(1130, 654, 190, 42)) {
		a.config.EQGainsDB = [audio.EQBandCount]float64{}
		a.applyDSPAndSave()
	}
	if clicked(mouse, rl.NewRectangle(1330, 654, 190, 42)) {
		a.config.EQEnabled = !a.config.EQEnabled
		a.applyDSPAndSave()
	}
}

func (a *app) updatePanelControls(mouse rl.Vector2) {
	if a.mode == "tx" && a.activeTab == 4 {
		a.updateEchoControls(mouse)
		return
	}
	if a.mode == "rx" && a.activeTab == 3 {
		a.updateWDSPControls(mouse)
		return
	}
	if a.activeTab == 3 {
		speeds := []audio.NoiseSpeed{audio.NoiseSlow, audio.NoiseNormal, audio.NoiseFast}
		for i, speed := range speeds {
			if clicked(mouse, rl.NewRectangle(float32(1200+i*115), 742, 105, 42)) {
				a.config.NoiseSpeed = speed
				a.config.NoiseEnabled = true
				a.applyDSPAndSave()
			}
		}
	}
	slider := rl.NewRectangle(270, 753, 900, 42)
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, slider) {
		a.controlDrag = a.activeTab
	}
	if a.controlDrag != a.activeTab || !rl.IsMouseButtonDown(rl.MouseLeftButton) {
		return
	}
	percent := max(0.0, min(100.0, float64((mouse.X-slider.X)/slider.Width*100)))
	switch a.activeTab {
	case 2:
		if a.mode == "rx" {
			a.config.Notch.FrequencyHz = math.Round((100+percent*39)/10) * 10
			a.config.Notch.Enabled = true
		} else {
			percent = math.Round(percent/20) * 20
			a.config.Compressor.TargetDBFS = -6 - percent*.24
			a.config.Compressor.Enabled = true
		}
	case 3:
		percent = math.Round(percent/5) * 5
		a.config.NoiseStrength = percent
		a.config.NoiseEnabled = true
	case 4:
		a.config.OutputGainDB = math.Round((-12+percent*.24)*2) / 2
		a.settings.GainEnabled = true
	default:
		return
	}
	a.applyDSPAndSave()
}

func (a *app) updateWDSPControls(mouse rl.Vector2) {
	config := a.settings.RXWDSP.Normalized()
	changed := false
	if clicked(mouse, wdspBypassRectangle()) {
		a.toggleRXNoiseBypass()
		a.applyDSPAndSave()
		return
	}
	if clicked(mouse, wdspClassicRectangle()) {
		config.Enabled, config.Engine = true, wdsp.EngineClassic
		a.config.NoiseEnabled = true
		changed = true
	}
	if clicked(mouse, wdspEngineRectangle()) {
		config.Enabled, config.Engine = true, wdsp.EngineWDSP
		changed = true
	}
	if clicked(mouse, wdspNR2Rectangle()) {
		config.Algorithm, config.Enabled = wdsp.AlgorithmNR2, true
		changed = true
	}
	if clicked(mouse, wdspNNRRectangle()) {
		config.Algorithm, config.Enabled = wdsp.AlgorithmNNR, true
		changed = true
	}
	if clicked(mouse, wdspStandardRectangle()) {
		config.Model = wdsp.ModelStandard
		changed = true
	}
	if clicked(mouse, wdspPremiumRectangle()) {
		config.Model = wdsp.ModelPremium
		changed = true
	}
	if clicked(mouse, wdspAutoNotchRectangle()) {
		config.AutoNotch = !config.AutoNotch
		changed = true
	}
	if clicked(mouse, wdspBlankerRectangle()) {
		config.NoiseBlanker = !config.NoiseBlanker
		changed = true
	}
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		if rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(wdspReductionSliderRectangle())) {
			a.controlDrag = 30
		} else if rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(wdspProtectionSliderRectangle())) {
			a.controlDrag = 31
		}
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) {
		switch a.controlDrag {
		case 30:
			config.Reduction = math.Round(sliderPercent(mouse.X, wdspReductionSliderRectangle())*20) * 5
			changed = true
		case 31:
			config.SignalProtection = math.Round(sliderPercent(mouse.X, wdspProtectionSliderRectangle())*20) * 5
			changed = true
		}
	}
	if changed {
		a.settings.RXWDSP = config.Normalized()
		a.applyDSPAndSave()
	}
}

func (a *app) toggleRXNoiseBypass() {
	config := a.settings.RXWDSP.Normalized()
	config.Enabled = !config.Enabled
	a.settings.RXWDSP = config
	if config.Engine == wdsp.EngineClassic {
		a.config.NoiseEnabled = config.Enabled
	}
}

func (a *app) updateEchoControls(mouse rl.Vector2) {
	changed := false
	if clicked(mouse, rl.NewRectangle(55, 650, 170, 38)) {
		a.config.Echo.Enabled = !a.config.Echo.Enabled
		changed = true
	}
	toneRects := []rl.Rectangle{
		rl.NewRectangle(95, 810, 150, 30),
		rl.NewRectangle(260, 810, 150, 30),
		rl.NewRectangle(425, 810, 150, 30),
	}
	tones := []audio.EchoTone{audio.EchoDark, audio.EchoNeutral, audio.EchoBright}
	for i, r := range toneRects {
		if clicked(mouse, r) {
			a.config.Echo.Tone = tones[i]
			a.config.Echo.Enabled = true
			changed = true
		}
	}
	presetRects := []rl.Rectangle{
		rl.NewRectangle(690, 810, 140, 30),
		rl.NewRectangle(845, 810, 140, 30),
		rl.NewRectangle(1000, 810, 140, 30),
	}
	presets := [][3]float64{{80, 8, 8}, {140, 15, 12}, {260, 25, 18}}
	for i, r := range presetRects {
		if clicked(mouse, r) {
			a.config.Echo.DelayMS, a.config.Echo.Feedback, a.config.Echo.MixPercent = presets[i][0], presets[i][1], presets[i][2]
			a.config.Echo.Enabled = true
			changed = true
		}
	}
	for i := range a.settings.GlobalPresets {
		y := float32(700 + i*50)
		if clicked(mouse, rl.NewRectangle(1360, y, 82, 38)) {
			a.loadGlobalPreset(i)
			return
		}
		if clicked(mouse, rl.NewRectangle(1452, y, 82, 38)) {
			a.presetOverwrite = i
			a.presetNameDraft = a.settings.GlobalPresets[i].Name
			if strings.TrimSpace(a.presetNameDraft) == "" {
				a.presetNameDraft = fmt.Sprintf("PRESET %d", i+1)
			}
			return
		}
	}
	tracks := []rl.Rectangle{
		rl.NewRectangle(365, 700, 775, 24),
		rl.NewRectangle(365, 738, 775, 24),
		rl.NewRectangle(365, 776, 775, 24),
	}
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) {
		for i, track := range tracks {
			if rl.CheckCollisionPointRec(mouse, track) {
				a.echoDrag = i
				break
			}
		}
	}
	if a.echoDrag >= 0 && a.echoDrag < len(tracks) && rl.IsMouseButtonDown(rl.MouseLeftButton) {
		track := tracks[a.echoDrag]
		percent := max(0.0, min(100.0, float64((mouse.X-track.X)/track.Width*100)))
		switch a.echoDrag {
		case 0:
			a.config.Echo.DelayMS = math.Round((40+percent*4.6)/5) * 5
			a.config.Echo.Enabled = true
		case 1:
			a.config.Echo.Feedback = math.Round(percent * .7)
			a.config.Echo.Enabled = true
		case 2:
			a.config.Echo.MixPercent = math.Round(percent * .5)
			a.config.Echo.Enabled = true
		}
		changed = true
	}
	if changed {
		a.applyDSPAndSave()
	}
}

func (a *app) updateGlobalPresetModal(mouse rl.Vector2) {
	if rl.IsKeyPressed(rl.KeyEscape) || clicked(mouse, rl.NewRectangle(520, 590, 240, 55)) || clicked(mouse, rl.NewRectangle(1060, 277, 45, 45)) {
		a.presetOverwrite = -1
		return
	}
	if rl.IsKeyPressed(rl.KeyBackspace) {
		runes := []rune(a.presetNameDraft)
		if len(runes) > 0 {
			a.presetNameDraft = string(runes[:len(runes)-1])
		}
	}
	for char := rl.GetCharPressed(); char != 0; char = rl.GetCharPressed() {
		if char >= 32 && char != 127 && len([]rune(a.presetNameDraft)) < 18 {
			a.presetNameDraft += string(rune(char))
		}
	}
	if !clicked(mouse, rl.NewRectangle(840, 590, 240, 55)) {
		return
	}
	index := a.presetOverwrite
	if index >= 0 && index < len(a.settings.GlobalPresets) {
		a.storeGlobalPreset(index, a.presetNameDraft)
	}
	a.presetOverwrite = -1
}

func (a *app) storeGlobalPreset(index int, name string) {
	if index < 0 || index >= len(a.settings.GlobalPresets) {
		return
	}
	a.storeActiveView()
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("PRESET %d", index+1)
	}
	a.settings.GlobalPresets[index] = globalPreset{
		Saved: true, Name: name,
		TXConfig: a.txView.config, TXFilters: a.txView.filtersEnabled, TXGain: a.txView.gainEnabled,
		RXConfig: a.rxView.config, RXFilters: a.rxView.filtersEnabled, RXGain: a.rxView.gainEnabled,
		RXEmphasis: a.settings.RXEmphasis, RXEmphasisMode: a.settings.RXEmphasisMode, RXEmphasisMix: a.settings.RXEmphasisMix,
		TestToneHz: a.settings.TestToneHz, TXFadeEnabled: a.settings.TXFadeEnabled, TXFadeMS: a.settings.TXFadeMS,
	}
	a.message = fmt.Sprintf("Global preset “%s” saved", name)
	a.save()
}

func (a *app) loadGlobalPreset(index int) {
	if index < 0 || index >= len(a.settings.GlobalPresets) {
		return
	}
	preset := a.settings.GlobalPresets[index]
	if !preset.Saved {
		a.message = fmt.Sprintf("Global preset %d is empty", index+1)
		return
	}
	a.storeActiveView()
	a.txView.config, a.txView.filtersEnabled, a.txView.gainEnabled = preset.TXConfig, preset.TXFilters, preset.TXGain
	a.rxView.config, a.rxView.filtersEnabled, a.rxView.gainEnabled = preset.RXConfig, preset.RXFilters, preset.RXGain
	a.settings.RXEmphasis, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix = preset.RXEmphasis, preset.RXEmphasisMode, preset.RXEmphasisMix
	a.settings.TestToneHz, a.settings.TXFadeEnabled, a.settings.TXFadeMS = preset.TestToneHz, preset.TXFadeEnabled, preset.TXFadeMS
	a.txSignal.frequencyHz.Store(int64(math.Round(a.settings.TestToneHz)))
	configureViewDSP(&a.txView)
	configureViewDSP(&a.rxView)
	if a.mode == "rx" {
		a.loadView(a.rxView)
	} else {
		a.loadView(a.txView)
	}
	a.message = fmt.Sprintf("Global preset “%s” loaded", preset.Name)
	a.save()
}

func configureViewDSP(view *viewState) {
	if view == nil || view.processor == nil {
		return
	}
	effective := view.config
	if !view.filtersEnabled {
		effective.LowCutHz, effective.HighCutHz = 20, audio.DefaultSampleRate*.45
	}
	if !view.gainEnabled {
		effective.OutputGainDB = 0
	}
	view.processor.Configure(effective)
}

func (a *app) updatePersistentTXGain(mouse rl.Vector2) {
	if a.mode != "tx" {
		return
	}
	track := txGainTrackRectangle()
	if rl.IsMouseButtonPressed(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, rl.NewRectangle(track.X-12, track.Y-12, track.Width+24, track.Height+24)) {
		a.txGainDrag = true
	}
	if !a.txGainDrag || !rl.IsMouseButtonDown(rl.MouseLeftButton) {
		return
	}
	percent := max(0.0, min(100.0, float64((mouse.X-track.X)/track.Width*100)))
	a.config.OutputGainDB = math.Round((-12+percent*.24)*2) / 2
	a.settings.GainEnabled = true
	a.applyDSPAndSave()
}

func (a *app) updateRXEmphasis(mouse rl.Vector2) {
	if a.mode != "rx" || a.activeTab != 0 {
		return
	}
	changed := false
	if clicked(mouse, rl.NewRectangle(810, 684, 165, 42)) {
		a.settings.RXEmphasis = !a.settings.RXEmphasis
		changed = true
	}
	profiles := []string{"ssb", "fm50", "fm75"}
	for i, profile := range profiles {
		if clicked(mouse, rl.NewRectangle(float32(970+i*135), 684, 125, 42)) {
			a.settings.RXEmphasisMode = profile
			a.settings.RXEmphasis = true
			changed = true
		}
	}
	slider := rl.NewRectangle(900, 780, 500, 34)
	if a.settings.RXEmphasisMode == "ssb" && rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, slider) {
		a.settings.RXEmphasisMix = math.Round(max(0.0, min(100.0, float64((mouse.X-slider.X)/slider.Width*100)))/5) * 5
		a.settings.RXEmphasis = true
		changed = true
	}
	if !changed {
		return
	}
	applyRXEmphasis(&a.config, a.settings.RXEmphasis, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix)
	a.applyDSPAndSave()
}

func applyRXEmphasis(config *audio.Config, enabled bool, profile string, amount float64) {
	config.Emphasis, config.SSBClarityDB = audio.EmphasisOff, 0
	if !enabled {
		return
	}
	switch profile {
	case "fm50":
		config.Emphasis, config.EmphasisMicroseconds = audio.DeEmphasis, 50
	case "fm75":
		config.Emphasis, config.EmphasisMicroseconds = audio.DeEmphasis, 75
	default:
		config.SSBClarityDB = max(0, min(100, amount)) * 9 / 100
	}
}

func (a *app) updateTXFilterControls(mouse rl.Vector2) {
	if a.mode != "tx" || a.activeTab != 0 {
		return
	}
	if clicked(mouse, txFilterToggleRectangle()) {
		a.settings.FiltersEnabled = !a.settings.FiltersEnabled
		a.applyDSPAndSave()
	}
	if clicked(mouse, voiceShiftToggleRectangle()) {
		a.config.VoiceShiftEnabled = !a.config.VoiceShiftEnabled
		a.applyDSPAndSave()
	}
	for quality := audio.VoiceShiftNatural; quality <= audio.VoiceShiftIntense; quality++ {
		if clicked(mouse, voiceShiftQualityRectangle(int(quality))) {
			a.config.VoiceShiftQuality = quality
			a.config.VoiceShiftEnabled = true
			a.applyDSPAndSave()
		}
	}
	if clicked(mouse, voiceShiftAutoGainRectangle()) {
		a.config.VoiceShiftAutoGain = !a.config.VoiceShiftAutoGain
		a.applyDSPAndSave()
	}
	if clicked(mouse, voiceShiftVADRectangle()) {
		a.config.VoiceShiftVAD = !a.config.VoiceShiftVAD
		a.applyDSPAndSave()
	}
	if clicked(mouse, voiceShiftConsonantsRectangle()) {
		a.config.VoiceShiftConsonants = !a.config.VoiceShiftConsonants
		a.applyDSPAndSave()
	}
	preview := rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, voiceOriginalRectangle())
	if preview != a.voiceOriginalPreview {
		a.voiceOriginalPreview = preview
		a.applyDSP()
	}
	if clicked(mouse, txToneToggleRectangle()) {
		enabled := !a.txSignal.enabled.Load()
		a.txSignal.enabled.Store(enabled)
		if enabled {
			a.message = fmt.Sprintf("TX test tone: %.0f Hz at -20 dBFS", a.settings.TestToneHz)
		} else {
			a.message = "Test tone disabled"
		}
	}
	if clicked(mouse, txFadeToggleRectangle()) {
		a.settings.TXFadeEnabled = !a.settings.TXFadeEnabled
		a.save()
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(txToneSliderRectangle())) {
		percent := sliderPercent(mouse.X, txToneSliderRectangle())
		a.settings.TestToneHz = math.Round(percent*500) * 10
		a.txSignal.frequencyHz.Store(int64(a.settings.TestToneHz))
		a.save()
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(txFadeSliderRectangle())) {
		percent := sliderPercent(mouse.X, txFadeSliderRectangle())
		a.settings.TXFadeMS = math.Round(percent*300) * 10
		a.save()
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(txPresenceSliderRectangle())) {
		percent := sliderPercent(mouse.X, txPresenceSliderRectangle())
		a.config.TXPresenceDB = math.Round(percent*20) / 20 * 9
		a.applyDSPAndSave()
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(voiceShiftSliderRectangle())) {
		percent := sliderPercent(mouse.X, voiceShiftSliderRectangle())
		a.config.VoiceShiftSemitones = math.Round((-4+percent*8)*2) / 2
		a.config.VoiceShiftEnabled = true
		a.applyDSPAndSave()
	}
	if rl.IsMouseButtonDown(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, expandedSliderHitbox(voiceClaritySliderRectangle())) {
		a.config.VoiceShiftClarity = math.Round(sliderPercent(mouse.X, voiceClaritySliderRectangle())*20) * 5
		a.config.VoiceShiftEnabled = true
		a.applyDSPAndSave()
	}
}

func expandedSliderHitbox(slider rl.Rectangle) rl.Rectangle {
	return rl.NewRectangle(slider.X-10, slider.Y-10, slider.Width+20, slider.Height+20)
}

func sliderPercent(x float32, slider rl.Rectangle) float64 {
	return max(0.0, min(1.0, float64((x-slider.X)/slider.Width)))
}

func (a *app) toggleActiveSection() {
	switch a.activeTab {
	case 0:
		a.settings.FiltersEnabled = !a.settings.FiltersEnabled
	case 1:
		a.config.EQEnabled = !a.config.EQEnabled
	case 2:
		if a.mode == "rx" {
			a.config.Notch.Enabled = !a.config.Notch.Enabled
		} else {
			a.config.Compressor.Enabled = !a.config.Compressor.Enabled
		}
	case 3:
		if a.mode == "rx" {
			a.settings.RXWDSP.Enabled = !a.settings.RXWDSP.Enabled
			if a.settings.RXWDSP.Engine == wdsp.EngineClassic {
				a.config.NoiseEnabled = a.settings.RXWDSP.Enabled
			}
		} else {
			a.config.NoiseEnabled = !a.config.NoiseEnabled
		}
	case 4:
		if a.mode == "tx" {
			a.config.Echo.Enabled = !a.config.Echo.Enabled
		} else {
			a.settings.GainEnabled = !a.settings.GainEnabled
		}
	}
	a.applyDSPAndSave()
}

func (a *app) sectionEnabled(index int) bool {
	switch index {
	case 0:
		return a.settings.FiltersEnabled
	case 1:
		return a.config.EQEnabled
	case 2:
		if a.mode == "rx" {
			return a.config.Notch.Enabled
		}
		return a.config.Compressor.Enabled
	case 3:
		if a.mode == "rx" {
			return a.settings.RXWDSP.Enabled
		}
		return a.config.NoiseEnabled
	case 4:
		if a.mode == "tx" {
			return a.config.Echo.Enabled || a.settings.GainEnabled
		}
		return a.settings.GainEnabled
	}
	return false
}

func (a *app) applyDSP() {
	effective := a.config
	if a.voiceOriginalPreview && a.mode == "tx" {
		effective.VoiceShiftEnabled = false
	}
	if !a.settings.FiltersEnabled {
		effective.LowCutHz, effective.HighCutHz = 20, audio.DefaultSampleRate*.45
	}
	if !a.settings.GainEnabled {
		effective.OutputGainDB = 0
	}
	if a.mode == "rx" && a.settings.RXWDSP.Engine == wdsp.EngineWDSP {
		// Running two spectral reducers in series damages weak speech. WDSP owns
		// noise reduction while the rest of IC-DSP remains in the RX chain. Keep
		// classic NR off during WDSP bypass as well, so BYPASS is genuinely dry.
		effective.NoiseEnabled = false
	}
	if a.mode == "tx" && effective.OutputGainDB+effective.TXPresenceDB > 18 {
		effective.TXPresenceDB = max(0, 18-effective.OutputGainDB)
	}
	a.processor.Configure(effective)
	if a.rxWDSP != nil {
		a.rxWDSP.Configure(a.settings.RXWDSP)
	}
}

func (a *app) applyDSPAndSave() {
	a.applyDSP()
	a.save()
}

func (a *app) draw(mouse rl.Vector2) {
	profile := "tx"
	if a.radio.page == pageAudio {
		profile = a.mode
	}
	selectEditorColors(profile)
	status := a.engine.Status()
	a.drawNavigation()
	if a.radio.page != pageAudio {
		if a.radio.page == pageOperation {
			a.drawOperation(mouse)
		} else {
			a.drawRadioConfig(mouse)
		}
		return
	}
	direct := a.settings.connection() == connectionRemoteIP
	drawAudioProfileButton(audioProfileRect(0), "TX", !a.captures.visible && a.mode == "tx", color.red)
	drawAudioProfileButton(audioProfileRect(1), "RX", !a.captures.visible && a.mode == "rx", color.green)
	a.captures.drawTab()
	if a.captures.visible {
		a.captures.draw()
		return
	}
	if a.settings.isRemote() {
		a.drawRemoteAudioSelectors(mouse)
		if a.mode == "rx" {
			status = a.radio.rxAudio.meter.snapshot()
		} else {
			status = a.radio.txAudio.meter.snapshot()
		}
	} else {
		a.drawLocalAudioSelectors(mouse)
	}
	inputActivity, outputActivity := a.audioActivity(status)
	a.drawAudioRouteContext()
	a.drawSpectrum(30, 192, 1540, 173)
	a.drawMeters(inputActivity, outputActivity)
	if a.mode == "tx" {
		a.drawPersistentTXGain()
	} else {
		a.drawRXPanel(status, inputActivity)
	}
	a.drawTabs(mouse)
	a.drawDSPPanel()
	statusMessage, statusColor := a.message, dspColor.muted
	if a.settings.isRemote() {
		if a.mode == "rx" && (direct || statusMessage == "") {
			statusMessage, _ = a.radio.rxAudio.status.Load().(string)
		}
		if direct && a.mode == "tx" {
			ip := a.remoteIPState()
			state, _ := a.radio.snapshot()
			if detail := a.remoteIPModulationStatus(state, ip); detail != "" {
				statusMessage = detail
			} else if warning := ip.ModulationWarning(); warning != "" {
				statusMessage, statusColor = warning, dspColor.amber
			}
		}
	} else if warning := a.audioRouteWarning(); warning != "" {
		statusMessage, statusColor = warning, dspColor.amber
	}
	if a.txSignal != nil && a.txSignal.safetyActive.Load() {
		statusMessage, statusColor = "PROTECTION ACTIVE · TX LEVEL REDUCED", rl.Red
	}
	if statusMessage != "" {
		drawText(statusMessage, 35, 870, 18, statusColor)
	}
	if a.settings.isRemote() {
		a.drawRemoteAudioMenu()
	} else if a.openDeviceMenu >= 0 {
		a.drawDeviceMenu(mouse)
	}
	if a.presetOverwrite >= 0 {
		a.drawGlobalPresetModal()
	}
}

func (a *app) drawLocalAudioSelectors(mouse rl.Vector2) {
	inputLabel, outputLabel := "ENTRADA TX", "SALIDA A RADIO"
	if a.mode == "rx" {
		inputLabel, outputLabel = "DESDE RADIO", "ALTAVOCES RX"
	}
	inputValue, outputValue := deviceName(a.inputs, a.inIndex), deviceName(a.outputs, a.outIndex)
	if a.mode == "tx" && a.settings.MobileTXInput {
		inputValue = a.mobileAudioLabel(androidMicrophone)
	} else if a.mode == "tx" && a.settings.WindowsTXOutput != "" {
		inputValue = windowsAudioPrefix + a.settings.WindowsTXOutput
	}
	if a.mode == "rx" && a.settings.MobileRXOutput {
		outputValue = a.mobileAudioLabel(androidSpeaker)
	} else if a.mode == "rx" && a.settings.RXFollowDefault {
		outputValue = "WINDOWS → " + outputValue
	}
	inputAvailable := a.inIndex >= 0 && a.inIndex < len(a.inputs)
	outputAvailable := a.outIndex >= 0 && a.outIndex < len(a.outputs)
	if a.mode == "tx" && a.settings.MobileTXInput {
		inputAvailable = a.mobilePeer() != nil
	} else if a.mode == "tx" && a.settings.WindowsTXOutput != "" {
		inputAvailable = a.closeWindowsCapture != nil
	}
	if a.mode == "rx" && a.settings.MobileRXOutput {
		outputAvailable = a.mobilePeer() != nil
	}
	drawSelector(audioDeviceRect(0), inputLabel, inputValue, inputAvailable, mouse)
	drawSelector(audioDeviceRect(1), outputLabel, outputValue, outputAvailable, mouse)
}

func (a *app) drawAudioRouteContext() {
	label := "RADIO · IC-7300MK2 POR ETHERNET"
	if state := a.remoteIPState(); state.USBBridge {
		label = "RADIO · IC-7300 USB A TRAVÉS DEL SERVIDOR"
		if state.OpusAudio {
			label += " · OPUS"
		} else {
			label += " · PCM"
		}
	}
	switch a.settings.connection() {
	case connectionRemoteUSB:
		label = "RADIO · SERVIDOR IC-RADIO"
	case connectionLocal:
		if a.mode == "rx" {
			mic := deviceName(a.txView.inputs, a.txView.inIndex)
			if a.settings.MobileTXInput {
				mic = a.mobileAudioLabel(androidMicrophone)
			} else if a.settings.WindowsTXOutput != "" {
				mic = windowsAudioPrefix + a.settings.WindowsTXOutput
			}
			label = "ENTRADA TX  ·  " + mic
		} else {
			speakers := deviceName(a.rxView.outputs, a.rxView.outIndex)
			if a.settings.MobileRXOutput {
				speakers = a.mobileAudioLabel(androidSpeaker)
			} else if a.settings.RXFollowDefault {
				speakers = "WINDOWS → " + speakers
			}
			label = "ALTAVOCES RX  ·  " + speakers
		}
	}
	drawText(ellipsis(label, 115), 220, 163, 16, color.muted)
}

func (a *app) drawDeviceMenu(mouse rl.Vector2) {
	selector := audioDeviceRect(a.openDeviceMenu)
	choices, selected := a.localAudioChoices(a.openDeviceMenu)
	count := len(choices)
	visible := min(8, count)
	panel := rl.NewRectangle(selector.X, 160, selector.Width, float32(visible*44+8))
	rl.DrawRectangleRounded(panel, .04, 8, rl.NewColor(18, 18, 21, 255))
	rl.DrawRectangleRoundedLines(panel, .04, 8, color.signal)
	for row := 0; row < visible; row++ {
		index := a.deviceMenuScroll + row
		item := rl.NewRectangle(panel.X+4, panel.Y+4+float32(row*44), panel.Width-8, 42)
		if index == selected {
			rl.DrawRectangleRounded(item, .08, 5, rl.NewColor(56, 20, 28, 255))
		} else if rl.CheckCollisionPointRec(mouse, item) {
			rl.DrawRectangleRounded(item, .08, 5, rl.NewColor(42, 42, 47, 255))
		}
		label := choices[index].label
		drawText(ellipsis(label, 58), int32(panel.X+20), int32(item.Y+9), 17, color.text)
		if index == selected {
			drawText("✓", int32(panel.X+panel.Width-45), int32(item.Y+8), 18, color.signal)
		}
	}
	if a.deviceMenuScroll > 0 {
		drawText("▲", int32(panel.X+panel.Width-35), 165, 14, color.amber)
	}
	if a.deviceMenuScroll+visible < count {
		drawText("▼", int32(panel.X+panel.Width-35), int32(panel.Y+panel.Height-23), 14, color.amber)
	}
}

func drawEngravedPanel(r rl.Rectangle) {
	fill := rl.NewColor(19, 19, 22, 255)
	rl.DrawRectangleRounded(r, .12, 8, fill)
	rl.DrawLineEx(rl.NewVector2(r.X+10, r.Y+2), rl.NewVector2(r.X+r.Width-10, r.Y+2), 2, rl.NewColor(85, 85, 91, 130))
	rl.DrawLineEx(rl.NewVector2(r.X+10, r.Y+r.Height-2), rl.NewVector2(r.X+r.Width-10, r.Y+r.Height-2), 2, rl.NewColor(72, 78, 79, 130))
	rl.DrawRectangleRoundedLines(r, .12, 8, rl.NewColor(103, 108, 109, 185))
}

func (a *app) drawRXPanel(status audioio.Status, input audioActivity) {
	r := rl.NewRectangle(530, 385, 540, 185)
	rl.DrawRectangleRounded(r, .25, 16, rl.NewColor(11, 24, 14, 255))
	stateColor := color.signal
	if !input.live {
		stateColor = color.muted
	}
	for i := 0; i < 3; i++ {
		rl.DrawRectangleRoundedLines(rl.NewRectangle(r.X-float32(i), r.Y-float32(i), r.Width+2*float32(i), r.Height+2*float32(i)), .25, 16, rl.NewColor(stateColor.R, stateColor.G, stateColor.B, uint8(220-i*55)))
	}
	drawMilitaryCentered("RX", r, 68, color.text, -27)
	drawCentered(input.label, r, 23, stateColor, 31)
	if status.Running {
		drawCentered(fmt.Sprintf("%g kHz · %.0f %% CPU", float64(status.SampleRate)/1000, status.CPULoad), r, 16, color.muted, 70)
	}
}

func drawSelector(r rl.Rectangle, label, value string, available bool, mouse rl.Vector2) {
	field := rl.NewRectangle(r.X, r.Y+3, r.Width, 58)
	drawDarkDisplay(field)
	if rl.CheckCollisionPointRec(mouse, r) {
		rl.DrawRectangleRoundedLines(field, .18, 8, color.signal)
	}
	drawText(label, int32(field.X+16), int32(field.Y+7), 15, color.muted)
	shade := color.text
	if !available {
		shade = color.amber
	}
	drawCenteredFitted(ellipsis(value, 68), rl.NewRectangle(field.X+8, field.Y+23, field.Width-45, 33), 22, shade)
	drawText("▼", int32(field.X+field.Width-27), int32(field.Y+27), 17, shade)
}

func (a *app) drawSpectrum(x, y, w, h float32) {
	r := rl.NewRectangle(x, y, w, h)
	drawInsetPanel(r, .04)
	graph := rl.NewRectangle(x+68, y+20, w-86, h-42)
	frequencyLabels := []struct {
		hz    float64
		label string
	}{{100, "100 Hz"}, {500, "500 Hz"}, {1000, "1 kHz"}, {2000, "2 kHz"}, {3000, "3 kHz"}, {5000, "5 kHz"}, {10000, "10 kHz"}}
	for _, tick := range frequencyLabels {
		xx := spectrumFrequencyX(graph, tick.hz)
		rl.DrawLine(int32(xx), int32(y+18), int32(xx), int32(y+h-22), rl.NewColor(40, 40, 45, 255))
	}
	for i := 0; i <= 6; i++ {
		yy := y + 20 + float32(i)*(h-40)/6
		rl.DrawLine(int32(x+65), int32(yy), int32(x+w-18), int32(yy), rl.NewColor(44, 44, 49, 255))
		drawText(fmt.Sprintf("%d dB", -i*10), int32(x+12), int32(yy-9), 15, color.muted)
	}
	a.updateSpectrumDisplay(float32(rl.GetFrameTime()))
	base := graph.Y + graph.Height
	step := graph.Width / spectrumVisualBars
	barWidth := max(float32(3), step*.68)
	plotHeight := graph.Height
	points := make([]rl.Vector2, spectrumVisualBars)
	for i := 0; i < spectrumVisualBars; i++ {
		xx := graph.X + (float32(i)+.5)*step
		averageY := spectrumDBY(base, plotHeight, a.spectrumAverage[i])
		if averageY < base {
			rl.DrawRectangle(int32(xx-barWidth*.46), int32(averageY), max(2, int32(barWidth*.92)), int32(base-averageY), rl.NewColor(144, 144, 154, 48))
		}

		value := max(float32(-60), min(float32(0), a.spectrumDisplay[i]))
		topY := spectrumDBY(base, plotHeight, value)
		points[i] = rl.NewVector2(xx, topY)
		for segmentDB := float32(-60); segmentDB < value; segmentDB += 5 {
			segmentTop := min(value, segmentDB+5)
			segmentY := spectrumDBY(base, plotHeight, segmentTop)
			segmentBottom := spectrumDBY(base, plotHeight, segmentDB)
			segmentHeight := max(float32(2), segmentBottom-segmentY-2)
			segmentColor := spectrumSegmentColor(segmentTop)
			rl.DrawRectangle(int32(xx-barWidth/2), int32(segmentY), max(2, int32(barWidth)), int32(segmentHeight), segmentColor)
		}
		if value > -60 {
			rl.DrawRectangle(int32(xx-barWidth*.7), int32(topY-2), max(2, int32(barWidth*1.4)), 4, rl.NewColor(125, 225, 118, 38))
		}

		peak := max(float32(-60), min(float32(0), a.spectrumPeak[i]))
		peakY := spectrumDBY(base, plotHeight, peak)
		if peak > -60 {
			rl.DrawRectangle(int32(xx-barWidth/2), int32(peakY-1), max(2, int32(barWidth)), 2, rl.NewColor(255, 190, 40, 230))
		}
	}
	for i := 1; i < len(points); i++ {
		rl.DrawLineEx(points[i-1], points[i], 6, rl.NewColor(118, 225, 114, 28))
	}
	for i := 1; i < len(points); i++ {
		rl.DrawLineEx(points[i-1], points[i], 2, rl.NewColor(225, 246, 224, 220))
	}
	for _, tick := range frequencyLabels {
		xx := spectrumFrequencyX(graph, tick.hz)
		labelX := xx - 22
		if tick.hz == spectrumMinHz {
			labelX = graph.X + 4
		}
		if tick.hz == spectrumMaxHz {
			labelX = graph.X + graph.Width - 58
		}
		drawText(tick.label, int32(labelX), int32(y+h-20), 14, color.muted)
	}
	graphX, graphW := x+68, w-86
	lowX := spectrumFrequencyX(graph, a.config.LowCutHz)
	highX := spectrumFrequencyX(graph, a.config.HighCutHz)
	if a.settings.FiltersEnabled {
		rl.DrawRectangle(int32(graphX), int32(y+20), int32(max(0, lowX-graphX)), int32(h-42), rl.NewColor(2, 7, 12, 155))
		rl.DrawRectangle(int32(highX), int32(y+20), int32(max(0, graphX+graphW-highX)), int32(h-42), rl.NewColor(2, 7, 12, 155))
		rl.DrawLineEx(rl.NewVector2(lowX, y+18), rl.NewVector2(lowX, y+h-22), 4, color.amber)
		rl.DrawLineEx(rl.NewVector2(highX, y+18), rl.NewVector2(highX, y+h-22), 4, color.amber)
		lowLabel := fmt.Sprintf("%.0f Hz", a.config.LowCutHz)
		highLabel := fmt.Sprintf("%.0f Hz", a.config.HighCutHz)
		drawText(lowLabel, int32(lowX+7), int32(y+23), 14, editorColor.accent)
		drawConsoleText(semiboldFont, highLabel, rl.NewRectangle(highX-80, y+19, 76, 24), 14, editorColor.accent)
	}
	if a.mode == "rx" {
		centerX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz)
		leftX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz-a.config.Notch.WidthHz/2)
		rightX := spectrumFrequencyX(graph, a.config.Notch.FrequencyHz+a.config.Notch.WidthHz/2)
		fillAlpha, lineAlpha := uint8(40), uint8(105)
		if a.config.Notch.Enabled {
			fillAlpha, lineAlpha = 95, 255
		}
		rl.DrawRectangle(int32(leftX), int32(y+20), max(1, int32(rightX-leftX)), int32(h-42), rl.NewColor(220, 42, 55, fillAlpha))
		for hatchX := leftX; hatchX <= rightX; hatchX += 8 {
			rl.DrawLine(int32(hatchX), int32(y+20), int32(hatchX), int32(y+h-22), rl.NewColor(255, 89, 104, fillAlpha))
		}
		rl.DrawLineEx(rl.NewVector2(leftX, y+18), rl.NewVector2(leftX, y+h-22), 3, rl.NewColor(color.amber.R, color.amber.G, color.amber.B, lineAlpha))
		rl.DrawLineEx(rl.NewVector2(rightX, y+18), rl.NewVector2(rightX, y+h-22), 3, rl.NewColor(color.amber.R, color.amber.G, color.amber.B, lineAlpha))
		rl.DrawLineEx(rl.NewVector2(centerX, y+18), rl.NewVector2(centerX, y+h-22), 4, rl.NewColor(color.red.R, color.red.G, color.red.B, lineAlpha))
		labelColor := rl.NewColor(color.amber.R, color.amber.G, color.amber.B, lineAlpha)
		drawText(fmt.Sprintf("NOTCH %.0f Hz · %.0f Hz", a.config.Notch.FrequencyHz, a.config.Notch.WidthHz), int32(centerX+8), int32(y+52), 13, labelColor)
		a.drawEmphasisCurve(rl.NewRectangle(graphX, y+20, graphW, h-42))
	}
}

func (a *app) updateSpectrumDisplay(dt float32) {
	if len(a.spectrumDisplay) != spectrumVisualBars {
		a.spectrumDisplay = make([]float32, spectrumVisualBars)
		a.spectrumAverage = make([]float32, spectrumVisualBars)
		a.spectrumPeak = make([]float32, spectrumVisualBars)
		a.spectrumPeakHold = make([]float32, spectrumVisualBars)
		for i := 0; i < spectrumVisualBars; i++ {
			a.spectrumDisplay[i], a.spectrumAverage[i], a.spectrumPeak[i] = -80, -80, -80
		}
	}
	dt = max(float32(0), min(float32(.1), dt))
	attack := float32(1 - math.Exp(-float64(dt)/.035))
	decay := float32(1 - math.Exp(-float64(dt)/.22))
	averageRate := float32(1 - math.Exp(-float64(dt)/1.4))
	for i := 0; i < spectrumVisualBars; i++ {
		position := float32(i) / float32(spectrumVisualBars-1)
		target := max(float32(-80), min(float32(0), spectrumLevelAt(a.spectrum, spectrumPositionFrequency(position))))
		rate := decay
		if target > a.spectrumDisplay[i] {
			rate = attack
		}
		a.spectrumDisplay[i] += (target - a.spectrumDisplay[i]) * rate
		a.spectrumAverage[i] += (target - a.spectrumAverage[i]) * averageRate
		if a.spectrumDisplay[i] >= a.spectrumPeak[i] {
			a.spectrumPeak[i] = a.spectrumDisplay[i]
			a.spectrumPeakHold[i] = .5
		} else if a.spectrumPeakHold[i] > 0 {
			a.spectrumPeakHold[i] -= dt
		} else {
			a.spectrumPeak[i] = max(a.spectrumDisplay[i], a.spectrumPeak[i]-32*dt)
		}
	}
}

func spectrumDBY(base, height, db float32) float32 {
	db = max(float32(-60), min(float32(0), db))
	return base - (db+60)/60*height
}

func spectrumSegmentColor(db float32) rl.Color {
	switch {
	case db >= -10:
		return rl.NewColor(255, 93, 78, 245)
	case db >= -25:
		return rl.NewColor(255, 190, 40, 245)
	case db >= -40:
		return rl.NewColor(52, 230, 105, 245)
	default:
		return rl.NewColor(87, 155, 92, 240)
	}
}

func (a *app) drawEmphasisCurve(graph rl.Rectangle) {
	if !a.settings.RXEmphasis {
		return
	}
	curveColor := rl.NewColor(187, 209, 190, 245)
	baseline := graph.Y + graph.Height*.42
	var previous rl.Vector2
	for i := 0; i <= 80; i++ {
		position := float32(i) / 80
		frequency := spectrumPositionFrequency(position)
		cfg := audio.DefaultConfig()
		cfg.LowCutHz, cfg.HighCutHz, cfg.EQEnabled, cfg.Notch.Enabled = 20, audio.DefaultSampleRate*.45, false, false
		applyRXEmphasis(&cfg, true, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix)
		off := cfg
		applyRXEmphasis(&off, false, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix)
		db := audio.ResponseDB(cfg, audio.DefaultSampleRate, frequency) - audio.ResponseDB(off, audio.DefaultSampleRate, frequency)
		point := rl.NewVector2(graph.X+position*graph.Width, baseline-float32(db)*3.2)
		if i > 0 {
			rl.DrawLineEx(previous, point, 3, curveColor)
		}
		previous = point
	}
	label := "SSB EMPHASIS"
	if a.settings.RXEmphasisMode == "fm50" {
		label = "FM DE-EMPHASIS · 50 µs"
	} else if a.settings.RXEmphasisMode == "fm75" {
		label = "FM DE-EMPHASIS · 75 µs"
	}
	drawText(label, int32(graph.X+graph.Width-230), int32(graph.Y+8), 14, curveColor)
}

func (a *app) drawMeters(input, output audioActivity) {
	drawMeter(30, 385, 440, 185, "ENTRADA", input)
	drawMeter(1130, 385, 440, 185, "SALIDA", output)
	if a.mode == "tx" {
		drawButton(safetyResetRectangle(), "RESET SAFE", a.txSignal != nil && a.txSignal.safetyActive.Load())
		drawMonitorButton(rl.NewRectangle(1460, 403, 82, 40), a.monitorEnabled())
	}
}

func safetyResetRectangle() rl.Rectangle {
	return rl.NewRectangle(1335, 403, 115, 40)
}

func drawMonitorButton(r rl.Rectangle, enabled bool) {
	fill := rl.NewColor(75, 25, 31, 255)
	border := rl.NewColor(162, 54, 64, 255)
	if enabled {
		fill, border = rl.NewColor(190, 17, 31, 255), rl.NewColor(255, 73, 84, 255)
		for i := 4; i >= 1; i-- {
			expand := float32(i * 2)
			rl.DrawRectangleRounded(rl.NewRectangle(r.X-expand, r.Y-expand, r.Width+expand*2, r.Height+expand*2), .2, 8, rl.NewColor(240, 38, 56, uint8(8+i*4)))
		}
	}
	rl.DrawRectangleRounded(r, .2, 8, fill)
	rl.DrawRectangleRoundedLines(r, .2, 8, border)
	drawCentered("MON", r, 18, color.text, 0)
}

func drawMeter(x, y, w, h float32, label string, activity audioActivity) {
	r := rl.NewRectangle(x, y, w, h)
	drawInsetPanel(r, .09)
	drawText(label, int32(x+25), int32(y+22), 28, color.text)
	drawAudioActivity(rl.NewRectangle(x+25, y+59, w-50, 25), activity)
	bar := rl.NewRectangle(x+25, y+88, w-50, 46)
	rl.DrawRectangleRounded(bar, .15, 6, rl.NewColor(11, 11, 14, 255))
	norm := float32(math.Max(0, math.Min(1, float64((activity.level+60)/60))))
	for i := 0; i < 30; i++ {
		xx := bar.X + 7 + float32(i)*(bar.Width-14)/30
		c := meterGradient(float32(i) / 29)
		if float32(i)/30 >= norm {
			c = rl.NewColor(48, 48, 53, 255)
		}
		rl.DrawRectangle(int32(xx), int32(bar.Y+8), int32((bar.Width-20)/32), int32(bar.Height-16), c)
	}
	drawText("-60       -40       -20       -10    -3  0 dB", int32(x+28), int32(y+145), 15, color.muted)
}

func meterGradient(position float32) rl.Color {
	position = max(float32(0), min(float32(1), position))
	stops := []struct {
		at    float32
		color rl.Color
	}{
		{0, rl.NewColor(72, 165, 80, 255)},
		{.24, rl.NewColor(28, 232, 129, 255)},
		{.56, rl.NewColor(91, 235, 48, 255)},
		{.78, rl.NewColor(230, 235, 32, 255)},
		{.92, rl.NewColor(255, 183, 24, 255)},
		{1, rl.NewColor(239, 61, 35, 255)},
	}
	for i := 1; i < len(stops); i++ {
		if position <= stops[i].at {
			span := stops[i].at - stops[i-1].at
			amount := (position - stops[i-1].at) / span
			return mix(stops[i-1].color, stops[i].color, amount)
		}
	}
	return stops[len(stops)-1].color
}

func (a *app) drawPersistentTXGain() {
	r := txGainPanelRectangle()
	drawInsetPanel(r, .08)
	rl.DrawRectangleRoundedLines(r, .08, 8, editorColor.edge)
	drawText("GANANCIA TX", int32(r.X+24), int32(r.Y+23), 22, color.text)
	value := rl.NewRectangle(r.X+r.Width-150, r.Y+16, 125, 40)
	drawControlValue(value, fmt.Sprintf("%+.1f dB", a.config.OutputGainDB))
	drawMechanicalSlider(txGainTrackRectangle(), (a.config.OutputGainDB+12)/24*100, controlColor.active)
}

func (a *app) radioStateLabel() string {
	switch a.radioState {
	case stateRX:
		return "RX LISTENING"
	case stateTXReady:
		if a.rxView.engine != nil && a.rxView.engine.Status().Running {
			return "TX READY · RX ACTIVE"
		}
		return "TX READY"
	case stateTransmitting:
		return "TRANSMITTING"
	case stateError:
		return "ROUTING ERROR"
	default:
		return "INITIALIZING"
	}
}

func (a *app) drawPTTSettings() {
	drawConfigCard(configContentRect)
	drawText("Ajustes PTT", 64, 413, 31, configText)
	drawConfigCard(rl.NewRectangle(64, 471, 650, 337))
	drawConfigCard(rl.NewRectangle(763, 471, 767, 337))
	drawText("Atajo de teclado", 88, 496, 22, configText)
	captureLabel := a.shortcutLabel()
	if a.capturingPTTKey {
		captureLabel = "PULSA UNA TECLA O COMBINACIÓN…"
	}
	drawButton(pttShortcutRect, captureLabel, a.capturingPTTKey)
	drawConfigButton(pttResetRect, "RESTABLECER", false,
		!slices.Contains(a.settings.USBDial.Keys[:], int32(rl.KeySpace)), false)
	drawText("Escape vuelve a RX de inmediato.", 88, 716, 17, configMuted)
	drawText("Modo de pulsación", 787, 491, 22, configText)
	drawModeCard(pttHoldRect, "MANTENER", "TX mientras mantienes pulsado el atajo", a.settings.PTTMode == "hold")
	drawModeCard(pttLockRect, "ENCLAVAR", "Una pulsación activa TX y otra vuelve a RX", a.settings.PTTMode == "lock")
	drawWrappedText("En modo Mantener, al perder el foco la radio vuelve a RX.", 787, 769, 700, 16, 21, configMuted)
}

func drawModeCard(r rl.Rectangle, title, description string, selected bool) {
	r, ink := drawConfigControl(r, selected, true, false)
	rl.DrawCircleLines(int32(r.X+28), int32(r.Y+31), 8, ink)
	if selected {
		rl.DrawCircle(int32(r.X+28), int32(r.Y+31), 4, ink)
	}
	drawText(title, int32(r.X+48), int32(r.Y+17), 21, ink)
	drawWrappedText(description, int32(r.X+20), int32(r.Y+59), int32(r.Width-40), 15, 22, ink)
}

func drawWrappedText(text string, x, y, maxWidth, size, lineHeight int32, c rl.Color) {
	words := strings.Fields(text)
	if len(words) == 0 {
		return
	}
	line := words[0]
	lineY := y
	for _, word := range words[1:] {
		candidate := line + " " + word
		actualSize := readableSize(size)
		measurement := rl.MeasureTextEx(interfaceFont(actualSize), candidate, float32(actualSize), fontSpacing(actualSize))
		if measurement.X <= float32(maxWidth) {
			line = candidate
			continue
		}
		drawText(line, x, lineY, size, c)
		line, lineY = word, lineY+lineHeight
	}
	drawText(line, x, lineY, size, c)
}

func (a *app) drawTabs(mouse rl.Vector2) {
	labels := []string{"FILTERS", "EQUALIZER", "COMPRESSOR", "NOISE REDUCTION", "GAIN"}
	if a.mode == "rx" {
		labels[2] = "NOTCH"
	} else {
		labels[4] = "EFFECTS"
	}
	for i, label := range labels {
		r := tabRectangle(i)
		active := i == a.activeTab
		fill := rl.NewColor(27, 31, 32, 255)
		hovered := rl.CheckCollisionPointRec(mouse, r)
		if hovered {
			fill = rl.NewColor(34, 34, 39, 255)
		}
		if active {
			fill = editorColor.fill
			for glow := 5; glow >= 1; glow-- {
				expand := float32(glow)
				gr := rl.NewRectangle(r.X-expand, r.Y-expand, r.Width+expand*2, r.Height+expand*2)
				rl.DrawRectangleRounded(gr, .22, 10, rl.NewColor(editorColor.accent.R, editorColor.accent.G, editorColor.accent.B, uint8(3+glow*3)))
			}
		}
		rl.DrawRectangleRounded(rl.NewRectangle(r.X+2, r.Y+5, r.Width, r.Height), .22, 10, rl.NewColor(5, 7, 8, 190))
		rl.DrawRectangleRounded(r, .22, 10, fill)
		rl.DrawLineEx(rl.NewVector2(r.X+18, r.Y+4), rl.NewVector2(r.X+r.Width-18, r.Y+4), 2, rl.NewColor(155, 160, 160, 90))
		border := color.border
		if active {
			border = editorColor.accent
		} else if hovered {
			border = rl.NewColor(87, 87, 94, 255)
		}
		rl.DrawRectangleRoundedLines(r, .22, 10, border)
		stateColor := color.muted
		if a.sectionEnabled(i) {
			stateColor = color.green
		}
		rl.DrawCircle(int32(r.X+20), int32(r.Y+r.Height/2), 6, stateColor)
		if active {
			rl.DrawRectangleRounded(rl.NewRectangle(r.X+12, r.Y+r.Height-6, r.Width-24, 5), 1, 5, editorColor.accent)
		}
		c := color.text
		if active {
			c = editorColor.accent
		}
		drawCentered(label, r, 20, c, 0)
	}
}

func (a *app) drawDSPPanel() {
	r := rl.NewRectangle(35, 650, 1530, 210)
	drawControlPanel(r)
	// A fine outer keyline identifies which independent profile is being
	// edited, even when every control in the current section is disabled.
	rl.DrawRectangleRoundedLines(rl.NewRectangle(r.X+3, r.Y+3, r.Width-6, r.Height-6), .04, 8, editorColor.outline)
	if a.activeTab != 1 && !(a.mode == "tx" && (a.activeTab == 0 || a.activeTab == 4)) && !(a.mode == "rx" && a.activeTab == 3) {
		drawSectionToggle(a.sectionEnabled(a.activeTab))
	}
	switch a.activeTab {
	case 0:
		a.drawFilters()
	case 1:
		a.drawEQ()
	case 2:
		if a.mode == "rx" {
			a.drawNotch()
		} else {
			a.drawCompressor()
		}
	case 3:
		a.drawNoiseReduction()
	case 4:
		if a.mode == "tx" {
			a.drawEffects()
		} else {
			a.drawGain()
		}
	}
}

func (a *app) drawFilters() {
	if a.mode == "tx" {
		a.drawTXFilterControls()
		return
	}
	drawText("VOICE BAND-PASS", 55, 680, 25, dspColor.amber)
	drawText(fmt.Sprintf("Low cut: %.0f Hz", a.config.LowCutHz), 55, 720, 22, dspColor.text)
	drawText(fmt.Sprintf("High cut: %.0f Hz", a.config.HighCutHz), 55, 755, 22, dspColor.text)
	drawText("Drag the amber lines directly on the spectrum.", 55, 810, 18, dspColor.muted)
	a.drawRXEmphasisControls()
}

func (a *app) drawTXFilterControls() {
	drawRecessedControlWell(rl.NewRectangle(45, 662, 520, 45), false)
	drawText("VOICE BAND-PASS", 65, 670, 19, dspColor.amber)
	drawButton(txFilterToggleRectangle(), "ENABLED", a.settings.FiltersEnabled)

	drawRecessedControlWell(rl.NewRectangle(45, 711, 520, 135), false)
	drawText("VOICE SHIFTER", 65, 717, 18, dspColor.amber)
	drawButton(voiceShiftToggleRectangle(), "ACTIVE", a.config.VoiceShiftEnabled)
	drawButton(voiceOriginalRectangle(), "A/B", a.voiceOriginalPreview)
	drawButton(voiceShiftVADRectangle(), "VAD", a.config.VoiceShiftVAD)
	qualityLabels := []string{"NATURAL", "BALANCED", "INTENSE"}
	for quality, label := range qualityLabels {
		drawButton(voiceShiftQualityRectangle(quality), label, int(a.config.VoiceShiftQuality) == quality)
	}
	drawButton(voiceShiftAutoGainRectangle(), "AUTO LEVEL", a.config.VoiceShiftAutoGain)
	drawMechanicalSlider(voiceShiftSliderRectangle(), (a.config.VoiceShiftSemitones+4)/8*100, controlColor.active)
	drawText("PITCH", 65, 783, 12, dspColor.text)
	drawControlValue(rl.NewRectangle(445, 780, 95, 24), fmt.Sprintf("%+.1f ST", a.config.VoiceShiftSemitones))
	drawText("CLARITY", 65, 814, 12, dspColor.text)
	drawMechanicalSlider(voiceClaritySliderRectangle(), a.config.VoiceShiftClarity, controlColor.active)
	drawControlValue(rl.NewRectangle(445, 811, 95, 24), fmt.Sprintf("%.0f %%", a.config.VoiceShiftClarity))
	drawButton(voiceShiftConsonantsRectangle(), "CONSONANTS", a.config.VoiceShiftConsonants)

	drawRecessedControlWell(rl.NewRectangle(575, 662, 975, 56), false)
	drawText("TONE GENERATOR", 590, 674, 18, dspColor.amber)
	drawButton(txToneToggleRectangle(), "TONE", a.txSignal.enabled.Load())
	drawControlValue(rl.NewRectangle(945, 670, 140, 38), formatToneFrequency(a.settings.TestToneHz))
	drawText("0 Hz", 1095, 675, 14, dspColor.text)
	drawMechanicalSlider(txToneSliderRectangle(), a.settings.TestToneHz/5000*100, controlColor.active)
	drawText("5 kHz", 1510, 675, 14, dspColor.text)

	drawRecessedControlWell(rl.NewRectangle(575, 722, 975, 56), false)
	drawText("FADE ON PTT", 590, 731, 18, dspColor.amber)
	drawText("Progressive audio fade when TX starts", 590, 753, 14, dspColor.text)
	drawButton(txFadeToggleRectangle(), "ENABLED", a.settings.TXFadeEnabled)
	drawControlValue(rl.NewRectangle(945, 730, 140, 38), fmt.Sprintf("%.0f ms", a.settings.TXFadeMS))
	drawText("0 ms", 1095, 735, 14, dspColor.text)
	drawMechanicalSlider(txFadeSliderRectangle(), a.settings.TXFadeMS/3000*100, controlColor.active)
	drawText("3000 ms", 1490, 735, 14, dspColor.text)

	drawRecessedControlWell(rl.NewRectangle(575, 782, 975, 64), false)
	drawText("TX PRESENCE", 590, 791, 18, dspColor.amber)
	drawText("Broad boost above 1.8 kHz", 590, 815, 14, dspColor.text)
	drawControlValue(rl.NewRectangle(945, 790, 140, 42), fmt.Sprintf("%+.1f dB", a.config.TXPresenceDB))
	drawText("0 dB", 1095, 797, 14, dspColor.text)
	drawMechanicalSlider(txPresenceSliderRectangle(), a.config.TXPresenceDB/9*100, controlColor.active)
	drawText("+9 dB", 1510, 797, 14, dspColor.text)
}

func drawControlValue(r rl.Rectangle, value string) {
	drawDarkDisplay(r)
	drawCentered(value, r, 18, color.text, 0)
}

func formatToneFrequency(hz float64) string {
	if hz >= 1000 {
		return fmt.Sprintf("%.2f kHz", hz/1000)
	}
	return fmt.Sprintf("%.0f Hz", hz)
}

func (a *app) drawRXEmphasisControls() {
	rl.DrawLine(775, 675, 775, 825, dspColor.border)
	drawText("RX EMPHASIS", 810, 730, 22, dspColor.amber)
	drawButton(rl.NewRectangle(810, 684, 165, 42), "ENABLED", a.settings.RXEmphasis)
	profiles := []struct{ key, label string }{{"ssb", "SSB"}, {"fm50", "FM 50 µs"}, {"fm75", "FM 75 µs"}}
	for i, profile := range profiles {
		drawButton(rl.NewRectangle(float32(970+i*135), 684, 125, 42), profile.label, a.settings.RXEmphasisMode == profile.key)
	}
	if a.settings.RXEmphasisMode == "ssb" {
		drawText(fmt.Sprintf("SSB presence: %.0f %%", a.settings.RXEmphasisMix), 810, 765, 17, dspColor.muted)
		drawRecessedControlWell(rl.NewRectangle(875, 782, 555, 34), false)
		drawCompactSlider(rl.NewRectangle(900, 790, 500, 14), a.settings.RXEmphasisMix)
		drawText("0 %", 810, 784, 15, dspColor.muted)
		drawText("100 %", 1415, 784, 15, dspColor.muted)
	} else {
		drawText("Standard FM de-emphasis · fixed amount", 810, 775, 18, dspColor.muted)
		drawText("The violet curve shows the applied response.", 810, 810, 17, dspColor.text)
	}
}

func drawCompactSlider(track rl.Rectangle, percent float64) {
	drawCompactSliderColor(track, percent, rl.NewColor(187, 209, 190, 255))
}

func drawCompactSliderColor(track rl.Rectangle, percent float64, active rl.Color) {
	percent = max(0, min(100, percent))
	drawMechanicalSlider(track, percent, active)
}

func (a *app) drawEQ() {
	graph := eqGraphRectangle()
	drawRecessedControlWell(rl.NewRectangle(42, 700, 1518, 132), true)
	for _, frequency := range []float64{100, 500, 1000, 2000, 5000, 10000} {
		x := spectrumFrequencyX(graph, frequency)
		rl.DrawLine(int32(x), int32(graph.Y), int32(x), int32(graph.Y+graph.Height), rl.NewColor(57, 57, 62, 215))
	}
	for i := 0; i <= 4; i++ {
		y := graph.Y + float32(i)*graph.Height/4
		rl.DrawLine(int32(graph.X), int32(y), int32(graph.X+graph.Width), int32(y), rl.NewColor(48, 48, 53, 220))
		label := fmt.Sprintf("%+d dB", 12-i*6)
		labelSize := readableSize(15)
		labelWidth := rl.MeasureTextEx(interfaceFont(labelSize), label, float32(labelSize), fontSpacing(labelSize)).X
		drawText(label, int32(graph.X-labelWidth-8), int32(y-9), 15, color.muted)
	}
	points := make([]rl.Vector2, audio.EQBandCount)
	for i, gain := range a.config.EQGainsDB {
		x := eqBandX(graph, i)
		y := graph.Y + float32((12-gain)/24)*graph.Height
		points[i] = rl.NewVector2(x, y)
		if i > 0 {
			rl.DrawLineEx(points[i-1], points[i], 8, rl.NewColor(controlColor.eqLine.R, controlColor.eqLine.G, controlColor.eqLine.B, 30))
			rl.DrawLineEx(points[i-1], points[i], 3, controlColor.eqLine)
		}
		drawMechanicalHandle(x, y, controlColor.active, 10)
		labelX := x - 18
		if i == audio.EQBandCount-1 {
			labelX = x - 34
		}
		drawText(formatEQFrequency(audio.EQFrequencies[i]), int32(labelX), int32(graph.Y+graph.Height+5), 13, color.muted)
	}
	drawText("EQUALIZER · 11 BANDS · 100 Hz - 10 kHz", 55, 670, 20, dspColor.amber)
	drawButton(rl.NewRectangle(1130, 654, 190, 42), "RESET EQ", false)
	drawButton(rl.NewRectangle(1330, 654, 190, 42), "BYPASS", !a.config.EQEnabled)
}

func (a *app) drawCompressor() {
	percent := (-(a.config.Compressor.TargetDBFS) - 6) / 24 * 100
	drawText("COMPRESSION", 55, 680, 25, dspColor.amber)
	drawText("Preset steps: 0 · 20 · 40 · 60 · 80 · 100 %", 55, 715, 20, dspColor.muted)
	drawValueSlider(percent, fmt.Sprintf("%.0f %%", percent), "GENTLE", "MAXIMUM")
	drawText(fmt.Sprintf("Automatic target: %.0f dBFS", a.config.Compressor.TargetDBFS), 1210, 810, 19, dspColor.text)
}

func (a *app) drawNotch() {
	percent := (a.config.Notch.FrequencyHz - 100) / 3900 * 100
	drawText("NOTCH FILTER", 55, 680, 25, dspColor.amber)
	drawText("Drag the red center and amber edges directly on the spectrum", 55, 715, 20, dspColor.muted)
	drawValueSlider(percent, fmt.Sprintf("%.0f Hz", a.config.Notch.FrequencyHz), "100 Hz", "4 kHz")
	drawCentered(fmt.Sprintf("Ancho %.0f Hz · %.0f dB · Rueda: ancho · Shift+rueda: profundidad", a.config.Notch.WidthHz, a.config.Notch.DepthDB), rl.NewRectangle(270, 822, 900, 18), 16, dspColor.text, 0)
}

func (a *app) drawNoiseReduction() {
	if a.mode == "rx" {
		a.drawWDSPNoiseReduction()
		return
	}
	drawText("NOISE REDUCTION", 55, 680, 25, dspColor.amber)
	drawText("Reduction level", 55, 715, 20, dspColor.muted)
	drawValueSlider(a.config.NoiseStrength, fmt.Sprintf("%.0f %%", a.config.NoiseStrength), "0 %", "100 %")
	drawText("INTEGRATION", 1200, 710, 19, dspColor.muted)
	labels := []string{"SLOW", "MEDIUM", "FAST"}
	speeds := []audio.NoiseSpeed{audio.NoiseSlow, audio.NoiseNormal, audio.NoiseFast}
	for i, label := range labels {
		drawButton(rl.NewRectangle(float32(1200+i*115), 742, 105, 42), label, a.config.NoiseSpeed == speeds[i])
	}
}

func (a *app) drawWDSPNoiseReduction() {
	config := a.settings.RXWDSP.Normalized()
	drawRecessedControlWell(rl.NewRectangle(45, 660, 1510, 39), false)
	drawText("WDSP NOISE REDUCTION", 65, 667, 20, dspColor.text)
	statusLabel, statusColor := "WDSP · NOT FOUND", rl.NewColor(145, 35, 42, 255)
	if a.rxWDSP != nil {
		status := a.rxWDSP.Status()
		if status.Available {
			statusLabel, statusColor = "WDSP "+status.Version+" · READY", rl.NewColor(18, 112, 67, 255)
		}
	}
	statusRect := rl.NewRectangle(425, 664, 230, 30)
	drawEngravedPanel(statusRect)
	drawCentered(statusLabel, statusRect, 14, statusColor, 0)
	drawButton(wdspBypassRectangle(), "BYPASS", !config.Enabled)

	drawText("ENGINE", 65, 713, 15, dspColor.text)
	drawButton(wdspClassicRectangle(), "CLASSIC", config.Engine == wdsp.EngineClassic)
	drawButton(wdspEngineRectangle(), "WDSP", config.Engine == wdsp.EngineWDSP)
	rl.DrawLine(530, 708, 530, 750, dspColor.border)
	drawText("ALGORITHM", 555, 713, 15, dspColor.text)
	drawButton(wdspNR2Rectangle(), "NR2", config.Algorithm == wdsp.AlgorithmNR2)
	drawButton(wdspNNRRectangle(), "NNR", config.Algorithm == wdsp.AlgorithmNNR)
	rl.DrawLine(990, 708, 990, 750, dspColor.border)
	drawText("MODEL", 1015, 713, 15, dspColor.text)
	drawButton(wdspStandardRectangle(), "STANDARD", config.Model == wdsp.ModelStandard)
	drawButton(wdspPremiumRectangle(), "PREMIUM", config.Model == wdsp.ModelPremium)
	if config.Algorithm == wdsp.AlgorithmNR2 {
		drawText("NNR ONLY", 1452, 748, 10, dspColor.muted)
	}

	drawButton(wdspAutoNotchRectangle(), "AUTO NOTCH", config.AutoNotch)
	drawButton(wdspBlankerRectangle(), "NOISE BLANKER", config.NoiseBlanker)
	drawText("REDUCTION", 535, 770, 14, dspColor.text)
	drawControlValue(rl.NewRectangle(690, 764, 90, 28), fmt.Sprintf("%.0f %%", config.Reduction))
	drawMechanicalSlider(wdspReductionSliderRectangle(), config.Reduction, controlColor.active)
	drawText("SIGNAL PROTECTION", 535, 808, 14, dspColor.text)
	drawControlValue(rl.NewRectangle(690, 802, 90, 28), fmt.Sprintf("%.0f %%", config.SignalProtection))
	drawMechanicalSlider(wdspProtectionSliderRectangle(), config.SignalProtection, controlColor.active)
	drawCentered("NR2 / NNR: voice noise  ·  Auto Notch: carriers  ·  Noise Blanker: impulses", rl.NewRectangle(45, 837, 1510, 18), 13, dspColor.muted, 0)
}

func (a *app) drawGain() {
	percent := (a.config.OutputGainDB + 12) / 24 * 100
	drawText("OUTPUT GAIN", 55, 680, 25, dspColor.amber)
	drawText("Calibrate the level sent to the radio USB audio input", 55, 715, 20, dspColor.muted)
	drawValueSlider(percent, fmt.Sprintf("%+.1f dB", a.config.OutputGainDB), "-12 dB", "+12 dB")
}

func (a *app) drawEffects() {
	drawRecessedControlWell(rl.NewRectangle(75, 680, 1090, 122), false)
	drawText("TX ECHO", 95, 650, 25, dspColor.text)
	box := rl.NewRectangle(55, 652, 28, 28)
	boxFill, boxBorder := color.panel2, color.border
	if a.config.Echo.Enabled {
		boxFill, boxBorder = color.amber, color.amber
	}
	rl.DrawRectangleRounded(box, .22, 6, boxFill)
	rl.DrawRectangleRoundedLines(box, .22, 6, boxBorder)
	if a.config.Echo.Enabled {
		drawText("✓", 59, 651, 22, dspColor.text)
	}
	drawEffectTrack(700, "DELAY", fmt.Sprintf("%.0f ms", a.config.Echo.DelayMS), (a.config.Echo.DelayMS-40)/460*100, 365, 775)
	drawEffectTrack(738, "FEEDBACK", fmt.Sprintf("%.0f %%", a.config.Echo.Feedback), a.config.Echo.Feedback/70*100, 365, 775)
	drawEffectTrack(776, "MIX", fmt.Sprintf("%.0f %%", a.config.Echo.MixPercent), a.config.Echo.MixPercent/50*100, 365, 775)

	toneLabels := []string{"DARK", "NEUTRAL", "BRIGHT"}
	tones := []audio.EchoTone{audio.EchoDark, audio.EchoNeutral, audio.EchoBright}
	for i, label := range toneLabels {
		drawButton(rl.NewRectangle(float32(95+i*165), 810, 150, 30), label, a.config.Echo.Tone == tones[i])
	}
	rl.DrawLine(625, 810, 625, 840, dspColor.border)
	presets := [][3]float64{{80, 8, 8}, {140, 15, 12}, {260, 25, 18}}
	for i, label := range []string{"SHORT", "MEDIUM", "LONG"} {
		preset := presets[i]
		selected := a.config.Echo.Enabled && math.Abs(a.config.Echo.DelayMS-preset[0]) < .5 &&
			math.Abs(a.config.Echo.Feedback-preset[1]) < .5 && math.Abs(a.config.Echo.MixPercent-preset[2]) < .5
		drawButton(rl.NewRectangle(float32(690+i*155), 810, 140, 30), label, selected)
	}
	rl.DrawLineEx(rl.NewVector2(1200, 670), rl.NewVector2(1200, 840), 2, dspColor.border)
	drawText("GLOBAL PRESETS", 1220, 662, 18, dspColor.text)
	for i, preset := range a.settings.GlobalPresets {
		y := float32(700 + i*50)
		label := fmt.Sprintf("PRESET %d", i+1)
		if preset.Saved && strings.TrimSpace(preset.Name) != "" {
			label = preset.Name
		}
		drawText(ellipsis(label, 13), 1220, int32(y+7), 16, dspColor.text)
		drawButton(rl.NewRectangle(1360, y, 82, 38), "LOAD", false)
		drawButton(rl.NewRectangle(1452, y, 82, 38), "SAVE", false)
	}

}

func (a *app) drawGlobalPresetModal() {
	index := a.presetOverwrite
	if index < 0 || index >= len(a.settings.GlobalPresets) {
		return
	}
	rl.DrawRectangle(0, 0, viewW, viewH, rl.NewColor(0, 0, 0, 195))
	panel := rl.NewRectangle(480, 255, 640, 415)
	rl.DrawRectangleRounded(panel, .06, 12, rl.NewColor(19, 19, 23, 255))
	rl.DrawRectangleRoundedLines(panel, .06, 12, color.amber)
	drawText("SAVE GLOBAL PRESET", 525, 295, 28, color.text)
	drawButton(rl.NewRectangle(1060, 277, 45, 45), "X", false)
	drawText("PRESET NAME", 525, 355, 18, color.muted)
	nameBox := rl.NewRectangle(525, 385, 550, 55)
	drawDarkDisplay(nameBox)
	drawText(ellipsis(a.presetNameDraft+"_", 19), 545, 400, 22, color.text)
	drawText(fmt.Sprintf("OVERWRITE SLOT %d?", index+1), 525, 470, 23, color.amber)
	drawWrappedText("All RX and TX DSP parameters will be saved together. The previous configuration in this slot will be replaced.", 525, 510, 550, 17, 26, color.muted)
	drawButton(rl.NewRectangle(520, 590, 240, 55), "CANCEL", false)
	drawButton(rl.NewRectangle(840, 590, 240, 55), "OVERWRITE", true)
}

func drawEffectTrack(y float32, label, value string, percent float64, x, width float32) {
	percent = max(0, min(100, percent))
	if label != "" {
		drawText(label, 95, int32(y-7), 18, dspColor.text)
		drawText(value, 260, int32(y-7), 18, dspColor.muted)
	}
	track := rl.NewRectangle(x, y+7, width, 10)
	drawMechanicalSlider(track, percent, controlColor.active)
}

func drawValueSlider(percent float64, value, left, right string) {
	percent = max(0, min(100, percent))
	drawRecessedControlWell(rl.NewRectangle(205, 742, 980, 100), false)
	track := rl.NewRectangle(270, 765, 900, 16)
	drawMechanicalSlider(track, percent, controlColor.active)
	for i := 0; i <= 5; i++ {
		x := int32(track.X + float32(i)*track.Width/5)
		rl.DrawLine(x, int32(track.Y+24), x, int32(track.Y+33), rl.NewColor(62, 70, 72, 255))
	}
	drawText(left, 270, 802, 16, dspColor.text)
	rightSize := readableSize(16)
	rightWidth := rl.MeasureTextEx(interfaceFont(rightSize), right, float32(rightSize), fontSpacing(rightSize)).X
	drawText(right, int32(track.X+track.Width-rightWidth), 802, 16, dspColor.text)
	drawText(value, 1210, 748, 38, dspColor.text)
}

func drawRecessedControlWell(r rl.Rectangle, dark bool) {
	fill := controlColor.well
	upper, lower := rl.NewColor(72, 80, 82, 170), rl.NewColor(245, 247, 246, 180)
	if dark {
		fill = rl.NewColor(21, 21, 24, 255)
		upper, lower = rl.NewColor(3, 7, 9, 220), rl.NewColor(84, 84, 90, 120)
	}
	rl.DrawRectangleRounded(rl.NewRectangle(r.X+1, r.Y+3, r.Width, r.Height), .12, 8, rl.NewColor(255, 255, 255, 85))
	rl.DrawRectangleRounded(r, .12, 8, fill)
	rl.DrawLineEx(rl.NewVector2(r.X+12, r.Y+2), rl.NewVector2(r.X+r.Width-12, r.Y+2), 2, upper)
	rl.DrawLineEx(rl.NewVector2(r.X+12, r.Y+r.Height-2), rl.NewVector2(r.X+r.Width-12, r.Y+r.Height-2), 2, lower)
	rl.DrawRectangleRoundedLines(r, .12, 8, editorColor.outline)
}

func drawMechanicalSlider(track rl.Rectangle, percent float64, active rl.Color) {
	if active == controlColor.active {
		active = editorColor.accent
	}
	percent = max(0, min(100, percent))
	rl.DrawRectangleRounded(rl.NewRectangle(track.X, track.Y+2, track.Width, track.Height), .5, 8, rl.NewColor(8, 13, 15, 125))
	rl.DrawRectangleRounded(track, .5, 8, controlColor.track)
	fill := rl.NewRectangle(track.X, track.Y, track.Width*float32(percent/100), track.Height)
	if fill.Width > 0 {
		rl.DrawRectangleRounded(rl.NewRectangle(fill.X-2, fill.Y-2, fill.Width+4, fill.Height+4), .5, 8, rl.NewColor(active.R, active.G, active.B, 32))
		rl.DrawRectangleRounded(fill, .5, 8, active)
		rl.DrawRectangleRounded(rl.NewRectangle(fill.X, fill.Y+fill.Height-3, fill.Width, 3), .5, 8, editorColor.edge)
	}
	handleX := track.X + track.Width*float32(percent/100)
	drawMechanicalHandle(handleX, track.Y+track.Height/2, active, max(float32(10), track.Height*.82))
}

func drawMechanicalHandle(x, y float32, active rl.Color, radius float32) {
	rl.DrawCircle(int32(x+2), int32(y+3), radius+2, rl.NewColor(0, 0, 0, 100))
	rl.DrawCircle(int32(x), int32(y), radius+1, rl.NewColor(8, 12, 14, 255))
	rl.DrawRing(rl.NewVector2(x, y), radius-2, radius+1, 0, 360, 32, active)
	rl.DrawCircle(int32(x), int32(y), radius-4, controlColor.track)
	rl.DrawCircle(int32(x-radius*.28), int32(y-radius*.28), max(float32(1), radius*.14), rl.NewColor(255, 255, 255, 220))
}

func drawSectionToggle(enabled bool) {
	label := "DISABLED"
	if enabled {
		label = "ENABLED"
	}
	drawButton(rl.NewRectangle(1370, 665, 180, 46), label, enabled)
}

func drawButton(r rl.Rectangle, label string, active bool) {
	if drawingConfig {
		drawConfigButton(r, label, active, true, false)
		return
	}
	fill := color.panel2
	border := editorColor.outline
	textColor := color.text
	if active {
		fill = editorColor.fill
		border = editorColor.accent
		textColor = rl.NewColor(242, 250, 246, 255)
		for glow := 5; glow >= 1; glow-- {
			expand := float32(glow * 2)
			glowRect := rl.NewRectangle(r.X-expand, r.Y-expand, r.Width+expand*2, r.Height+expand*2)
			rl.DrawRectangleRounded(glowRect, .18, 8, rl.NewColor(editorColor.accent.R, editorColor.accent.G, editorColor.accent.B, uint8(2+glow*2)))
		}
	}
	rl.DrawRectangleRounded(rl.NewRectangle(r.X+2, r.Y+4, r.Width, r.Height), .18, 6, rl.NewColor(3, 5, 6, 180))
	rl.DrawRectangleRounded(r, .18, 6, fill)
	rl.DrawLineEx(rl.NewVector2(r.X+10, r.Y+3), rl.NewVector2(r.X+r.Width-10, r.Y+3), 2, rl.NewColor(190, 196, 197, 80))
	rl.DrawRectangleRoundedLines(r, .18, 6, border)
	if active {
		rl.DrawRectangleRoundedLines(rl.NewRectangle(r.X+2, r.Y+2, r.Width-4, r.Height-4), .18, 6, rl.NewColor(editorColor.accent.R, editorColor.accent.G, editorColor.accent.B, 150))
	}
	drawCenteredFitted(label, r, 18, textColor)
}

func drawCenteredFitted(text string, r rl.Rectangle, requested int32, c rl.Color) {
	size := readableSize(requested)
	for size > 12 {
		font := interfaceFont(size)
		measurement := rl.MeasureTextEx(font, text, float32(size), fontSpacing(size))
		if measurement.X <= r.Width-12 && measurement.Y <= r.Height-6 {
			break
		}
		size--
	}
	font := interfaceFont(size)
	measurement := rl.MeasureTextEx(font, text, float32(size), fontSpacing(size))
	drawTextAtSize(text, int32(r.X+(r.Width-measurement.X)/2), int32(r.Y+(r.Height-measurement.Y)/2), size, c)
}

func drawCentered(text string, r rl.Rectangle, size int32, c rl.Color, offsetY float32) {
	actualSize := readableSize(size)
	font := interfaceFont(actualSize)
	measurement := rl.MeasureTextEx(font, text, float32(actualSize), fontSpacing(actualSize))
	drawTextAtSize(text, int32(r.X+(r.Width-measurement.X)/2), int32(r.Y+(r.Height-measurement.Y)/2+offsetY), actualSize, c)
}

func drawMilitaryCentered(text string, r rl.Rectangle, size int32, c rl.Color, offsetY float32) {
	measurement := rl.MeasureTextEx(militaryFont, text, float32(size), 1)
	rl.DrawTextEx(militaryFont, text, rl.NewVector2(r.X+(r.Width-measurement.X)/2, r.Y+(r.Height-measurement.Y)/2+offsetY), float32(size), 1, c)
}

func drawText(text string, x, y, size int32, c rl.Color) {
	drawTextAtSize(text, x, y, readableSize(size), c)
}

func drawTextAtSize(text string, x, y, size int32, c rl.Color) {
	rl.DrawTextEx(interfaceFont(size), text, rl.NewVector2(float32(x), float32(y)), float32(size), fontSpacing(size), c)
}

func drawMilitaryText(text string, x, y, size int32, c rl.Color) {
	rl.DrawTextEx(militaryFont, text, rl.NewVector2(float32(x), float32(y)), float32(size), 1, c)
}

func interfaceFont(size int32) rl.Font {
	if size <= 17 {
		return regularFont
	}
	return semiboldFont
}

func readableSize(size int32) int32 {
	if size <= 15 {
		return size + 4
	}
	if size <= 18 {
		return size + 3
	}
	if size <= 24 {
		return size + 2
	}
	return size
}

func fontSpacing(size int32) float32 {
	if size <= 18 {
		return .35
	}
	return .6
}

func latinCodepoints() []rune {
	result := make([]rune, 0, 228)
	for value := rune(32); value <= 255; value++ {
		result = append(result, value)
	}
	return append(result, '…', '⌄', '·', '✓', '▲', '▼', '—', '–', '±', '▾', '→', 'Δ')
}

func clicked(mouse rl.Vector2, r rl.Rectangle) bool {
	return rl.IsMouseButtonPressed(rl.MouseLeftButton) && rl.CheckCollisionPointRec(mouse, r)
}

func destinationRect() rl.Rectangle {
	w, h := float32(rl.GetScreenWidth()), float32(rl.GetScreenHeight())
	scale := min(w/viewW, h/viewH)
	return rl.NewRectangle((w-viewW*scale)/2, (h-viewH*scale)/2, viewW*scale, viewH*scale)
}

func virtualMouse() rl.Vector2 {
	d := destinationRect()
	m := rl.GetMousePosition()
	return rl.NewVector2((m.X-d.X)*viewW/d.Width, (m.Y-d.Y)*viewH/d.Height)
}

func deviceName(devices []audioio.Device, index int) string {
	if index < 0 || index >= len(devices) {
		return "No devices"
	}
	return devices[index].Name
}

func normalizedDeviceName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u")
	return replacer.Replace(name)
}

func isLoopbackDevice(name string) bool {
	name = normalizedDeviceName(name)
	for _, marker := range []string{"stereo mix", "mezcla estereo", "loopback", "what u hear", "cable output", "virtual output"} {
		if strings.Contains(name, marker) {
			return true
		}
	}
	return false
}

func isRadioUSBCodec(name string) bool {
	return strings.Contains(normalizedDeviceName(name), "usb audio codec")
}

func isConfiguredRadioOutput(activeOutput, configuredOutput string) bool {
	// Windows can expose the MK2 under a generic name, so require it to
	// match the configured TX route before treating it as the radio output.
	return isRadioUSBCodec(activeOutput) ||
		strings.EqualFold(activeOutput, configuredOutput) &&
			strings.Contains(normalizedDeviceName(activeOutput), "usb audio device")
}

func monitorRouteRisk(txInput, monitorOutput string) string {
	if isLoopbackDevice(txInput) {
		return "the TX input captures system output (loopback)"
	}
	if isRadioUSBCodec(txInput) && isRadioUSBCodec(monitorOutput) {
		return "capture and monitor use the same USB Audio CODEC"
	}
	return ""
}

func (a *app) audioRouteWarning() string {
	if a.settings.MobileTXInput {
		return ""
	}
	input := deviceName(a.txView.inputs, a.txView.inIndex)
	output := deviceName(a.txView.outputs, a.txView.outIndex)
	if isLoopbackDevice(input) {
		return "WARNING · RISKY TX ROUTE · input captures Windows audio"
	}
	if isRadioUSBCodec(input) && isRadioUSBCodec(output) {
		return "WARNING · RISKY TX ROUTE · input and output use the radio USB Audio CODEC"
	}
	return ""
}
func namedDevice(devices []audioio.Device, name string) int {
	for i, d := range devices {
		if d.Name == name {
			return i
		}
	}
	for i, d := range devices {
		if d.IsDefault {
			return i
		}
	}
	return 0
}
func defaultDeviceIndex(devices []audioio.Device) int {
	for i, device := range devices {
		if device.IsDefault {
			return i
		}
	}
	return 0
}
func namedPort(ports []ptt.Port, name string) int {
	for i, p := range ports {
		if p.Name == name {
			return i
		}
	}
	return 0
}
func ellipsis(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + "…"
}
func mix(a, b rl.Color, amount float32) rl.Color {
	f := func(x, y uint8) uint8 { return uint8(float32(x) + (float32(y)-float32(x))*amount) }
	return rl.NewColor(f(a.R, b.R), f(a.G, b.G), f(a.B, b.B), 255)
}

func spectrumFrequencyPosition(hz float64) float32 {
	return logarithmicFrequencyPosition(hz, spectrumMinHz, spectrumMaxHz)
}

func logarithmicFrequencyPosition(hz, minimum, maximum float64) float32 {
	hz = max(minimum, min(maximum, hz))
	return float32(math.Log(hz/minimum) / math.Log(maximum/minimum))
}

func spectrumPositionFrequency(position float32) float64 {
	position = max(float32(0), min(float32(1), position))
	return spectrumMinHz * math.Pow(spectrumMaxHz/spectrumMinHz, float64(position))
}

func spectrumFrequencyX(graph rl.Rectangle, hz float64) float32 {
	return graph.X + spectrumFrequencyPosition(hz)*graph.Width
}

func spectrumXFrequency(graph rl.Rectangle, x float32) float64 {
	if graph.Width <= 0 {
		return spectrumMinHz
	}
	return spectrumPositionFrequency((x - graph.X) / graph.Width)
}

func spectrumLevelAt(levels []float32, hz float64) float32 {
	if len(levels) == 0 {
		return -80
	}
	position := max(0.0, min(1.0, hz/spectrumMaxHz)) * float64(len(levels)-1)
	lower := min(int(position), len(levels)-1)
	upper := min(lower+1, len(levels)-1)
	fraction := float32(position - float64(lower))
	return levels[lower] + fraction*(levels[upper]-levels[lower])
}

func eqBandX(graph rl.Rectangle, band int) float32 {
	band = max(0, min(audio.EQBandCount-1, band))
	return graph.X + logarithmicFrequencyPosition(audio.EQFrequencies[band], 100, 10000)*graph.Width
}

func eqGraphRectangle() rl.Rectangle {
	return rl.NewRectangle(100, 710, 1450, 90)
}

func txGainPanelRectangle() rl.Rectangle {
	return rl.NewRectangle(508, 385, 584, 185)
}

func txGainTrackRectangle() rl.Rectangle {
	return rl.NewRectangle(555, 485, 490, 10)
}

func txFilterToggleRectangle() rl.Rectangle {
	return rl.NewRectangle(390, 668, 150, 34)
}

func voiceShiftToggleRectangle() rl.Rectangle {
	return rl.NewRectangle(440, 714, 100, 28)
}

func voiceShiftQualityRectangle(quality int) rl.Rectangle {
	return rl.NewRectangle(float32(65+quality*85), 748, 80, 25)
}

func voiceShiftAutoGainRectangle() rl.Rectangle {
	return rl.NewRectangle(320, 748, 105, 25)
}

func voiceOriginalRectangle() rl.Rectangle {
	return rl.NewRectangle(275, 714, 75, 28)
}

func voiceShiftVADRectangle() rl.Rectangle {
	return rl.NewRectangle(355, 714, 80, 28)
}

func voiceShiftConsonantsRectangle() rl.Rectangle {
	return rl.NewRectangle(430, 748, 110, 25)
}

func voiceShiftSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(120, 790, 315, 10)
}

func voiceClaritySliderRectangle() rl.Rectangle {
	return rl.NewRectangle(120, 821, 315, 10)
}

func txToneToggleRectangle() rl.Rectangle {
	return rl.NewRectangle(820, 670, 115, 38)
}

func txFadeToggleRectangle() rl.Rectangle {
	return rl.NewRectangle(820, 730, 115, 38)
}

func txToneSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(1150, 682, 345, 14)
}

func txFadeSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(1150, 742, 325, 14)
}

func txPresenceSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(1150, 802, 345, 14)
}

func wdspClassicRectangle() rl.Rectangle  { return rl.NewRectangle(180, 706, 155, 42) }
func wdspEngineRectangle() rl.Rectangle   { return rl.NewRectangle(345, 706, 155, 42) }
func wdspNR2Rectangle() rl.Rectangle      { return rl.NewRectangle(680, 706, 130, 42) }
func wdspNNRRectangle() rl.Rectangle      { return rl.NewRectangle(820, 706, 130, 42) }
func wdspStandardRectangle() rl.Rectangle { return rl.NewRectangle(1110, 706, 180, 42) }
func wdspPremiumRectangle() rl.Rectangle  { return rl.NewRectangle(1300, 706, 180, 42) }
func wdspAutoNotchRectangle() rl.Rectangle {
	return rl.NewRectangle(65, 770, 205, 42)
}
func wdspBlankerRectangle() rl.Rectangle { return rl.NewRectangle(280, 770, 220, 42) }
func wdspBypassRectangle() rl.Rectangle  { return rl.NewRectangle(1370, 665, 170, 30) }
func wdspReductionSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(810, 773, 675, 12)
}
func wdspProtectionSliderRectangle() rl.Rectangle {
	return rl.NewRectangle(810, 811, 675, 12)
}

func tabRectangle(index int) rl.Rectangle {
	return rl.NewRectangle(float32(35+index*306), 590, 296, 56)
}

func formatEQFrequency(hz float64) string {
	if hz < 1000 {
		return fmt.Sprintf("%.0f", hz)
	}
	if math.Mod(hz, 1000) == 0 {
		return fmt.Sprintf("%.0fk", hz/1000)
	}
	return fmt.Sprintf("%.1fk", hz/1000)
}

func drawConsoleChassis() {
	rl.DrawRectangleGradientV(0, 0, viewW, viewH, rl.NewColor(18, 18, 21, 255), color.bg)
	rl.DrawRectangle(0, 0, viewW, 70, rl.NewColor(10, 10, 12, 255))
	for x := int32(70); x < viewW; x += 12 {
		rl.DrawLine(x-59, 59, x, 0, rl.NewColor(25, 25, 28, 255))
	}
	rl.DrawRectangleLinesEx(rl.NewRectangle(1, 1, viewW-2, viewH-2), 1, consoleEdge)
	rail := [...]rl.Vector2{{X: 0, Y: 69}, {X: 507, Y: 69}, {X: 529, Y: 59}, {X: viewW, Y: 59}}
	for i := 1; i < len(rail); i++ {
		rl.DrawLineEx(rail[i-1], rail[i], 2, color.red)
	}
}

func drawDarkDisplay(r rl.Rectangle) {
	rl.DrawRectangleRounded(rl.NewRectangle(r.X+2, r.Y+4, r.Width, r.Height), .18, 8, rl.NewColor(25, 27, 28, 150))
	rl.DrawRectangleRounded(r, .12, 8, color.bg)
	rl.DrawRectangleRoundedLines(r, .12, 8, color.border)
}

func drawInsetPanel(r rl.Rectangle, roundness float32) {
	rl.DrawRectangleRounded(r, roundness, 8, color.panel)
	rl.DrawRectangleRoundedLines(r, roundness, 8, color.border)
}

func drawControlPanel(r rl.Rectangle) {
	drawCutPanel(r, 7, color.panel2, consoleEdge, 1)
}

func (a *app) shortcutLabel() string {
	parts := ""
	if a.settings.PTTCtrl {
		parts += "CTRL + "
	}
	if a.settings.PTTAlt {
		parts += "ALT + "
	}
	if a.settings.PTTShift {
		parts += "SHIFT + "
	}
	return parts + bindingKeyName(a.effectivePTTKey())
}

func (a *app) effectivePTTKey() int32 {
	if a.settings.PTTKey == 0 {
		return rl.KeySpace
	}
	return a.settings.PTTKey
}

func bindingKeyName(key int32) string {
	if key >= rl.KeyA && key <= rl.KeyZ {
		return string(rune('A' + key - rl.KeyA))
	}
	if key >= rl.KeyZero && key <= rl.KeyNine {
		return string(rune('0' + key - rl.KeyZero))
	}
	// Raylib exposes constants through F12, while its GLFW backend delivers F1–F25.
	if key >= rl.KeyF1 && key <= rl.KeyF1+23 {
		return fmt.Sprintf("F%d", key-rl.KeyF1+1)
	}
	switch key {
	case rl.KeySpace:
		return "SPACE"
	case rl.KeyEnter:
		return "ENTER"
	case rl.KeyTab:
		return "TAB"
	case rl.KeyBackspace:
		return "RETROCESO"
	case rl.KeyInsert:
		return "INSERT"
	case rl.KeyDelete:
		return "SUPR"
	case rl.KeyHome:
		return "INICIO"
	case rl.KeyEnd:
		return "FIN"
	case rl.KeyPageUp:
		return "PAGE UP"
	case rl.KeyPageDown:
		return "PAGE DOWN"
	case rl.KeyUp:
		return "FLECHA ARRIBA"
	case rl.KeyDown:
		return "FLECHA ABAJO"
	case rl.KeyLeft:
		return "FLECHA IZQUIERDA"
	case rl.KeyRight:
		return "FLECHA DERECHA"
	}
	return fmt.Sprintf("TECLA %d", key)
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "settings.json"
	}
	return filepath.Join(dir, "IC-MIC", "settings.json")
}

func validTab(tab int) int {
	if tab < 0 || tab > 4 {
		return 0
	}
	return tab
}

func (a *app) load() {
	a.config = audio.DefaultConfig()
	a.config.LowCutHz, a.config.HighCutHz = 100, 3000
	a.config.Compressor.Enabled, a.config.Compressor.TargetDBFS = true, -18
	a.settings.FiltersEnabled, a.settings.GainEnabled = true, true
	a.settings.PTTMode, a.settings.PTTKey = "hold", rl.KeySpace
	a.settings.RXEmphasisMode, a.settings.RXEmphasisMix = "ssb", 50
	a.settings.RXWDSP = wdsp.DefaultConfig()
	a.settings.RXFollowDefault = true
	a.settings.TestToneHz, a.settings.TXFadeMS = 1000, 750
	a.settings.TXFadeEnabled = true
	a.settings.Signaling = defaultSignalingSettings()
	data, err := os.ReadFile(settingsPath())
	if err != nil {
		return
	}
	if json.Unmarshal(data, &a.settings) == nil {
		if a.settings.migrateConnectionMode() {
			a.radio.page = pageConfig
			a.message = "REMOTE-USB antiguo · Revisa los datos del servidor en Remote-IP."
		}
		a.loadRemoteIPPassword()
		a.config = a.settings.Config
		if a.settings.Version < 2 {
			a.settings.FiltersEnabled, a.settings.GainEnabled = true, true
		}
		if a.settings.Version < 3 || (a.settings.PTTMode != "hold" && a.settings.PTTMode != "lock") {
			a.settings.PTTMode, a.settings.PTTKey = "hold", rl.KeySpace
			a.settings.PTTCtrl, a.settings.PTTAlt, a.settings.PTTShift = false, false, false
		}
		if a.config.HighCutHz == 0 {
			a.config = audio.DefaultConfig()
			a.config.LowCutHz, a.config.HighCutHz = 100, 3000
		}
		if a.config.NoiseSpeed == "" {
			a.config.NoiseSpeed = audio.NoiseNormal
		}
		if a.settings.Version < 5 || (a.settings.RXEmphasisMode != "ssb" && a.settings.RXEmphasisMode != "fm50" && a.settings.RXEmphasisMode != "fm75") {
			a.settings.RXEmphasis, a.settings.RXEmphasisMode, a.settings.RXEmphasisMix = false, "ssb", 50
		}
		if a.settings.Version < 8 {
			a.config.Echo = audio.DefaultConfig().Echo
		}
		if a.settings.Version < 9 {
			a.settings.RXFollowDefault = true
		}
		if a.settings.Version < 10 {
			a.settings.TestToneHz, a.settings.TXFadeMS = 1000, 750
			a.settings.TXFadeEnabled = true
		}
		if a.settings.Version < 13 {
			a.config.VoiceShiftQuality, a.config.VoiceShiftAutoGain = audio.VoiceShiftBalanced, true
			a.settings.RXConfig.VoiceShiftQuality, a.settings.RXConfig.VoiceShiftAutoGain = audio.VoiceShiftBalanced, true
			for i := range a.settings.GlobalPresets {
				if a.settings.GlobalPresets[i].Saved {
					a.settings.GlobalPresets[i].TXConfig.VoiceShiftQuality = audio.VoiceShiftBalanced
					a.settings.GlobalPresets[i].TXConfig.VoiceShiftAutoGain = true
					a.settings.GlobalPresets[i].RXConfig.VoiceShiftQuality = audio.VoiceShiftBalanced
					a.settings.GlobalPresets[i].RXConfig.VoiceShiftAutoGain = true
				}
			}
		}
		if a.settings.Version < 14 {
			setVoiceShiftEnhancementDefaults := func(config *audio.Config) {
				config.VoiceShiftClarity = 50
				config.VoiceShiftVAD = true
				config.VoiceShiftConsonants = true
			}
			setVoiceShiftEnhancementDefaults(&a.config)
			setVoiceShiftEnhancementDefaults(&a.settings.RXConfig)
			for i := range a.settings.GlobalPresets {
				if a.settings.GlobalPresets[i].Saved {
					setVoiceShiftEnhancementDefaults(&a.settings.GlobalPresets[i].TXConfig)
					setVoiceShiftEnhancementDefaults(&a.settings.GlobalPresets[i].RXConfig)
				}
			}
		}
		if a.settings.Version < 15 {
			a.settings.Signaling = defaultSignalingSettings()
		}
		if a.settings.Version < 16 {
			a.settings.RXWDSP = wdsp.DefaultConfig()
		}
		a.settings.RXWDSP = a.settings.RXWDSP.Normalized()
		if a.settings.Signaling.RXCueVolume <= 0 {
			a.settings.Signaling.RXCueVolume = .18
		}
		a.settings.TestToneHz = max(0, min(5000, a.settings.TestToneHz))
		a.settings.TXFadeMS = max(0, min(3000, a.settings.TXFadeMS))
		a.config.LowCutHz = max(spectrumMinHz, a.config.LowCutHz)
	}
}

func (a *app) save() {
	// Capture the active editor before serializing both independent profiles.
	// This prevents an RX adjustment from ever being written into the TX slot.
	if a.txView.processor != nil && a.rxView.processor != nil {
		a.storeActiveView()
		a.settings.Config = a.txView.config
		a.settings.FiltersEnabled = a.txView.filtersEnabled
		a.settings.GainEnabled = a.txView.gainEnabled
		a.settings.TXActiveTab = validTab(a.txView.activeTab)
		a.settings.RXConfig = a.rxView.config
		a.settings.RXFilters = a.rxView.filtersEnabled
		a.settings.RXGain = a.rxView.gainEnabled
		a.settings.RXActiveTab = validTab(a.rxView.activeTab)
		if a.txView.inIndex >= 0 && a.txView.inIndex < len(a.txView.inputs) {
			a.settings.Input = a.txView.inputs[a.txView.inIndex].Name
		}
		if a.txView.outIndex >= 0 && a.txView.outIndex < len(a.txView.outputs) {
			a.settings.Output = a.txView.outputs[a.txView.outIndex].Name
		}
		if a.rxView.inIndex >= 0 && a.rxView.inIndex < len(a.rxView.inputs) {
			a.settings.RXInput = a.rxView.inputs[a.rxView.inIndex].Name
		}
		if a.rxView.outIndex >= 0 && a.rxView.outIndex < len(a.rxView.outputs) {
			a.settings.RXOutput = a.rxView.outputs[a.rxView.outIndex].Name
		}
	}
	a.settings.Version = 16
	path := settingsPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return
	}
	data, err := json.MarshalIndent(a.settings, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0644)
}
