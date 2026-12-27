//go:build !cgo

package audioio

import "sync"

// Engine keeps the UI usable in builds where CGO/miniaudio is unavailable.
type Engine struct {
	mu     sync.RWMutex
	status Status
}

func New(Processor) (*Engine, error) {
	e := &Engine{}
	e.status = Status{SampleRate: 48000, BufferFrames: 480, InputDBFS: -80, OutputDBFS: -80, InputRMSDBFS: -80, OutputRMSDBFS: -80, Error: "Audio unavailable: build with CGO_ENABLED=1 and a C compiler"}
	return e, nil
}
func (e *Engine) Close()                                   {}
func (e *Engine) Inputs() []Device                         { return []Device{{Name: "Audio unavailable", IsDefault: true}} }
func (e *Engine) Outputs() []Device                        { return []Device{{Name: "Audio unavailable", IsDefault: true}} }
func (e *Engine) Refresh() error                           { return nil }
func (e *Engine) RefreshDeviceList() error                 { return nil }
func (e *Engine) Start(int, int) error                     { return nil }
func (e *Engine) StartCapture(int) error                   { return nil }
func (e *Engine) StartPlayback(int, func([]float32)) error { return nil }
func (e *Engine) Stop()                                    {}
func (e *Engine) Status() Status                           { e.mu.RLock(); defer e.mu.RUnlock(); return e.status }
