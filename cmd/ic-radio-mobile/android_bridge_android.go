package main

/*
#include <jni.h>
void show_connection_settings(void);
void connect_last_radio(void);
void connection_finished(jlong attempt, jboolean connected);
int play_rx_audio(const float *samples, int count);
void stop_rx_audio(void);
int start_tx_microphone(void);
int read_tx_microphone(short *samples, int capacity);
void stop_tx_microphone(void);
int load_ptt_mode(void);
void save_ptt_mode(jint mode);
int load_tx_gain(void);
void save_tx_gain(jint gain);
const char *jni_string(JNIEnv *env, jstring value);
void release_jni_string(JNIEnv *env, jstring value, const char *text);
*/
import "C"

import (
	"unsafe"

	"github.com/LuislopezMartinez/IC-RADIO/internal/icomlan"
)

func openConnectionSettings() { C.show_connection_settings() }
func connectLastRadio()       { C.connect_last_radio() }

func finishConnection(attempt int64, connected bool) {
	status := C.jboolean(0)
	if connected {
		status = 1
	}
	C.connection_finished(C.jlong(attempt), status)
}

func playRXAudio(samples []float32) bool {
	return len(samples) > 0 && C.play_rx_audio((*C.float)(unsafe.Pointer(&samples[0])), C.int(len(samples))) != 0
}

func stopRXAudio() { C.stop_rx_audio() }

func startTxMicrophone() bool { return C.start_tx_microphone() != 0 }

func readTxMicrophone(samples []int16) int {
	return int(C.read_tx_microphone((*C.short)(unsafe.Pointer(&samples[0])), C.int(len(samples))))
}

func stopTxMicrophone()        { C.stop_tx_microphone() }
func loadPttMode() pttMode     { return pttMode(C.load_ptt_mode()) }
func savePttMode(mode pttMode) { C.save_ptt_mode(C.jint(mode)) }
func loadTxGain() int          { return int(C.load_tx_gain()) }
func saveTxGain(gain int)      { C.save_tx_gain(C.jint(gain)) }

//export submit_radio_connection
func submit_radio_connection(env *C.JNIEnv, _ C.jobject, host C.jstring, port C.jint, address C.jint, user, password C.jstring, attempt C.jlong) {
	read := func(value C.jstring) string {
		text := C.jni_string(env, value)
		if text == nil {
			return ""
		}
		defer C.release_jni_string(env, value, text)
		return C.GoString(text)
	}
	cfg := icomlan.Config{
		Host: read(host), Port: uint16(port), Address: byte(address),
		Username: read(user), Password: read(password),
	}
	select {
	case <-connectionRequests:
	default:
	}
	connectionRequests <- connectionRequest{cfg: cfg, attempt: int64(attempt)}
}
