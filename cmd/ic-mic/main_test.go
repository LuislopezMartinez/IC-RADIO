package main

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	audio "github.com/LuislopezMartinez/IC-DSP/audio-processing-core"
	"github.com/LuislopezMartinez/IC-DSP/audio-processing-core/audioio"
	"github.com/LuislopezMartinez/IC-RADIO/internal/wdsp"
	rl "github.com/gen2brain/raylib-go/raylib"
)

type recordingMonitor struct{ samples []float32 }

func (m *recordingMonitor) Write(samples []float32) {
	m.samples = append(m.samples, samples...)
}

func TestGlobalPresetsPersistInSettingsJSON(t *testing.T) {
	txConfig := audio.DefaultConfig()
	txConfig.Echo = audio.EchoConfig{Enabled: true, DelayMS: 235, Feedback: 31, MixPercent: 17, Tone: audio.EchoBright}
	txConfig.VoiceShiftEnabled, txConfig.VoiceShiftSemitones = true, 2.5
	txConfig.VoiceShiftQuality, txConfig.VoiceShiftAutoGain = audio.VoiceShiftIntense, false
	txConfig.VoiceShiftClarity, txConfig.VoiceShiftVAD, txConfig.VoiceShiftConsonants = 75, true, true
	rxConfig := audio.DefaultConfig()
	rxConfig.Notch.Enabled, rxConfig.Notch.FrequencyHz = true, 2450
	want := globalPreset{Saved: true, Name: "DX SSB", TXConfig: txConfig, TXFilters: true, TXGain: true,
		RXConfig: rxConfig, RXFilters: true, RXGain: true, RXEmphasis: true, RXEmphasisMode: "ssb", RXEmphasisMix: 65,
		TestToneHz: 1200, TXFadeEnabled: true, TXFadeMS: 850}
	original := settings{Version: 12}
	original.GlobalPresets[1] = want

	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	var restored settings
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if got := restored.GlobalPresets[1]; got != want {
		t.Fatalf("preset restaurado = %+v, esperado %+v", got, want)
	}
}

func TestVoiceShiftRaisesPitchWithoutChangingDuration(t *testing.T) {
	processor := audio.NewProcessor(audio.DefaultSampleRate)
	config := audio.DefaultConfig()
	config.LowCutHz, config.HighCutHz = 20, 8000
	config.EQEnabled, config.Compressor.Enabled, config.NoiseEnabled = false, false, false
	config.VoiceShiftEnabled, config.VoiceShiftSemitones = true, 4
	processor.Configure(config)

	const inputFrequency = 200.0
	samples := make([]float32, int(audio.DefaultSampleRate*1.5))
	for i := range samples {
		samples[i] = float32(.25 * math.Sin(2*math.Pi*inputFrequency*float64(i)/audio.DefaultSampleRate))
	}
	for start := 0; start < len(samples); start += 480 {
		end := min(start+480, len(samples))
		processor.Process(samples[start:end])
	}

	measurement := samples[int(audio.DefaultSampleRate*.5):]
	crossings := 0
	for i := 1; i < len(measurement); i++ {
		if measurement[i-1] <= 0 && measurement[i] > 0 {
			crossings++
		}
	}
	measured := float64(crossings) * audio.DefaultSampleRate / float64(len(measurement))
	want := inputFrequency * math.Pow(2, 4.0/12)
	if math.Abs(measured-want) > want*.12 {
		t.Fatalf("frecuencia desplazada = %.1f Hz, esperada aproximadamente %.1f Hz", measured, want)
	}
	if len(samples) != int(audio.DefaultSampleRate*1.5) {
		t.Fatal("el modificador alteró la duración del bloque")
	}
}

