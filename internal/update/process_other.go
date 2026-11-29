//go:build !windows

package update

import "errors"

func ensureServerStopped(string) error { return errors.New("portable updates require Windows") }
