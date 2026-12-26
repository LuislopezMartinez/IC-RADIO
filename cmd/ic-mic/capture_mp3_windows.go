//go:build windows && cgo

package main

/*
#cgo LDFLAGS: -lmf -lmfplat -lmfreadwrite -lmfuuid -lole32 -luuid
#define COBJMACROS
#include <mfapi.h>
#include <mfidl.h>
#include <mfreadwrite.h>
#include <string.h>

typedef struct {
	IMFSinkWriter *writer;
	IMFMediaSink *sink;
	DWORD stream;
	BOOL mfStarted;
	BOOL comStarted;
} CaptureMP3;

static void captureMP3Release(CaptureMP3 *mp3) {
	if (mp3->writer) IMFSinkWriter_Release(mp3->writer);
	if (mp3->sink) {
		IMFMediaSink_Shutdown(mp3->sink);
		IMFMediaSink_Release(mp3->sink);
	}
	if (mp3->mfStarted) MFShutdown();
	if (mp3->comStarted) CoUninitialize();
}

static HRESULT captureMP3Type(IMFMediaType **type, BOOL output, UINT32 rate) {
	HRESULT hr = MFCreateMediaType(type);
	if (SUCCEEDED(hr)) hr = IMFMediaType_SetGUID(*type, &MF_MT_MAJOR_TYPE, &MFMediaType_Audio);
	if (SUCCEEDED(hr)) hr = IMFMediaType_SetGUID(*type, &MF_MT_SUBTYPE, output ? &MFAudioFormat_MP3 : &MFAudioFormat_PCM);
	if (SUCCEEDED(hr)) hr = IMFMediaType_SetUINT32(*type, &MF_MT_AUDIO_NUM_CHANNELS, 1);
	if (SUCCEEDED(hr)) hr = IMFMediaType_SetUINT32(*type, &MF_MT_AUDIO_SAMPLES_PER_SECOND, rate);
	if (SUCCEEDED(hr)) hr = IMFMediaType_SetUINT32(*type, &MF_MT_AUDIO_AVG_BYTES_PER_SECOND, output ? 16000 : rate * 2);
	if (SUCCEEDED(hr) && !output) hr = IMFMediaType_SetUINT32(*type, &MF_MT_AUDIO_BITS_PER_SAMPLE, 16);
	if (SUCCEEDED(hr) && !output) hr = IMFMediaType_SetUINT32(*type, &MF_MT_AUDIO_BLOCK_ALIGNMENT, 2);
	return hr;
}

static HRESULT captureMP3Open(CaptureMP3 *mp3, const WCHAR *path, UINT32 rate) {
	HRESULT hr = CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (FAILED(hr)) return hr;
	mp3->comStarted = TRUE;
	hr = MFStartup(MF_VERSION, MFSTARTUP_FULL);
	if (SUCCEEDED(hr)) mp3->mfStarted = TRUE;
	IMFByteStream *file = NULL;
	IMFMediaType *input = NULL, *output = NULL;
	IMFStreamSink *stream = NULL;
	IMFMediaTypeHandler *handler = NULL;
	if (SUCCEEDED(hr)) hr = MFCreateFile(MF_ACCESSMODE_WRITE, MF_OPENMODE_DELETE_IF_EXIST, MF_FILEFLAGS_NONE, path, &file);
	if (SUCCEEDED(hr)) hr = MFCreateMP3MediaSink(file, &mp3->sink);
	if (SUCCEEDED(hr)) hr = captureMP3Type(&output, TRUE, rate);
	if (SUCCEEDED(hr)) hr = IMFMediaSink_GetStreamSinkByIndex(mp3->sink, 0, &stream);
	if (SUCCEEDED(hr)) hr = IMFStreamSink_GetMediaTypeHandler(stream, &handler);
	if (SUCCEEDED(hr)) hr = IMFMediaTypeHandler_SetCurrentMediaType(handler, output);
	if (SUCCEEDED(hr)) hr = MFCreateSinkWriterFromMediaSink(mp3->sink, NULL, &mp3->writer);
	if (SUCCEEDED(hr)) hr = captureMP3Type(&input, FALSE, rate);
	if (SUCCEEDED(hr)) hr = IMFSinkWriter_SetInputMediaType(mp3->writer, mp3->stream, input, NULL);
	if (SUCCEEDED(hr)) hr = IMFSinkWriter_BeginWriting(mp3->writer);
	if (input) IMFMediaType_Release(input);
	if (output) IMFMediaType_Release(output);
	if (handler) IMFMediaTypeHandler_Release(handler);
	if (stream) IMFStreamSink_Release(stream);
	if (file) IMFByteStream_Release(file);
	if (FAILED(hr)) captureMP3Release(mp3);
	return hr;
}

static HRESULT captureMP3Write(CaptureMP3 *mp3, const BYTE *data, DWORD size, LONGLONG start, LONGLONG duration) {
	IMFMediaBuffer *buffer = NULL;
	IMFSample *sample = NULL;
	BYTE *target;
	HRESULT hr = MFCreateMemoryBuffer(size, &buffer);
	if (SUCCEEDED(hr)) hr = IMFMediaBuffer_Lock(buffer, &target, NULL, NULL);
	if (SUCCEEDED(hr)) {
		memcpy(target, data, size);
		hr = IMFMediaBuffer_Unlock(buffer);
	}
	if (SUCCEEDED(hr)) hr = IMFMediaBuffer_SetCurrentLength(buffer, size);
	if (SUCCEEDED(hr)) hr = MFCreateSample(&sample);
	if (SUCCEEDED(hr)) hr = IMFSample_AddBuffer(sample, buffer);
	if (SUCCEEDED(hr)) hr = IMFSample_SetSampleTime(sample, start);
	if (SUCCEEDED(hr)) hr = IMFSample_SetSampleDuration(sample, duration);
	if (SUCCEEDED(hr)) hr = IMFSinkWriter_WriteSample(mp3->writer, mp3->stream, sample);
	if (sample) IMFSample_Release(sample);
	if (buffer) IMFMediaBuffer_Release(buffer);
	return hr;
}

static HRESULT captureMP3Close(CaptureMP3 *mp3) {
	HRESULT hr = IMFSinkWriter_Finalize(mp3->writer);
	captureMP3Release(mp3);
	return hr;
}

static LONGLONG captureMediaDuration(const WCHAR *path) {
	HRESULT com = CoInitializeEx(NULL, COINIT_MULTITHREADED);
	if (FAILED(com) && com != RPC_E_CHANGED_MODE) return -1;
	HRESULT hr = MFStartup(MF_VERSION, MFSTARTUP_FULL);
	LONGLONG duration = -1;
	if (SUCCEEDED(hr)) {
		IMFSourceReader *reader = NULL;
		hr = MFCreateSourceReaderFromURL(path, NULL, &reader);
		if (SUCCEEDED(hr)) {
			PROPVARIANT value = {0};
			hr = IMFSourceReader_GetPresentationAttribute(reader, MF_SOURCE_READER_MEDIASOURCE, &MF_PD_DURATION, &value);
			if (SUCCEEDED(hr) && value.vt == VT_UI8) duration = value.uhVal.QuadPart;
			PropVariantClear(&value);
			IMFSourceReader_Release(reader);
		}
		MFShutdown();
	}
	if (SUCCEEDED(com)) CoUninitialize();
	return duration;
}
*/
import "C"

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type mp3Capture struct {
	native C.CaptureMP3
	frames int64
}