func TestVoiceShifterNeverDropsComplexVoiceRoute(t *testing.T) {
	processor := audio.NewProcessor(audio.DefaultSampleRate)
	config := audio.DefaultConfig()
	config.LowCutHz, config.HighCutHz = 20, 10000
	config.EQEnabled, config.Compressor.Enabled = false, false
	config.NoiseEnabled, config.NoiseStrength, config.NoiseSpeed = true, 100, audio.NoiseFast
	config.VoiceShiftEnabled, config.VoiceShiftSemitones = true, .5
	config.VoiceShiftQuality, config.VoiceShiftClarity = audio.VoiceShiftBalanced, 50
	config.VoiceShiftAutoGain, config.VoiceShiftConsonants = true, true
	config.TXPresenceDB, config.OutputGainDB = 6, 12
	processor.Configure(config)

	samples := make([]float32, audio.DefaultSampleRate*3)
	seed := uint32(1)
	for i := range samples {
		t := float64(i) / audio.DefaultSampleRate
		fundamental := 125 + 35*math.Sin(2*math.Pi*.7*t)
		voice := .16*math.Sin(2*math.Pi*fundamental*t) + .08*math.Sin(2*math.Pi*fundamental*2*t) + .04*math.Sin(2*math.Pi*fundamental*3*t)
		seed = seed*1664525 + 1013904223
		if i%12000 < 900 {
			voice += (float64(seed>>8)/float64(1<<24) - .5) * .08
		}
		samples[i] = float32(voice)
	}
	for start := 0; start < len(samples); start += 960 {
		end := min(start+960, len(samples))
		processor.Process(samples[start:end])
	}
	energy := 0.0
	for _, sample := range samples[audio.DefaultSampleRate:] {
		if math.IsNaN(float64(sample)) || math.IsInf(float64(sample), 0) {
			t.Fatal("voice shifter produced a non-finite sample")
		}
		energy += float64(sample * sample)
	}
	if energy < 1 {
		t.Fatalf("voice shifter route lost its audio energy: %g", energy)
	}
}

func TestBindingKeyName(t *testing.T) {
	cases := map[int32]string{
		rl.KeySpace: "SPACE",
		rl.KeyA:     "A",
		rl.KeyNine:  "9",
		rl.KeyF12:   "F12",
	}
	for key, want := range cases {
		if got := bindingKeyName(key); got != want {
			t.Fatalf("bindingKeyName(%d) = %q, want %q", key, got, want)
		}
	}
}

func TestFeedbackRouteDetection(t *testing.T) {
	if got := monitorRouteRisk("Mezcla estéreo (Realtek)", "Altavoces (Realtek)"); got == "" {
		t.Fatal("no se detectó la entrada loopback")
	}
	if got := monitorRouteRisk("Micrófono (USB Audio CODEC)", "Altavoces (USB Audio CODEC)"); got == "" {
		t.Fatal("no se detectó el retorno por el mismo codec de radio")
	}
	if got := monitorRouteRisk("Micrófono (USB MICROPHONE)", "Headphones (Realtek Audio)"); got != "" {
		t.Fatalf("ruta normal marcada como peligrosa: %s", got)
	}
}

func TestTXCalibrationToneProducesAudio(t *testing.T) {
	monitor := &recordingMonitor{}
	processor := &testToneProcessor{base: audio.NewProcessor(audio.DefaultSampleRate), monitor: monitor}
	processor.frequencyHz.Store(1000)
	processor.enabled.Store(true)
	samples := make([]float32, 480)
	processor.Process(samples)
	peak := float64(0)
	for _, sample := range samples {
		peak = math.Max(peak, math.Abs(float64(sample)))
	}
	if peak < .02 {
		t.Fatalf("tono de prueba demasiado bajo: pico %.4f", peak)
	}
	if len(monitor.samples) != len(samples) {
		t.Fatalf("MON recibió %d muestras, se esperaban %d", len(monitor.samples), len(samples))
	}
	for i := range samples {
		if monitor.samples[i] != samples[i] {
			t.Fatalf("MON no recibió la señal TX procesada en la muestra %d", i)
		}
	}
}

func TestSafetyProtectionReducesButNeverMutesTX(t *testing.T) {
	processor := &testToneProcessor{base: audio.NewProcessor(audio.DefaultSampleRate), safetyGain: 1}
	processor.safetyActive.Store(true)
	samples := make([]float32, 480)
	for i := range samples {
		samples[i] = float32(.8 * math.Sin(2*math.Pi*1000*float64(i)/audio.DefaultSampleRate))
	}
	processor.Process(samples)
	energy := 0.0
	for _, sample := range samples {
		energy += float64(sample * sample)
	}
	if energy == 0 {
		t.Fatal("TX safety protection muted the complete audio block")
	}
}

