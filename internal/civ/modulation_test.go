package civ

import (
	"context"
	"testing"
)

func TestMK2ModulationOnlyWritesApprovedChangesAndConfirmsReadback(t *testing.T) {
	source, level := byte(0), []byte{0, 0}
	writes := 0
	exchange := func(_ context.Context, data []byte) ([]byte, error) {
		switch data[0] {
		case 0x19:
			return []byte{0x19, 0, 0xb6}, nil
		case 0x0f:
			return []byte{0x0f, 1}, nil
		case 0x26:
			if data[1] == 1 {
				return []byte{0x26, 1, 1, 1, 1}, nil
			}
		case 0x1a:
			switch data[3] {
			case 0x85:
				if len(data) == 4 {
					return append(data[:4:4], source), nil
				}
				writes++
				source = data[4]
				return []byte{0xfb}, nil
			case 0x83:
				if len(data) == 4 {
					return append(data[:4:4], level...), nil
				}
				writes++
				level = append([]byte(nil), data[4:]...)
				return []byte{0xfb}, nil
			}
		}
		t.Fatalf("unexpected command % X", data)
		return nil, nil
	}
	ctx := context.Background()
	changes, err := ReadModulation(ctx, exchange, true)
	if err != nil || writes != 0 || len(changes) != 2 || changes[0].Label != "DATA MOD" {
		t.Fatalf("read-only check: changes %+v, writes %d, error %v", changes, writes, err)
	}
	source = 1
	if err := ApplyModulation(ctx, exchange, true, changes); err == nil || writes != 0 {
		t.Fatalf("stale confirmation: writes %d, error %v", writes, err)
	}
	source = 0
	if err := ApplyModulation(ctx, exchange, true, changes); err != nil || writes != 2 {
		t.Fatalf("apply: writes %d, error %v", writes, err)
	}
	if changes, err := ReadModulation(ctx, exchange, true); err != nil || len(changes) != 0 {
		t.Fatalf("verified settings: changes %+v, error %v", changes, err)
	}
}
