package icomlan

import "fmt"

type modulationSettings struct {
	source      [2]byte
	sourceKnown [2]bool
	level       int
	levelKnown  bool
}

func (m *modulationSettings) receive(data []byte) {
	if len(data) < 5 || data[0] != 0x1a || data[1] != 5 || data[2] != 0 {
		return
	}
	switch data[3] {
	case 0x83:
		if len(data) == 6 && data[4] <= 2 && data[5]>>4 <= 9 && data[5]&15 <= 9 {
			level := int(data[4])*100 + int(data[5]>>4)*10 + int(data[5]&15)
			if level <= 255 {
				m.level, m.levelKnown = level, true
			}
		}
	case 0x84, 0x85:
		if len(data) == 5 && data[4] <= 5 {
			index := data[3] - 0x84
			m.source[index], m.sourceKnown[index] = data[4], true
		}
	}
}

// ModulationWarning describes the actual input read from the MK2 for voice modes.
func (s State) ModulationWarning() string {
	if !s.Ready || !s.ModeKnown || s.Mode > 2 && s.Mode != 5 {
		return ""
	}
	index, setting := 0, "DATA OFF MOD"
	if s.DataMode {
		index, setting = 1, "DATA MOD"
	}
	m := s.modulation
	if !m.sourceKnown[index] {
		return ""
	}
	source := m.source[index]
	if source != 5 {
		names := [...]string{"MIC", "USB", "ACC", "MIC + USB", "MIC + ACC"}
		return fmt.Sprintf("MK2: %s usa %s. Selecciona LAN para modular por Ethernet.", setting, names[source])
	}
	if m.levelKnown && m.level == 0 {
		return "MK2: LAN MOD Level está al 0 %."
	}
	return ""
}
