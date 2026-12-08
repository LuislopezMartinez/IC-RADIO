//go:build !windows

package main

import (
	"context"
	"errors"
)

func readWinUSBDial(context.Context, *winUSBDialSession) error {
	return errors.New("WinUSB requiere Windows")
}
