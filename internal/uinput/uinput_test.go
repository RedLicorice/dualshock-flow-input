package uinput

import (
	"encoding/binary"
	"testing"

	"flow/internal/keys"
)

type rec struct {
	typ, code uint16
	val       int32
}

func decode(b []byte) []rec {
	var out []rec
	for i := 0; i+24 <= len(b); i += 24 {
		out = append(out, rec{binary.LittleEndian.Uint16(b[i+16:]), binary.LittleEndian.Uint16(b[i+18:]), int32(binary.LittleEndian.Uint32(b[i+20:]))})
	}
	return out
}

func TestPlainKey(t *testing.T) {
	got := decode(Events(keys.Stroke{Code: 30}))
	want := []rec{{1, 30, 1}, {0, 0, 0}, {1, 30, 0}, {0, 0, 0}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d: got %v want %v", i, got[i], want[i])
		}
	}
}

func TestModifiersWrapTheKey(t *testing.T) {
	got := decode(Events(keys.Stroke{Code: 46, Mods: keys.Ctrl | keys.Shift}))
	// ctrl down, shift down, sync, key down, sync, key up, sync, shift up, ctrl up, sync
	if got[0] != (rec{1, keys.KeyLeftCtrl, 1}) || got[1] != (rec{1, keys.KeyLeftShift, 1}) {
		t.Fatalf("mods down wrong: %v", got)
	}
	n := len(got)
	if got[n-3] != (rec{1, keys.KeyLeftShift, 0}) || got[n-2] != (rec{1, keys.KeyLeftCtrl, 0}) || got[n-1].typ != 0 {
		t.Fatalf("mods up wrong: %v", got[n-4:])
	}
}