func TestTXFadeStartsSilentAndReachesFullLevel(t *testing.T) {
	processor := &testToneProcessor{base: audio.NewProcessor(audio.DefaultSampleRate)}
	processor.frequencyHz.Store(1000)
	processor.enabled.Store(true)
	processor.startFade(10)
	samples := make([]float32, 960)
	processor.Process(samples)
	firstEnergy, finalEnergy := 0.0, 0.0
	for _, sample := range samples[:120] {
		firstEnergy += float64(sample * sample)
	}
	for _, sample := range samples[840:] {
		finalEnergy += float64(sample * sample)
	}
	if firstEnergy >= finalEnergy*.25 || finalEnergy < 1e-4 {
		t.Fatalf("fade TX inesperado: inicio=%g final=%g", firstEnergy, finalEnergy)
	}
}

func TestEchoToneProfilesAreAudiblySeparated(t *testing.T) {
	rms := func(tone audio.EchoTone) float64 {
		processor := audio.NewProcessor(audio.DefaultSampleRate)
		config := audio.DefaultConfig()
		config.LowCutHz, config.HighCutHz = 20, 10000
		config.EQEnabled = false
		config.Echo = audio.EchoConfig{Enabled: true, DelayMS: 40, MixPercent: 50, Tone: tone}
		processor.Configure(config)
		samples := make([]float32, 4800)
		for i := 0; i < 960; i++ {
			samples[i] = float32(.4 * math.Sin(2*math.Pi*3000*float64(i)/audio.DefaultSampleRate))
		}
		processor.Process(samples)
		var energy float64
		for _, sample := range samples[1920:2880] {
			energy += float64(sample * sample)
		}
		return math.Sqrt(energy / 960)
	}
	dark, neutral, bright := rms(audio.EchoDark), rms(audio.EchoNeutral), rms(audio.EchoBright)
	if !(dark < neutral*.75 && bright > neutral*1.15) {
		t.Fatalf("perfiles de eco poco separados a 3 kHz: oscuro=%.4f neutro=%.4f brillante=%.4f", dark, neutral, bright)
	}
}

func TestEscapeCannotBeBound(t *testing.T) {
	if validBindingKey(rl.KeyEscape) {
		t.Fatal("Escape debe permanecer reservado para RX de emergencia")
	}
	if !validBindingKey(rl.KeySpace) {
		t.Fatal("Espacio debe ser asignable")
	}
}

func TestInitialDeviceScrollStaysInsideList(t *testing.T) {
	if got := initialDeviceScroll(9, 10); got != 2 {
		t.Fatalf("initialDeviceScroll(9, 10) = %d, want 2", got)
	}
	if got := initialDeviceScroll(2, 6); got != 0 {
		t.Fatalf("initialDeviceScroll(2, 6) = %d, want 0", got)
	}
}

func TestDefaultDeviceIndex(t *testing.T) {
	devices := []audioio.Device{{Name: "Altavoces"}, {Name: "Auriculares", IsDefault: true}}
	if got := defaultDeviceIndex(devices); got != 1 {
		t.Fatalf("defaultDeviceIndex() = %d, want 1", got)
	}
}

func TestRadioStateLabels(t *testing.T) {
	cases := map[string]string{
		stateRX:           "RX LISTENING",
		stateTXReady:      "TX READY",
		stateTransmitting: "TRANSMITTING",
		stateError:        "ROUTING ERROR",
	}
	for state, want := range cases {
		a := app{radioState: state}
		if got := a.radioStateLabel(); got != want {
			t.Fatalf("estado %q = %q, want %q", state, got, want)
		}
	}
}

func TestApplyRXEmphasisProfiles(t *testing.T) {
	config := audio.DefaultConfig()
	applyRXEmphasis(&config, true, "ssb", 50)
	if config.Emphasis != audio.EmphasisOff || config.SSBClarityDB != 4.5 {
		t.Fatalf("perfil SSB incorrecto: modo=%v claridad=%.1f", config.Emphasis, config.SSBClarityDB)
	}

	applyRXEmphasis(&config, true, "fm75", 100)
	if config.Emphasis != audio.DeEmphasis || config.EmphasisMicroseconds != 75 || config.SSBClarityDB != 0 {
		t.Fatalf("perfil FM 75 incorrecto: modo=%v tiempo=%d claridad=%.1f", config.Emphasis, config.EmphasisMicroseconds, config.SSBClarityDB)
	}

	applyRXEmphasis(&config, false, "fm75", 100)
	if config.Emphasis != audio.EmphasisOff || config.SSBClarityDB != 0 {
		t.Fatalf("el énfasis desactivado sigue afectando al DSP: %+v", config)
	}
}

