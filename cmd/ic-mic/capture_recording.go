package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/LuislopezMartinez/IC-RADIO/internal/rfband"
)

const captureRate = 48000

type captureSink interface {
	write([]byte) error
	close() error
}

type captureBlock struct {
	at  time.Time
	tx  bool
	pcm []byte
}

type captureResult struct {
	path string
	err  error
}

type captureSession struct {
	mu      sync.Mutex
	start   time.Time
	end     time.Time
	blocks  chan captureBlock
	done    chan captureResult
	dropped bool
}

type captureRecorder struct {
	active atomic.Pointer[captureSession]
}

func captureDirectory() string {
	return filepath.Join(filepath.Dir(settingsPath()), "Capturas")
}

func captureBand(frequency int64) string {
	switch rfband.CodeAt(frequency) {
	case 0x01:
		return "160m"
	case 0x02:
		return "80m"
	case 0x03:
		return "40m"
	case 0x04:
		return "30m"
	case 0x05:
		return "20m"
	case 0x06:
		return "17m"
	case 0x07:
		return "15m"
	case 0x08:
		return "12m"
	case 0x09:
		return "10m"
	case 0x10:
		return "6m"
	}
	if frequency >= 5250000 && frequency < 5500000 {
		return "60m"
	}
	return "sin-banda"
}

func (r *captureRecorder) start(directory, extension string, frequency int64) (*captureSession, error) {
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(directory, ".captura-*.tmp")
	if err != nil {
		return nil, err
	}
	path := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	s := &captureSession{blocks: make(chan captureBlock, 128), done: make(chan captureResult, 1)}
	ready := make(chan error, 1)
	go s.record(path, extension, captureBand(frequency), ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	r.active.Store(s)
	return s, nil
}

func (r *captureRecorder) add(samples []float32, tx bool) {
	s := r.active.Load()
	if s == nil || len(samples) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.end.IsZero() {
		return
	}
	if len(s.blocks) == cap(s.blocks) {
		s.dropped = true
		return
	}
	pcm := make([]byte, len(samples)*2)
	for i, value := range samples {
		if math.IsNaN(float64(value)) {
			value = 0
		}
		binary.LittleEndian.PutUint16(pcm[2*i:], uint16(int16(max(-1, min(1, value))*32767)))
	}
	s.blocks <- captureBlock{at: time.Now(), tx: tx, pcm: pcm}
}

func (r *captureRecorder) stop() {
	if s := r.active.Swap(nil); s != nil {
		s.mu.Lock()
		s.end = time.Now()
		close(s.blocks)
		s.mu.Unlock()
	}
}

func (s *captureSession) record(path, extension, band string, ready chan<- error) {
	open := openWAVCapture
	if extension == ".mp3" {
		open = openMP3Capture
	}
	sink, err := open(path)
	if err != nil {
		_ = os.Remove(path)
		ready <- err
		return
	}
	s.start = time.Now()
	ready <- nil
	timeline := captureTimeline{sink: sink, start: s.start}
	for block := range s.blocks {
		if err == nil {
			err = timeline.append(block)
		}
	}
	if err == nil {
		err = timeline.silenceTo(max(1152, captureFrames(s.end.Sub(s.start))))
	}
	err = errors.Join(err, sink.close())
	if s.dropped {
		err = errors.Join(err, errors.New("se perdieron bloques de audio durante la grabación"))
	}
	name, moveErr := saveCaptureDefault(path, extension, band, s.start)
	if moveErr != nil {
		name = path
	}
	s.done <- captureResult{path: name, err: errors.Join(err, moveErr)}
}

type captureTimeline struct {
	sink   captureSink
	start  time.Time
	last   time.Time
	frames int64
	tx     bool
}

func captureFrames(d time.Duration) int64 {
	return int64(d/time.Microsecond) * captureRate / 1_000_000
}

func (t *captureTimeline) append(block captureBlock) error {
	frames := int64(len(block.pcm) / 2)
	// Continue through normal device/network jitter. Use the monotonic clock
	// to restore real pauses at direction changes or after a stream interruption.
	position := captureFrames(block.at.Sub(t.start)) - frames
	if t.last.IsZero() || block.tx != t.tx || position-t.frames > captureRate/10 {
		if err := t.silenceTo(position); err != nil {
			return err
		}
	}
	t.last, t.tx = block.at, block.tx
	return t.write(block.pcm)
}

func (t *captureTimeline) silenceTo(position int64) error {
	if position <= t.frames {
		return nil
	}
	var zero [captureRate / 5 * 2]byte
	for t.frames < position {
		if err := t.write(zero[:min(int64(len(zero)), (position-t.frames)*2)]); err != nil {
			return err
		}
	}
	return nil
}

func (t *captureTimeline) write(pcm []byte) error {
	if err := t.sink.write(pcm); err != nil {
		return err
	}
	t.frames += int64(len(pcm) / 2)
	return nil
}

func saveCaptureDefault(path, extension, band string, started time.Time) (string, error) {
	prefix := "qso_" + band + "_" + started.Format("2006-01-02_150405")
	for counter := 1; counter <= 999; counter++ {
		target := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s_%03d%s", prefix, counter, extension))
		err := moveCapture(path, target)
		if !errors.Is(err, os.ErrExist) {
			return target, err
		}
	}
	return "", errors.New("se agotó el contador de nombres para esta grabación")
}

func captureFilename(text, extension string) (string, error) {
	name := strings.TrimSpace(text)
	if suffix := filepath.Ext(name); strings.EqualFold(suffix, ".wav") || strings.EqualFold(suffix, ".mp3") {
		name = strings.TrimSuffix(name, suffix)
	}
	if name == "" || name == "." || name == ".." || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") ||
		strings.ContainsAny(name, `<>:"/\|?*`) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", errors.New("Escribe un nombre de archivo válido")
	}
	full := name + extension
	if !filepath.IsLocal(full) {
		return "", errors.New("Ese nombre está reservado en Windows")
	}
	return full, nil
}

