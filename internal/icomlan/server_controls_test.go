package icomlan

import (
	"testing"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

func TestUSBBridgeRoutesConsoleControls(t *testing.T) {
	var sent []byte
	controls := civ.NewNetworkControls(0x94, func(cmd []byte) bool {
		sent = append(sent[:0], cmd...)
		return true
	})
	now := time.Now()
	controls.Reply([]byte{0x26, 0, 1, 0, 1}, now)
	controls.Reply([]byte{0x1a, 3, 0x20}, now)
	check := func(label string, command func() bool) {
		t.Helper()
		if accepted := command(); !accepted || !bridgeSupported(0x94, sent) {
			t.Errorf("%s: accepted=%v command=% x", label, accepted, sent)
		}
	}
	check("frequency", func() bool { return controls.Tune(7100000) })
	check("mode", func() bool { return controls.SetMode(1) })
	check("VFO", func() bool { return controls.SelectVFO(1) })
	check("VFO equalize", controls.EqualizeVFO)
	check("other VFO", func() bool { return controls.TuneOtherVFO(7200000) })
	check("band register", func() bool { return controls.ReadBandMemory(3, 2) })
	check("band mode", func() bool { return controls.RestoreBandMode(civ.BandMemory{Mode: 1, Filter: 1}) })
	check("split", func() bool { return controls.SetSplit(true) })
	check("RIT", func() bool { return controls.SetIncrementalTuning(false, true) })
	check("delta TX", func() bool { return controls.SetIncrementalTuning(true, true) })
	check("offset", func() bool { return controls.SetTuningOffset(-300) })
	check("filter slot", func() bool { return controls.SetFilterSlot(3) })
	check("filter width", func() bool { return controls.SetFilterWidth(1800) })
	check("scope mode", func() bool { return controls.SetScopeMode(1) })
	check("scope span", func() bool { return controls.SetSpan(50000) })
	check("power", func() bool { return controls.SetPower(77) })
	check("tuner", func() bool { return controls.SetTuner(2) })
	for _, control := range []struct {
		id    civ.RXControl
		value byte
	}{
		{civ.Preamp, 1}, {civ.Attenuator, 0x20}, {civ.AutoNotch, 1}, {civ.NoiseBlanker, 1},
		{civ.NoiseReduction, 1}, {civ.RFGain, 128}, {civ.AFGain, 128}, {civ.Squelch, 128}, {civ.AGC, 2},
		{civ.NoiseReductionLevel, 102},
	} {
		check("RX control", func() bool { return controls.SetRXControl(control.id, control.value) })
	}
	controls.Reply([]byte{0x14, 0x06, 0x01, 0x02}, now)
	if level := controls.Snapshot().RX[civ.NoiseReductionLevel]; level.Value != 102 || level.At != now {
		t.Fatalf("NR level readback = %+v", level)
	}
	if !bridgeSupported(0x94, []byte{0x14, 0x06}) {
		t.Fatal("bridge rejected an NR level read")
	}
}
