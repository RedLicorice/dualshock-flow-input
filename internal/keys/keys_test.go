package keys

import "testing"

// Expected strokes are read off /usr/share/X11/xkb/symbols/it (evdev keycode = xkb keycode - 8).
func TestItalianLayout(t *testing.T) {
	it := IT()
	cases := []struct {
		r rune
		s Stroke
	}{
		{'a', Stroke{Code: 30}}, {'A', Stroke{Code: 30, Mods: Shift}},
		{'è', Stroke{Code: 26}}, {'é', Stroke{Code: 26, Mods: Shift}},
		{'ò', Stroke{Code: 39}}, {'à', Stroke{Code: 40}}, {'ù', Stroke{Code: 43}}, {'ì', Stroke{Code: 13}},
		{'@', Stroke{Code: 39, Mods: AltGr}}, {'#', Stroke{Code: 40, Mods: AltGr}},
		{'[', Stroke{Code: 26, Mods: AltGr}}, {']', Stroke{Code: 27, Mods: AltGr}},
		{'{', Stroke{Code: 26, Mods: AltGr | Shift}},
		{'(', Stroke{Code: 9, Mods: Shift}}, {')', Stroke{Code: 10, Mods: Shift}},
		{'?', Stroke{Code: 12, Mods: Shift}}, {'\'', Stroke{Code: 12}},
		{'.', Stroke{Code: 52}}, {',', Stroke{Code: 51}}, {':', Stroke{Code: 52, Mods: Shift}}, {';', Stroke{Code: 51, Mods: Shift}},
		{'-', Stroke{Code: 53}}, {'_', Stroke{Code: 53, Mods: Shift}},
		{'/', Stroke{Code: 8, Mods: Shift}}, {'\\', Stroke{Code: 41}}, {'"', Stroke{Code: 3, Mods: Shift}},
		{'1', Stroke{Code: 2}}, {'0', Stroke{Code: 11}}, {'!', Stroke{Code: 2, Mods: Shift}},
		{' ', Stroke{Code: KeySpace}},
	}
	for _, c := range cases {
		got, ok := it.Lookup(c.r)
		if !ok || got != c.s {
			t.Errorf("%q: got %+v (%v), want %+v", c.r, got, ok, c.s)
		}
	}
}

func TestMacros(t *testing.T) {
	it := IT()
	s, err := it.Macro("ctrl+shift+t")
	if err != nil || s != (Stroke{Code: 20, Mods: Ctrl | Shift}) {
		t.Fatalf("got %+v %v", s, err)
	}
	if s, err = it.Macro("alt+tab"); err != nil || s != (Stroke{Code: KeyTab, Mods: Alt}) {
		t.Fatalf("got %+v %v", s, err)
	}
	if s, err = it.Macro("super"); err == nil {
		t.Logf("a bare modifier name is not a key: %+v", s)
	}
	if _, err = it.Macro("hyper+x"); err == nil {
		t.Fatal("unknown modifier must be an error")
	}
}
