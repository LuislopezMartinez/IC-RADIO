package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/LuislopezMartinez/IC-RADIO/internal/ptt"
)

func TestUSBSendVerification(t *testing.T) {
	for _, tc := range []struct {
		name                string
		model, reg, setting byte
		iface, want         string
		line                ptt.Line
	}{
		{"classic DTR", 0x94, 0x78, 1, "", "DTR", ptt.DTR},
		{"MK2 DTR A", 0xb6, 0x96, 1, "A", "USB (A) DTR", ptt.DTR},
		{"MK2 DTR B", 0xb6, 0x96, 3, "B", "USB (B) DTR", ptt.DTR},
		{"explicit RTS", 0xb6, 0x96, 2, "A", "USB (A) RTS", ptt.RTS},
		{"wrong interface", 0xb6, 0x96, 3, "A", "", ptt.DTR},
		{"wrong line", 0xb6, 0x96, 2, "A", "", ptt.DTR},
		{"off", 0x94, 0x78, 0, "", "", ptt.DTR},
		{"unknown interface", 0xb6, 0x96, 1, "", "", ptt.DTR},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkUSBSend(context.Background(), func(_ context.Context, data []byte) ([]byte, error) {
				if bytes.Equal(data, []byte{0x19, 0}) {
					return []byte{0x19, 0, tc.model}, nil
				}
				if !bytes.Equal(data, []byte{0x1a, 5, 0, tc.reg}) {
					t.Fatalf("unexpected CI-V request % X", data)
				}
				return append(data, tc.setting), nil
			}, "COM5", tc.iface, tc.line)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Fatalf("got %q, err=%v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestUSBSendPrompt(t *testing.T) {
	for input, want := range map[string]bool{"\n": true, "sí\n": true, "n\n": false, "": false, "otro\nn\n": false} {
		if got := confirmUSBSend(context.Background(), bufio.NewScanner(strings.NewReader(input)), io.Discard, "USB (A) DTR"); got != want {
			t.Errorf("input %q: got %v, want %v", input, got, want)
		}
	}
}

func TestUSBSendWriteAfterMismatch(t *testing.T) {
	ctx := context.Background()
	var changed bool
	exchange := func(_ context.Context, data []byte) ([]byte, error) {
		switch {
		case bytes.Equal(data, []byte{0x19, 0}):
			return []byte{0x19, 0, 0xb6}, nil
		case bytes.Equal(data, []byte{0x1a, 5, 0, 0x96}):
			setting := byte(2)
			if changed {
				setting = 1
			}
			return append(data, setting), nil
		case bytes.Equal(data, []byte{0x1a, 5, 0, 0x96, 1}):
			changed = true
			return []byte{0xfb}, nil
		default:
			t.Fatalf("unexpected CI-V request % X", data)
			return nil, nil
		}
	}
	_, err := checkUSBSend(ctx, exchange, "COM5", "A", ptt.DTR)
	mismatch, ok := err.(*usbSendMismatch)
	if !ok || changed {
		t.Fatalf("expected a read-only mismatch, got %v", err)
	}
	if err := setUSBSend(ctx, exchange, mismatch); err != nil {
		t.Fatal(err)
	}
	if got, err := checkUSBSend(ctx, exchange, "COM5", "A", ptt.DTR); err != nil || got != "USB (A) DTR" {
		t.Fatalf("verification: got %q, err=%v", got, err)
	}
}
