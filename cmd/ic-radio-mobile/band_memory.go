package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type bandSetting struct {
	Frequency int64
	Mode      int
}

type bandBank [2][len(bandPresets)]bandSetting

type bandMemory struct {
	path  string
	banks map[string]*bandBank
	due   time.Time
}

func loadBandMemory(path string) bandMemory {
	m := bandMemory{path: path}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &m.banks) != nil {
			m.banks = nil
		}
	}
	if m.banks == nil {
		m.banks = make(map[string]*bandBank)
	}
	return m
}

func (m *bandMemory) recall(scope string, vfo, band, mode int) bandSetting {
	if bank := m.banks[scope]; bank != nil {
		value := bank[vfo][band]
		if bandIndex(value.Frequency) == band && value.Mode >= 0 && value.Mode < len(modes) {
			return value
		}
	}
	return bandSetting{Frequency: bandPresets[band].hz, Mode: mode}
}

func (m *bandMemory) remember(scope string, vfo int, setting bandSetting) {
	band := bandIndex(setting.Frequency)
	if band < 0 {
		return
	}
	bank := m.banks[scope]
	if bank == nil {
		bank = new(bandBank)
		m.banks[scope] = bank
	}
	if bank[vfo][band] != setting {
		bank[vfo][band] = setting
		m.due = time.Now().Add(400 * time.Millisecond)
	}
}

func (m *bandMemory) save() error {
	if m.due.IsZero() {
		return nil
	}
	data, err := json.Marshal(m.banks)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".bands-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(tmp.Name(), m.path); err != nil {
		return err
	}
	m.due = time.Time{}
	return nil
}
