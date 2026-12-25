//go:build !android

package main

func openConnectionSettings()      {}
func connectLastRadio()            {}
func finishConnection(int64, bool) {}
func playRXAudio([]float32) bool   { return false }
func stopRXAudio()                 {}
func startTxMicrophone() bool      { return false }
func readTxMicrophone([]int16) int { return -1 }
func stopTxMicrophone()            {}
func loadPttMode() pttMode         { return pttHold }
func savePttMode(pttMode)          {}
func loadTxGain() int              { return 0 }
func saveTxGain(int)               {}