func TestViewSnapshotsKeepRXAndTXIndependent(t *testing.T) {
	tx := audio.DefaultConfig()
	tx.OutputGainDB = 6
	rx := audio.DefaultConfig()
	rx.OutputGainDB = -3
	a := app{
		mode:      "tx",
		config:    tx,
		activeTab: 4,
		settings:  settings{FiltersEnabled: true, GainEnabled: true},
		rxView:    viewState{processor: audio.NewProcessor(audio.DefaultSampleRate), config: rx, activeTab: 2},
	}
	a.txView = a.snapshotView()
	a.config.OutputGainDB = 9
	a.storeActiveView()
	if a.txView.config.OutputGainDB != 9 || a.rxView.config.OutputGainDB != -3 {
		t.Fatalf("los perfiles RX/TX se mezclaron: TX %.1f, RX %.1f", a.txView.config.OutputGainDB, a.rxView.config.OutputGainDB)
	}
	if a.txView.activeTab != 4 || a.rxView.activeTab != 2 {
		t.Fatalf("las pestañas no permanecen separadas: TX %d, RX %d", a.txView.activeTab, a.rxView.activeTab)
	}
}

func TestSwitchModeOnlyChangesEditor(t *testing.T) {
	txProcessor := audio.NewProcessor(audio.DefaultSampleRate)
	rxProcessor := audio.NewProcessor(audio.DefaultSampleRate)
	tone := &testToneProcessor{}
	tone.enabled.Store(true)
	a := app{
		mode:      "tx",
		processor: txProcessor,
		config:    audio.DefaultConfig(),
		settings:  settings{FiltersEnabled: true, GainEnabled: true},
		txSignal:  tone,
		rxView: viewState{
			processor:      rxProcessor,
			config:         audio.DefaultConfig(),
			filtersEnabled: true,
			gainEnabled:    true,
		},
	}
	a.txView = a.snapshotView()

	a.switchMode("rx")

	if a.mode != "rx" || a.processor != rxProcessor {
		t.Fatalf("switchMode no seleccionó el editor RX")
	}
	if !tone.enabled.Load() {
		t.Fatal("cambiar de editor modificó el estado del audio TX")
	}
	if a.message != "RX controls" {
		t.Fatalf("mensaje inesperado: %q", a.message)
	}
}

func TestRXAndTXEditorsUseDifferentAccentFamilies(t *testing.T) {
	selectEditorColors("rx")
	rxAccent, rxOutline := editorColor.accent, editorColor.outline
	selectEditorColors("tx")
	txAccent, txOutline := editorColor.accent, editorColor.outline

	if rxAccent == txAccent || rxOutline == txOutline {
		t.Fatal("los editores RX y TX comparten la misma identidad cromática")
	}
	if rxAccent.G <= rxAccent.R || rxAccent.G <= rxAccent.B {
		t.Fatalf("el acento RX no pertenece a la familia verde: %+v", rxAccent)
	}
	if txAccent.R <= txAccent.G || txAccent.R <= txAccent.B || txAccent.G > txAccent.R/2 {
		t.Fatalf("el acento TX no pertenece a la familia roja: %+v", txAccent)
	}
}

func TestRXNoiseBypassPreservesWDSPSettings(t *testing.T) {
	a := app{settings: settings{RXWDSP: wdsp.Config{
		Enabled: true, Engine: wdsp.EngineWDSP, Algorithm: wdsp.AlgorithmNNR,
		Model: wdsp.ModelPremium, Reduction: 65, SignalProtection: 30,
		AutoNotch: true, NoiseBlanker: true,
	}}}
	a.toggleRXNoiseBypass()
	got := a.settings.RXWDSP
	if got.Enabled {
		t.Fatal("BYPASS no desactivó WDSP")
	}
	if got.Algorithm != wdsp.AlgorithmNNR || got.Model != wdsp.ModelPremium || got.Reduction != 65 || got.SignalProtection != 30 || !got.AutoNotch || !got.NoiseBlanker {
		t.Fatalf("BYPASS alteró los ajustes WDSP: %+v", got)
	}
	a.toggleRXNoiseBypass()
	if !a.settings.RXWDSP.Enabled {
		t.Fatal("BYPASS no restauró WDSP")
	}
}

