package icomlan

import (
	"strings"
	"testing"
)

func TestModulationWarningFollowsVoiceModeAndRadioReadback(t *testing.T) {
	s := State{Ready: true, ModeKnown: true, Mode: 1}
	s.modulation.receive([]byte{0x1a, 5, 0, 0x84, 5})
	s.modulation.receive([]byte{0x1a, 5, 0, 0x85, 1})
	s.modulation.receive([]byte{0x1a, 5, 0, 0x83, 0, 0})
	if warning := s.ModulationWarning(); !strings.Contains(warning, "0 %") {
		t.Fatalf("zero LAN gain: %q", warning)
	}
	s.DataMode = true
	if warning := s.ModulationWarning(); !strings.Contains(warning, "DATA MOD usa USB") {
		t.Fatalf("unexpected DATA route: %q", warning)
	}
	s.Mode = 3
	if warning := s.ModulationWarning(); warning != "" {
		t.Fatalf("unexpected voice warning in CW: %q", warning)
	}
}
