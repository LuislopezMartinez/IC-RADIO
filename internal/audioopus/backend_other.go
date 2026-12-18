//go:build !windows

package audioopus

func newBackend() (backend, error) { return nil, errUnavailable }
