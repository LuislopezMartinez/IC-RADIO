//go:build !windows

package main

import "errors"

type rawUSBInput struct {
	devices         map[uintptr]usbInterface
	events          []usbInputEvent
	dirty           bool
	volumeHookError error
}

func (*rawUSBInput) open() error {
	return errors.New("requiere Windows")
}

func (*rawUSBInput) close() {}

func (*rawUSBInput) canBlockVolume() bool { return false }

func (*rawUSBInput) setVolumeBlock(bool) {}

func (*rawUSBInput) refresh() error { return nil }

func (*rawUSBInput) watch(map[string]bool) error { return nil }

func (*rawUSBInput) boundKeyDown([3]usbEvent) bool { return false }