type wavCapture struct {
	file   *os.File
	buffer *bufio.Writer
	size   uint32
}

func openWAVCapture(path string) (captureSink, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return nil, err
	}
	header := [44]byte{}
	copy(header[:], "RIFF")
	copy(header[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(header[16:], 16)
	binary.LittleEndian.PutUint16(header[20:], 1)
	binary.LittleEndian.PutUint16(header[22:], 1)
	binary.LittleEndian.PutUint32(header[24:], captureRate)
	binary.LittleEndian.PutUint32(header[28:], captureRate*2)
	binary.LittleEndian.PutUint16(header[32:], 2)
	binary.LittleEndian.PutUint16(header[34:], 16)
	copy(header[36:], "data")
	if _, err := file.Write(header[:]); err != nil {
		_ = file.Close()
		return nil, err
	}
	return &wavCapture{file: file, buffer: bufio.NewWriterSize(file, 64*1024)}, nil
}

func (w *wavCapture) write(pcm []byte) error {
	if uint64(w.size)+uint64(len(pcm))+36 > math.MaxUint32 {
		return errors.New("la grabación alcanzó el límite de tamaño de WAV")
	}
	n, err := w.buffer.Write(pcm)
	w.size += uint32(n)
	return err
}

func (w *wavCapture) close() error {
	err := w.buffer.Flush()
	if err == nil {
		var size [4]byte
		binary.LittleEndian.PutUint32(size[:], w.size+36)
		_, riffErr := w.file.WriteAt(size[:], 4)
		binary.LittleEndian.PutUint32(size[:], w.size)
		_, dataErr := w.file.WriteAt(size[:], 40)
		err = errors.Join(riffErr, dataErr)
	}
	return errors.Join(err, w.file.Close())
}

func captureWAVDuration(path string) time.Duration {
	file, err := os.Open(path)
	if err != nil {
		return -1
	}
	defer file.Close()
	var header [44]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || string(header[8:16]) != "WAVEfmt " || string(header[36:40]) != "data" {
		return -1
	}
	rate := binary.LittleEndian.Uint32(header[28:])
	if rate == 0 {
		return -1
	}
	return time.Duration(binary.LittleEndian.Uint32(header[40:])) * time.Second / time.Duration(rate)
}