func TestRXNoiseBypassAlsoControlsClassicReducer(t *testing.T) {
	a := app{
		config:   audio.Config{NoiseEnabled: true},
		settings: settings{RXWDSP: wdsp.Config{Enabled: true, Engine: wdsp.EngineClassic}},
	}
	a.toggleRXNoiseBypass()
	if a.config.NoiseEnabled {
		t.Fatal("BYPASS dejó activo el reductor clásico")
	}
}

func TestMeterGradientCoversFullSignalRange(t *testing.T) {
	low := meterGradient(0)
	middle := meterGradient(.56)
	high := meterGradient(1)
	if low.B <= low.R || low.G <= low.R {
		t.Fatalf("el inicio del medidor no es cian: %+v", low)
	}
	if middle.G <= middle.R || middle.G <= middle.B {
		t.Fatalf("el centro del medidor no es verde: %+v", middle)
	}
	if high.R <= high.G || high.R <= high.B {
		t.Fatalf("el final del medidor no es rojo: %+v", high)
	}
}

func TestSpectrumLogarithmicScaleRoundTrip(t *testing.T) {
	graph := rl.NewRectangle(98, 195, 1454, 148)
	for _, frequency := range []float64{100, 500, 1000, 2500, 4000, 10000} {
		x := spectrumFrequencyX(graph, frequency)
		got := spectrumXFrequency(graph, x)
		if math.Abs(got-frequency) > frequency*.0001 {
			t.Fatalf("conversión logarítmica de %.0f Hz devolvió %.3f Hz", frequency, got)
		}
	}
	position2500 := spectrumFrequencyPosition(2500)
	if position2500 < .69 || position2500 > .71 {
		t.Fatalf("2500 Hz debería ocupar la zona ampliada de voz, posición=%.3f", position2500)
	}
	if got := spectrumXFrequency(graph, graph.X); got != spectrumMinHz {
		t.Fatalf("el espectro empieza en %.0f Hz, want %.0f Hz", got, spectrumMinHz)
	}
}

func TestSpectrumLevelInterpolationUsesLinearFFTSource(t *testing.T) {
	levels := []float32{-80, -60, -40, -20, 0}
	if got := spectrumLevelAt(levels, 2500); math.Abs(float64(got-(-60))) > .001 {
		t.Fatalf("nivel interpolado a 2500 Hz = %.2f, want -60", got)
	}
}

func TestSpectrumDBScaleUsesVisibleSixtyDBRange(t *testing.T) {
	if got := spectrumDBY(200, 120, 0); got != 80 {
		t.Fatalf("0 dB se dibuja en %.1f, want 80", got)
	}
	if got := spectrumDBY(200, 120, -60); got != 200 {
		t.Fatalf("-60 dB se dibuja en %.1f, want 200", got)
	}
}

func TestSpectrumSegmentColorsCommunicateLevel(t *testing.T) {
	quiet := spectrumSegmentColor(-50)
	nominal := spectrumSegmentColor(-35)
	strong := spectrumSegmentColor(-20)
	peak := spectrumSegmentColor(-5)
	if quiet.G <= quiet.R || nominal.G <= quiet.G || strong.R <= strong.G || peak.R <= peak.G {
		t.Fatalf("gradiente inesperado: quiet=%+v nominal=%+v strong=%+v peak=%+v", quiet, nominal, strong, peak)
	}
}

func TestHighCutUsesButterworthCutoffLevel(t *testing.T) {
	config := audio.DefaultConfig()
	config.LowCutHz, config.HighCutHz = 20, 10000
	config.EQEnabled = false
	got := audio.ResponseDB(config, audio.DefaultSampleRate, 10000)
	if got < -3.3 || got > -2.7 {
		t.Fatalf("respuesta en el corte superior = %.2f dB, want aproximadamente -3 dB", got)
	}
}

func TestTXPresenceRaisesHighBandBroadly(t *testing.T) {
	config := audio.DefaultConfig()
	config.LowCutHz, config.HighCutHz = 20, 10000
	config.EQEnabled = false
	without := audio.ResponseDB(config, audio.DefaultSampleRate, 5000)
	config.TXPresenceDB = 9
	with := audio.ResponseDB(config, audio.DefaultSampleRate, 5000)
	if with-without < 6 {
		t.Fatalf("presencia TX solo elevó 5 kHz en %.2f dB", with-without)
	}
}

