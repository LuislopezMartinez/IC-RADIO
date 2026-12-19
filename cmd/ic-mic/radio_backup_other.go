//go:build !windows

package main

import "fmt"

func chooseRadioBackup(bool) (string, error) {
	return "", fmt.Errorf("el selector de copias está disponible en Windows")
}
