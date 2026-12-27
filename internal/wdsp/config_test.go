package wdsp

import "testing"

func TestConfigNormalization(t *testing.T) {
	config := (Config{Engine: "unknown", Algorithm: "unknown", Model: "unknown", Reduction: 120, SignalProtection: -5}).Normalized()
	if config.Engine != EngineClassic || config.Algorithm != AlgorithmNNR || config.Model != ModelStandard {
		t.Fatalf("unexpected normalized choices: %+v", config)
	}
	if config.Reduction != 100 || config.SignalProtection != 0 {
		t.Fatalf("unexpected normalized levels: %+v", config)
	}
}

type countingProcessor struct{ calls int }

func (p *countingProcessor) Process([]float32) { p.calls++ }

func TestChainAlwaysRunsDownstream(t *testing.T) {
	downstream := &countingProcessor{}
	chain := NewChain(downstream)
	defer chain.Close()
	chain.Configure(Config{Enabled: true, Engine: EngineWDSP, Algorithm: AlgorithmNNR})
	chain.Process(make([]float32, 32))
	if downstream.calls != 1 {
		t.Fatalf("downstream calls = %d, want 1", downstream.calls)
	}
}

type classicNoiseProbe struct {
	countingProcessor
	enabled  bool
	strength float64
}

func (p *classicNoiseProbe) ProcessWithNoiseReduction(_ []float32, enabled bool, strength float64) {
	p.enabled, p.strength = enabled, strength
}

func TestChainControlsClassicReductionAndFallsBackWithoutWDSP(t *testing.T) {
	probe := &classicNoiseProbe{}
	chain := &Chain{downstream: probe}
	for _, test := range []struct {
		engine   string
		enabled  bool
		strength float64
		want     bool
	}{
		{EngineClassic, true, 80, true},
		{EngineWDSP, true, 65, true},
		{EngineWDSP, false, 65, false},
		{EngineClassic, true, 0, false},
	} {
		chain.Configure(Config{Engine: test.engine, Enabled: test.enabled, Reduction: test.strength})
		chain.Process([]float32{.1})
		if probe.enabled != test.want || probe.strength != test.strength || probe.calls != 0 {
			t.Fatalf("classic route for %+v: enabled=%v strength=%v", test, probe.enabled, probe.strength)
		}
	}
}