func TestEqualizerBandsUseFullLogarithmicRange(t *testing.T) {
	graph := eqGraphRectangle()
	previous := float32(-1)
	for band, frequency := range audio.EQFrequencies {
		x := eqBandX(graph, band)
		want := graph.X + logarithmicFrequencyPosition(frequency, 100, 10000)*graph.Width
		if math.Abs(float64(x-want)) > .001 {
			t.Fatalf("banda %d (%.0f Hz) no coincide con la escala EQ: %.3f != %.3f", band, frequency, x, want)
		}
		if x <= previous {
			t.Fatalf("las bandas no avanzan de forma creciente: banda %d en %.3f", band, x)
		}
		previous = x
	}
	if audio.EQBandCount != 11 || audio.EQFrequencies[9] != 8000 || audio.EQFrequencies[10] != 10000 {
		t.Fatalf("faltan las bandas altas del ecualizador: %v", audio.EQFrequencies)
	}
}

func TestTXEchoProducesDelayedSignal(t *testing.T) {
	energyAfterDelay := func(enabled bool) float64 {
		processor := audio.NewProcessor(audio.DefaultSampleRate)
		config := audio.DefaultConfig()
		config.LowCutHz, config.HighCutHz = 20, 10000
		config.EQEnabled, config.NoiseEnabled, config.Compressor.Enabled = false, false, false
		config.Echo = audio.EchoConfig{Enabled: enabled, DelayMS: 40, Feedback: 0, MixPercent: 50, Tone: audio.EchoNeutral}
		processor.Configure(config)
		samples := make([]float32, 4000)
		samples[0] = 1
		processor.Process(samples)
		energy := 0.0
		for _, sample := range samples[1850:2100] {
			energy += float64(sample * sample)
		}
		return energy
	}
	withoutEcho, withEcho := energyAfterDelay(false), energyAfterDelay(true)
	if withEcho < withoutEcho*10 || withEcho < 1e-5 {
		t.Fatalf("el eco no produjo una repetición clara: sin=%g con=%g", withoutEcho, withEcho)
	}
}

func TestSignalNoteUsesEqualTemperedPitch(t *testing.T) {
	if got := midiFrequency(69); math.Abs(got-440) > .001 {
		t.Fatalf("A4 = %.3f Hz, want 440 Hz", got)
	}
	if got := noteLabel(60); got != "DO4" {
		t.Fatalf("middle C label = %q, want DO4", got)
	}
}

func TestSignalSequencerReplacesMicUntilSequenceEnds(t *testing.T) {
	sequencer := newSignalSequencer()
	if !sequencer.Start([]signalBlock{{Type: signalTone, Note: 69, DurationMS: 10}}) {
		t.Fatal("sequence did not start")
	}
	samples := make([]float32, 960)
	for i := range samples {
		samples[i] = .75
	}
	if !sequencer.Render(samples) {
		t.Fatal("active sequence did not replace microphone samples")
	}
	if math.Abs(float64(samples[20]-.75)) < .1 {
		t.Fatal("microphone leaked through the signaling tone")
	}
	if samples[700] != .75 {
		t.Fatalf("microphone did not return after sequence: %.3f", samples[700])
	}
}

func TestMorseCallsignExpandsIntoToneAndSilence(t *testing.T) {
	segments := expandSignalBlocks([]signalBlock{{Type: signalMorse, Note: 69, Callsign: "EA3", WPM: 18}})
	tones, pauses := 0, 0
	for _, segment := range segments {
		if segment.tone {
			tones++
		} else {
			pauses++
		}
	}
	if tones < 8 || pauses < 7 {
		t.Fatalf("EA3 Morse expansion too short: %d tones, %d pauses", tones, pauses)
	}
}

func TestLocalEndSignalSkipsEmptyMorse(t *testing.T) {
	a := app{signalSequencer: newSignalSequencer()}
	a.settings.Signaling.EndEnabled = true
	a.settings.Signaling.End = []signalBlock{{Type: signalMorse, Callsign: ""}}
	if a.startLocalEndSignal() || a.signalEnding || !a.signalEndDeadline.IsZero() {
		t.Fatal("an empty Morse block deferred PTT release")
	}
}

