// Package pad turns raw evdev events from a gamepad into one State snapshot. Pure: no I/O.
package pad

// Linux input event types and codes (linux/input-event-codes.h) that the DualSense sends.
const (
	evKey = 1
	evAbs = 3

	absX, absY, absZ    = 0, 1, 2
	absRX, absRY, absRZ = 3, 4, 5
	absHat0X, absHat0Y  = 16, 17

	btnSouth, btnEast, btnNorth, btnWest = 304, 305, 307, 308
	btnTL, btnTR, btnTL2, btnTR2         = 310, 311, 312, 313
	btnSelect, btnStart, btnMode         = 314, 315, 316
	btnThumbL, btnThumbR                 = 317, 318
)

// Button is one digital input.
type Button uint

const (
	Cross Button = iota
	Circle
	Triangle
	Square
	L1
	R1
	L2
	R2
	Share
	Options
	PS
	L3
	R3
	Up
	Down
	Left
	Right
	numButtons
)

var names = [...]string{"cross", "circle", "triangle", "square", "L1", "R1", "L2", "R2", "share", "options", "PS", "L3", "R3", "up", "down", "left", "right"}

func (b Button) String() string { return names[b] }

// AllButtons lists every button, for edge detection.
func AllButtons() []Button {
	out := make([]Button, numButtons)
	for i := range out {
		out[i] = Button(i)
	}
	return out
}

// State is the whole pad at one moment. Sticks run -1..1 with +Y pointing up.
type State struct {
	LX, LY, RX, RY float64
	L2A, R2A       float64 // analog triggers, 0..1
	btn            uint32
}

func (s *State) set(b Button, down bool) {
	if down {
		s.btn |= 1 << b
	} else {
		s.btn &^= 1 << b
	}
}

// Down reports whether a button is held.
func (s State) Down(b Button) bool { return s.btn&(1<<b) != 0 }

// With returns a copy with one button changed (for tests and simulated input).
func (s State) With(b Button, down bool) State { s.set(b, down); return s }

// stick maps an 8-bit axis (0..255, centre ~128) to -1..1.
func stick(v int32) float64 {
	f := (float64(v) - 127.5) / 127.5
	if f > 1 {
		f = 1
	}
	if f < -1 {
		f = -1
	}
	return f
}

// Apply folds one evdev event into the state. It reports whether anything the engine cares about changed.
func (s *State) Apply(typ, code uint16, val int32) bool {
	switch typ {
	case evKey:
		var b Button
		switch code {
		case btnSouth:
			b = Cross
		case btnEast:
			b = Circle
		case btnNorth:
			b = Triangle
		case btnWest:
			b = Square
		case btnTL:
			b = L1
		case btnTR:
			b = R1
		case btnTL2:
			b = L2
		case btnTR2:
			b = R2
		case btnSelect:
			b = Share
		case btnStart:
			b = Options
		case btnMode:
			b = PS
		case btnThumbL:
			b = L3
		case btnThumbR:
			b = R3
		default:
			return false
		}
		s.set(b, val != 0)
		return true
	case evAbs:
		switch code {
		case absX:
			s.LX = stick(val)
		case absY:
			s.LY = -stick(val)
		case absRX:
			s.RX = stick(val)
		case absRY:
			s.RY = -stick(val)
		case absZ:
			s.L2A = float64(val) / 255
		case absRZ:
			s.R2A = float64(val) / 255
		case absHat0X:
			s.set(Left, val < 0)
			s.set(Right, val > 0)
		case absHat0Y:
			s.set(Up, val < 0)
			s.set(Down, val > 0)
		default:
			return false
		}
		return true
	}
	return false
}
