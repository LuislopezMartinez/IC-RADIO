package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"strings"
	"time"
)

const liebeWHMediaInterface = "VID_1189&PID_8890&MI_04"
const winUSBDialPath = "WinUSB:" + liebeWHMediaInterface

type winUSBDialSession struct {
	cancel context.CancelFunc
	done   chan struct{}
	status chan winUSBDialStatus
	events chan usbInputEvent
}

type winUSBDialStatus struct {
	connected bool
	message   string
}

func startWinUSBDial() *winUSBDialSession {
	ctx, cancel := context.WithCancel(context.Background())
	session := &winUSBDialSession{cancel, make(chan struct{}), make(chan winUSBDialStatus, 1), make(chan usbInputEvent, 64)}
	go func() {
		defer close(session.done)
		for ctx.Err() == nil {
			err := readWinUSBDial(ctx, session)
			if ctx.Err() != nil {
				return
			}
			session.setStatus(winUSBDialStatus{message: err.Error()})
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}()
	return session
}

func (s *winUSBDialSession) setStatus(status winUSBDialStatus) {
	select {
	case <-s.status:
	default:
	}
	s.status <- status
}

func (d *usbDial) stopWinUSB() {
	if d.winUSB != nil && !d.winUSBStopping {
		d.winUSB.cancel()
		d.winUSBStopping = true
		d.winUSBStatus = winUSBDialStatus{}
	}
}

func (d *usbDial) pollWinUSB(enabled bool) {
	if !enabled {
		d.stopWinUSB()
	}
	if d.winUSBStopping {
		select {
		case <-d.winUSB.done:
			d.winUSB, d.winUSBStopping = nil, false
		default:
			return
		}
	}
	if !enabled {
		return
	}
	if d.winUSB == nil {
		d.winUSB = startWinUSBDial()
	}
	select {
	case d.winUSBStatus = <-d.winUSB.status:
	default:
	}
	for range len(d.winUSB.events) {
		d.events = append(d.events, <-d.winUSB.events)
	}
}

// The LiebeWH sends an unnumbered four-byte consumer report. HidUsb prefixes
// a zero report ID in Raw Input. Keep the same event codes across transports.
func winUSBReport(report []byte) string {
	if len(report) != 4 || bytes.Equal(report, []byte{0, 0, 0, 0}) {
		return ""
	}
	return "HID 00" + strings.ToUpper(hex.EncodeToString(report))
}