func TestLocalMorseEndSignalCompletesOnFinalSample(t *testing.T) {
	a := app{signalSequencer: newSignalSequencer()}
	a.settings.Signaling.EndEnabled = true
	a.settings.Signaling.End = []signalBlock{{Type: signalMorse, Callsign: "E", WPM: 20}}
	if !a.startLocalEndSignal() {
		t.Fatal("Morse end sequence did not start")
	}
	// One dot at 20 WPM lasts 60 ms, followed by 100 ms of silence.
	a.signalSequencer.Render(make([]float32, audio.DefaultSampleRate*160/1000))
	a.updateSignalCompletion(time.Now())
	if a.signalEnding || !a.signalEndDeadline.IsZero() || a.signalSequencer.Active() {
		t.Fatal("Morse end sequence still pending after the final sample")
	}
}

func TestLocalMorseEndSignalExpiresWithoutAudio(t *testing.T) {
	a := app{signalSequencer: newSignalSequencer()}
	a.settings.Signaling.EndEnabled = true
	a.settings.Signaling.End = []signalBlock{{Type: signalMorse, Callsign: "EA3", WPM: 18}}
	if !a.startLocalEndSignal() {
		t.Fatal("Morse end sequence did not start")
	}
	deadline := a.signalEndDeadline
	a.updateSignalCompletion(deadline.Add(-time.Millisecond))
	if !a.signalEnding || !a.signalSequencer.Active() {
		t.Fatal("Morse end sequence stopped before its deadline")
	}
	a.updateSignalCompletion(deadline)
	if a.signalEnding || a.signalSequencer.Active() || !a.signalEndDeadline.IsZero() {
		t.Fatal("waiting for audio continued after the deadline")
	}
}

func TestSignalWaveformsProduceDifferentShapes(t *testing.T) {
	render := func(style string) []float32 {
		sequencer := newSignalSequencer()
		sequencer.Start([]signalBlock{{Type: signalTone, Note: 69, DurationMS: 20, Style: style}})
		samples := make([]float32, 240)
		sequencer.Render(samples)
		return samples
	}
	sine, square, triangle := render("sine"), render("square"), render("triangle")
	if sine[10] == square[10] || sine[10] == triangle[10] || square[10] == triangle[10] {
		t.Fatalf("waveforms are not distinct: sine=%f square=%f triangle=%f", sine[10], square[10], triangle[10])
	}
}

func TestPianoPreviewKeepsSelectedWaveform(t *testing.T) {
	for _, style := range []string{"sine", "square", "triangle"} {
		preview := pianoPreviewBlock(signalBlock{Type: signalTone, Note: 64, Style: style})
		if preview.Style != style || preview.Note != 64 || preview.Type != signalTone {
			t.Fatalf("piano preview lost block settings: got %+v", preview)
		}
	}
}

func TestSignalToneEnvelopePreventsEdgeClicks(t *testing.T) {
	for _, style := range []string{"sine", "square", "triangle"} {
		sequencer := newSignalSequencer()
		sequencer.Start([]signalBlock{{Type: signalTone, Note: 69, DurationMS: 20, Style: style}})
		samples := make([]float32, 960)
		sequencer.Render(samples)
		if math.Abs(float64(samples[0])) > .001 || math.Abs(float64(samples[959])) > .001 {
			t.Fatalf("%s waveform has abrupt edges: first=%f last=%f", style, samples[0], samples[959])
		}
	}
}

func TestNewSignalBlockIsInsertedAfterSelectionOrAtEnd(t *testing.T) {
	blocks := []signalBlock{{Type: signalTone, Note: 60}, {Type: signalTone, Note: 64}, {Type: signalTone, Note: 67}}
	inserted, selected := insertSignalBlock(append([]signalBlock(nil), blocks...), signalBlock{Type: signalPause}, 0)
	if selected != 1 || inserted[1].Type != signalPause || inserted[2].Note != 64 {
		t.Fatalf("block was not inserted after selection: selected=%d blocks=%+v", selected, inserted)
	}
	appended, selected := insertSignalBlock(append([]signalBlock(nil), blocks...), signalBlock{Type: signalMorse}, -1)
	if selected != 3 || appended[3].Type != signalMorse {
		t.Fatalf("block was not appended without selection: selected=%d blocks=%+v", selected, appended)
	}
}
