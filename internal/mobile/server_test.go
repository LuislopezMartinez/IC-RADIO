package mobile

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"
)

func TestMobileLink(t *testing.T) {
	const key = "test-key-not-for-production"
	server, err := Listen("127.0.0.1:0", key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	server.SetStatus(Receiving)
	dial := func(secret string) net.Conn {
		t.Helper()
		conn, err := net.Dial("tcp", server.listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		if err := writeFrame(conn, hello, []byte("IC-RADIO/1 "+secret)); err != nil {
			t.Fatal(err)
		}
		return conn
	}

	var buffer [maxPCM]byte
	unauthorized := dial("incorrect")
	if _, _, err := readFrame(unauthorized, buffer[:]); err == nil || server.Peer() != nil {
		t.Fatal("invalid key was accepted")
	}

	conn := dial(key)
	readUntil := func(want byte) []byte {
		t.Helper()
		for {
			kind, data, err := readFrame(conn, buffer[:])
			if err != nil {
				t.Fatal(err)
			}
			if kind == want {
				return data
			}
		}
	}
	if got := readUntil(radioStatus); !bytes.Equal(got, []byte{Receiving}) {
		t.Fatalf("status = %v", got)
	}
	peer := server.Peer()
	server.PublishRX([]float32{0.5, -0.5})
	pcm := []byte{0, 64, 0, 192}
	if got := readUntil(radioAudio); !bytes.Equal(got, pcm) {
		t.Fatalf("RX = %v, want %v", got, pcm)
	}
	for _, event := range []byte{Press, Release, Cancel} {
		if err := writeFrame(conn, event, nil); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-peer.Events:
			if got != event {
				t.Fatalf("event = %d, want %d", got, event)
			}
		case <-time.After(time.Second):
			t.Fatal("missing PTT event")
		}
	}

	server.SetStatus(Starting)
	peer.ResetMic()
	if err := writeFrame(conn, micAudio, pcm); err != nil {
		t.Fatal(err)
	}
	waitFor(t, peer.HasMic)
	samples := []float32{1, 1, 1}
	peer.FillMic(samples)
	if samples[0] != 0.5 || samples[1] != -0.5 || samples[2] != 0 {
		t.Fatalf("TX samples = %v", samples)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return peer.Closed() && server.Peer() == nil })
}

func TestMobilePTTDeadlines(t *testing.T) {
	server, err := Listen("127.0.0.1:0", "test-key-not-for-production")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	conn, err := net.Dial("tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := writeFrame(conn, hello, []byte("IC-RADIO/1 test-key-not-for-production")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return server.Peer() != nil })
	p := server.Peer()
	p.ResetMic()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var buffer [maxPCM]byte
	for {
		if _, _, err := readFrame(conn, buffer[:]); err != nil {
			if errors.Is(err, net.ErrClosed) {
				t.Fatal(err)
			}
			if timeout, ok := err.(net.Error); ok && timeout.Timeout() {
				t.Fatal("server kept the silent client connected")
			}
			break
		}
	}
	waitFor(t, p.Closed)
}

func TestMobileMicWatchdogToleratesBriefGapAndRecovers(t *testing.T) {
	p := &Peer{}
	p.lastMic.Store(int64(time.Since(micClockStart) - 700*time.Millisecond))
	if p.MicExpired() {
		t.Fatal("a brief capture restart expired the microphone")
	}
	p.lastMic.Store(int64(time.Since(micClockStart) - 2*time.Second))
	if !p.MicExpired() {
		t.Fatal("a sustained microphone outage did not expire")
	}
	p.receiveMic([]byte{0, 0})
	if p.MicExpired() {
		t.Fatal("fresh microphone samples did not restore the watchdog")
	}
}

func TestMobileLinkWithPCMicrophone(t *testing.T) {
	const key = "test-key-not-for-production"
	server, err := Listen("127.0.0.1:0", key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.Close)
	conn, err := net.Dial("tcp", server.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	server.SetStatus(TransmittingPC)
	if err := writeFrame(conn, hello, []byte("IC-RADIO/2 "+key)); err != nil {
		t.Fatal(err)
	}
	var buffer [maxPCM]byte
	kind, data, err := readFrame(conn, buffer[:])
	if err != nil || kind != radioStatus || !bytes.Equal(data, []byte{TransmittingPC}) {
		t.Fatalf("PC microphone status = %d %v (%v)", kind, data, err)
	}
	if p := server.Peer(); p == nil || !p.SupportsPCMic() {
		t.Fatal("the server did not detect PC microphone support")
	}
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached")
		}
		time.Sleep(5 * time.Millisecond)
	}
}
