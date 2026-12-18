package audioopus

import (
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type opusLibrary struct {
	encCreate, encDestroy, encode, encCtl *windows.LazyProc
	decCreate, decDestroy, decode, decCtl *windows.LazyProc
}

var loadLibrary = sync.OnceValue(func() *opusLibrary {
	path := os.Getenv("IC_RADIO_OPUS_RUNTIME")
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil
		}
		path = filepath.Join(filepath.Dir(exe), "runtime", "libopus.dll")
	}
	if !filepath.IsAbs(path) {
		return nil
	}
	dll := windows.NewLazyDLL(path)
	procs := make([]*windows.LazyProc, 0, 8)
	for _, name := range []string{"opus_encoder_create", "opus_encoder_destroy", "opus_encode", "opus_encoder_ctl",
		"opus_decoder_create", "opus_decoder_destroy", "opus_decode", "opus_decoder_ctl"} {
		p := dll.NewProc(name)
		if p.Find() != nil {
			return nil
		}
		procs = append(procs, p)
	}
	return &opusLibrary{procs[0], procs[1], procs[2], procs[3], procs[4], procs[5], procs[6], procs[7]}
})

type windowsBackend struct {
	lib              *opusLibrary
	encoder, decoder uintptr
}

func newBackend() (backend, error) {
	lib := loadLibrary()
	if lib == nil {
		return nil, errUnavailable
	}
	var code int32
	enc, _, _ := lib.encCreate.Call(Rate, 1, 2049, uintptr(unsafe.Pointer(&code)))
	if enc == 0 || code != 0 {
		return nil, errUnavailable
	}
	dec, _, _ := lib.decCreate.Call(Rate, 1, uintptr(unsafe.Pointer(&code)))
	if dec == 0 || code != 0 {
		lib.encDestroy.Call(enc)
		return nil, errUnavailable
	}
	b := &windowsBackend{lib, enc, dec}
	result, _, _ := lib.encCtl.Call(enc, 4002, 24000)
	if int32(result) != 0 {
		b.close()
		return nil, errUnavailable
	}
	return b, nil
}

func (b *windowsBackend) encode(pcm []int16, out []byte) int {
	n, _, _ := b.lib.encode.Call(b.encoder, uintptr(unsafe.Pointer(&pcm[0])), uintptr(len(pcm)),
		uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)))
	return int(int32(n))
}

func (b *windowsBackend) decode(packet []byte, out []int16) int {
	n, _, _ := b.lib.decode.Call(b.decoder, uintptr(unsafe.Pointer(&packet[0])), uintptr(len(packet)),
		uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0)
	return int(int32(n))
}

func (b *windowsBackend) resetEncoder() { b.lib.encCtl.Call(b.encoder, 4028) }
func (b *windowsBackend) resetDecoder() { b.lib.decCtl.Call(b.decoder, 4028) }
func (b *windowsBackend) close() {
	b.lib.encDestroy.Call(b.encoder)
	b.lib.decDestroy.Call(b.decoder)
}