// The capture worker owns the encoder and its COM apartment until Close.
func openMP3Capture(path string) (captureSink, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	mp3 := &mp3Capture{}
	if hr := C.captureMP3Open(&mp3.native, (*C.WCHAR)(unsafe.Pointer(name)), captureRate); hr < 0 {
		runtime.UnlockOSThread()
		return nil, fmt.Errorf("codificador MP3 de Windows: 0x%08X", uint32(hr))
	}
	return mp3, nil
}

func (m *mp3Capture) write(pcm []byte) error {
	end := m.frames + int64(len(pcm)/2)
	startTime := m.frames * 10_000_000 / captureRate
	duration := end*10_000_000/captureRate - startTime
	hr := C.captureMP3Write(&m.native, (*C.BYTE)(unsafe.Pointer(&pcm[0])), C.DWORD(len(pcm)), C.LONGLONG(startTime), C.LONGLONG(duration))
	if hr < 0 {
		return fmt.Errorf("escritura MP3: 0x%08X", uint32(hr))
	}
	m.frames = end
	return nil
}

func (m *mp3Capture) close() error {
	defer runtime.UnlockOSThread()
	if hr := C.captureMP3Close(&m.native); hr < 0 {
		return fmt.Errorf("cierre MP3: 0x%08X", uint32(hr))
	}
	return nil
}

func captureMediaDuration(path string) time.Duration {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return -1
	}
	return time.Duration(C.captureMediaDuration((*C.WCHAR)(unsafe.Pointer(name)))) * 100
}
