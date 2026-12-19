package civ

import (
	"context"
	"testing"
)

func TestRadioBackupPreviewValidationAndVerifiedRestore(t *testing.T) {
	const command = "\x1a\x05\x00\x84"
	ctx := context.Background()
	value, writes := byte(5), 0
	exchange := func(_ context.Context, data []byte) ([]byte, error) {
		switch string(data) {
		case "\x19\x00":
			return []byte{0x19, 0, 0xb6}, nil
		case command:
			return append([]byte(command), value), nil
		case command + "\x01":
			value, writes = 1, writes+1
			return []byte{0xfb}, nil
		default:
			return []byte{0xfa}, nil
		}
	}
	progress := func(int, int) {}
	file, _, err := ReadRadioBackup(ctx, exchange, progress)
	if err != nil || len(file.Entries) != 1 || writes != 0 {
		t.Fatalf("capture: %+v, %v, %d writes", file, err, writes)
	}
	file.Entries[0].Value = "01"
	changes, _, err := PreviewRadioBackup(ctx, exchange, file, progress)
	if err != nil || len(changes) != 1 || changes[0].Before != "LAN" || changes[0].After != "USB" || writes != 0 {
		t.Fatalf("preview: %+v, %v, %d writes", changes, err, writes)
	}
	value = 2
	if _, err := ApplyRadioBackup(ctx, exchange, file, changes, progress); err == nil || writes != 0 {
		t.Fatal("stale preview allowed a write")
	}
	value = 5
	if count, err := ApplyRadioBackup(ctx, exchange, file, changes, progress); err != nil || count != 1 || writes != 1 || value != 1 {
		t.Fatalf("restore: %d verified, %v, %d writes", count, err, writes)
	}
	file.Entries[0].Command = "1800"
	if _, _, err := PreviewRadioBackup(ctx, exchange, file, progress); err == nil {
		t.Fatal("backup accepted an out-of-catalog command")
	}
}

func TestMK2BackupMemoryReplyShape(t *testing.T) {
	header := []byte{0x1a, 0, 0, 1}
	value := []byte{0, 0, 0x50, 0x30, 0x27, 0, 5, 1, 0, 0, 8, 0x85, 0, 8, 0x85, 0, 0x50, 0x30, 0x27, 0, 5, 1, 0, 0, 8, 0x85, 0, 8, 0x85}
	value = append(value, []byte("                ")...)
	if allowed, write := BackupCommand(0xb6, append(header, value...)); !allowed || !write {
		t.Fatal("documented MK2 memory write not accepted")
	}
	if allowed, write := BackupCommand(0xb6, append(header, 0xff)); !allowed || !write {
		t.Fatal("documented blank channel not accepted")
	}
	if allowed, _ := BackupCommand(0xb6, []byte{0x1a, 0, 1, 0, 0xff}); allowed {
		t.Fatal("scan edge deletion allowed")
	}
}
