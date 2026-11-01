// Package keys knows which physical key (evdev code) types which character on a given keyboard layout. Pure.
package keys

import (
	"fmt"
	"strings"
)

// Mods is a set of held modifiers.
type Mods uint8

const (
	Shift Mods = 1 << iota
	Ctrl
	Alt
	AltGr
	Super
)

// Evdev codes (linux/input-event-codes.h).
const (
	KeyEsc       = 1
	KeyBackspace = 14
	KeyTab       = 15
	KeyEnter     = 28
	KeyLeftCtrl  = 29
	KeyLeftShift = 42
	KeyLeftAlt   = 56
	KeySpace     = 57
	KeyCaps      = 58
	KeyRightAlt  = 100
	KeyLeftMeta  = 125
)

// Named keys for macros like "{ctrl+c}" and for the nav layer.
var named = map[string]uint16{
	"esc": 1, "backspace": 14, "tab": 15, "enter": 28, "space": 57, "caps": 58,
	"home": 102, "up": 103, "pageup": 104, "left": 105, "right": 106, "end": 107, "down": 108, "pagedown": 109,
	"insert": 110, "delete": 111,
	"f1": 59, "f2": 60, "f3": 61, "f4": 62, "f5": 63, "f6": 64, "f7": 65, "f8": 66, "f9": 67, "f10": 68, "f11": 87, "f12": 88,
}

// Stroke is one key press with the modifiers it needs.
type Stroke struct {
	Code uint16
	Mods Mods
}

// Layout maps characters to strokes.
type Layout struct {
	Name string
	m    map[rune]Stroke
}

// Lookup finds the stroke that types r.
func (l *Layout) Lookup(r rune) (Stroke, bool) {
	s, ok := l.m[r]
	return s, ok
}

// Named finds a key by name ("enter", "f5"), or a single typeable character.
func (l *Layout) Named(name string) (Stroke, bool) {
	if c, ok := named[strings.ToLower(name)]; ok {
		return Stroke{Code: c}, true
	}
	if r := []rune(name); len(r) == 1 {
		return l.Lookup(r[0])
	}
	return Stroke{}, false
}

// Macro parses "ctrl+shift+t" or "enter" into a stroke with modifiers.
func (l *Layout) Macro(spec string) (Stroke, error) {
	parts := strings.Split(strings.ToLower(spec), "+")
	var mods Mods
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mods |= Ctrl
		case "shift":
			mods |= Shift
		case "alt":
			mods |= Alt
		case "altgr":
			mods |= AltGr
		case "super", "meta":
			mods |= Super
		default:
			return Stroke{}, fmt.Errorf("unknown modifier %q in %q", p, spec)
		}
	}
	last := parts[len(parts)-1]
	s, ok := l.Named(last)
	if !ok {
		// A "+" key itself ends the spec: "ctrl++".
		if last == "" {
			s, ok = l.Lookup('+')
		}
		if !ok {
			return Stroke{}, fmt.Errorf("unknown key %q in %q", last, spec)
		}
	}
	s.Mods |= mods
	return s, nil
}

// qwerty positions of the letters and digits, shared by every layout here.
var letterCode = map[rune]uint16{
	'q': 16, 'w': 17, 'e': 18, 'r': 19, 't': 20, 'y': 21, 'u': 22, 'i': 23, 'o': 24, 'p': 25,
	'a': 30, 's': 31, 'd': 32, 'f': 33, 'g': 34, 'h': 35, 'j': 36, 'k': 37, 'l': 38,
	'z': 44, 'x': 45, 'c': 46, 'v': 47, 'b': 48, 'n': 49, 'm': 50,
}

var digitCode = map[rune]uint16{'1': 2, '2': 3, '3': 4, '4': 5, '5': 6, '6': 7, '7': 8, '8': 9, '9': 10, '0': 11}

// build starts a layout with letters, capitals and digits; the caller adds the rest.
func build(name string) *Layout {
	l := &Layout{Name: name, m: map[rune]Stroke{}}
	for r, c := range letterCode {
		l.m[r] = Stroke{Code: c}
		l.m[r-'a'+'A'] = Stroke{Code: c, Mods: Shift}
	}
	for r, c := range digitCode {
		l.m[r] = Stroke{Code: c}
	}
	return l
}

// add registers up to four levels for one physical key: plain, shift, altgr, altgr+shift ("" or space-free skip with 0).
func (l *Layout) add(code uint16, plain, shift, altgr, altgrShift rune) {
	if plain != 0 {
		l.m[plain] = Stroke{Code: code}
	}
	if shift != 0 {
		l.m[shift] = Stroke{Code: code, Mods: Shift}
	}
	if altgr != 0 {
		l.m[altgr] = Stroke{Code: code, Mods: AltGr}
	}
	if altgrShift != 0 {
		l.m[altgrShift] = Stroke{Code: code, Mods: AltGr | Shift}
	}
}

// IT is the Italian layout (xkb "it"), checked against /usr/share/X11/xkb/symbols/it.
func IT() *Layout {
	l := build("it")
	// shifted digits: ! " £ $ % & / ( ) =
	for i, r := range []rune("!\"£$%&/()=") { // runes, not bytes: £ is two bytes
		l.m[r] = Stroke{Code: uint16(2 + i), Mods: Shift}
	}
	l.add(41, '\\', '|', 0, 0)    // TLDE
	l.add(12, '\'', '?', '`', 0)  // AE11
	l.add(13, 'ì', '^', '~', 0)   // AE12
	l.add(26, 'è', 'é', '[', '{') // AD11
	l.add(27, '+', '*', ']', '}') // AD12
	l.add(39, 'ò', 'ç', '@', 0)   // AC10
	l.add(40, 'à', '°', '#', 0)   // AC11
	l.add(43, 'ù', '§', 0, 0)     // BKSL
	l.add(86, '<', '>', 0, 0)     // LSGT
	l.add(51, ',', ';', 0, 0)
	l.add(52, '.', ':', 0, 0)
	l.add(53, '-', '_', 0, 0)
	l.add(18, 0, 0, '€', 0)
	l.m[' '] = Stroke{Code: KeySpace}
	return l
}

// US is the US layout.
func US() *Layout {
	l := build("us")
	for i, r := range "!@#$%^&*()" {
		l.m[r] = Stroke{Code: uint16(2 + i), Mods: Shift}
	}
	l.add(12, '-', '_', 0, 0)
	l.add(13, '=', '+', 0, 0)
	l.add(26, '[', '{', 0, 0)
	l.add(27, ']', '}', 0, 0)
	l.add(39, ';', ':', 0, 0)
	l.add(40, '\'', '"', 0, 0)
	l.add(41, '`', '~', 0, 0)
	l.add(43, '\\', '|', 0, 0)
	l.add(51, ',', '<', 0, 0)
	l.add(52, '.', '>', 0, 0)
	l.add(53, '/', '?', 0, 0)
	l.m[' '] = Stroke{Code: KeySpace}
	return l
}

// ByName returns a layout by its short name.
func ByName(name string) (*Layout, error) {
	switch strings.ToLower(name) {
	case "it":
		return IT(), nil
	case "us":
		return US(), nil
	}
	return nil, fmt.Errorf("unknown keyboard layout %q (have: it, us)", name)
}

// Upper returns the capital form of a letter, or ok=false when this layout cannot type one directly
// (accented capitals need dead keys, which a virtual keyboard cannot reliably use).
func (l *Layout) Upper(r rune) (rune, bool) {
	if r >= 'a' && r <= 'z' {
		return r - 'a' + 'A', true
	}
	return r, false
}
