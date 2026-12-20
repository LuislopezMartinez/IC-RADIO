package icomlan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LuislopezMartinez/IC-RADIO/internal/civ"
)

type modulationRequest struct {
	ctx   context.Context
	data  []byte
	reply chan []byte
	write bool
}

func (c *Client) ModulationExchange(ctx context.Context, data []byte) ([]byte, error) {
	if !civ.ModulationCommand(data, false) && !bytes.Equal(data, []byte{0x19, 0}) &&
		!bytes.Equal(data, []byte{0x0f}) && !(len(data) == 2 && data[0] == 0x26 && data[1] <= 1) {
		return nil, errors.New("orden de modulación no disponible")
	}
	return c.settingExchange(ctx, data, len(data) > 4)
}

func (c *Client) BackupExchange(ctx context.Context, data []byte) ([]byte, error) {
	state := c.Snapshot()
	model := byte(0xb6)
	if state.USBBridge {
		model = state.radioModel
	}
	allowed, write := civ.BackupCommand(model, data)
	if !allowed && !bytes.Equal(data, []byte{0x19, 0}) {
		return nil, errors.New("ajuste fuera del catálogo de copias")
	}
	return c.settingExchange(ctx, data, write)
}

func physicalRadioModel(reply []byte) (byte, bool) {
	if len(reply) == 3 && reply[0] == 0x19 && reply[1] == 0 &&
		(reply[2] == 0x94 || reply[2] == 0xb6) {
		return reply[2], true
	}
	return 0, false
}

func (c *Client) settingExchange(ctx context.Context, data []byte, write bool) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	request := modulationRequest{ctx, data, make(chan []byte, 1), write}
	select {
	case c.modulation <- request:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errors.New("enlace Remote-IP cerrado")
	}
	select {
	case reply := <-request.reply:
		return reply, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-c.done:
		return nil, errors.New("enlace Remote-IP cerrado")
	}
}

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
	if !s.Ready || s.USBBridge || !s.ModeKnown || s.Mode > 2 && s.Mode != 5 {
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
