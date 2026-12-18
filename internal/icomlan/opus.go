package icomlan

const opusAudioIdent = 0x4f50

func sendOpusAudio(link *udpLink, encoded []byte, seq *uint16) error {
	link.seq++
	p := link.packet(audioHeaderSize+len(encoded), 0, link.seq)
	little.PutUint16(p[16:], opusAudioIdent)
	big.PutUint16(p[18:], *seq)
	big.PutUint16(p[22:], uint16(len(encoded)))
	copy(p[audioHeaderSize:], encoded)
	(*seq)++
	return link.send(p)
}

func opusAudioPayload(p []byte) []byte {
	if len(p) <= audioHeaderSize || little.Uint16(p[4:]) != 0 ||
		little.Uint16(p[16:]) != opusAudioIdent || int(big.Uint16(p[22:])) != len(p)-audioHeaderSize {
		return nil
	}
	return p[audioHeaderSize:]
}
