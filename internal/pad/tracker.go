package pad

const (
	evSyn      = 0
	synReport  = 0 // a whole report is in
	synDropped = 3 // the kernel's buffer overflowed: events were lost, so the state we hold may be wrong
)

// keyCodes and absCodes are every code Apply understands: what Reload asks the device for.
var (
	keyCodes = []uint16{btnSouth, btnEast, btnNorth, btnWest, btnTL, btnTR, btnTL2, btnTR2,
		btnSelect, btnStart, btnMode, btnThumbL, btnThumbR}
	absCodes = []uint16{absX, absY, absZ, absRX, absRY, absRZ, absHat0X, absHat0Y}
)

// restAbs is an axis with nobody touching it: sticks centred, hat and triggers at 0.
func restAbs(code uint16) int32 {
	switch code {
	case absX, absY, absRX, absRY:
		return 128
	}
	return 0
}

// Reload sets the whole state from the device itself (EVIOCGKEY / EVIOCGABS): the way back to the truth after the
// kernel lost events. Without it a lost release leaves a button "held" for ever. An axis the device cannot answer
// for (ok false) is taken as at rest.
func (s *State) Reload(key func(code uint16) bool, abs func(code uint16) (v int32, ok bool)) {
	for _, c := range keyCodes {
		v := int32(0)
		if key(c) {
			v = 1
		}
		s.Apply(evKey, c, v)
	}
	for _, c := range absCodes {
		v, ok := abs(c)
		if !ok {
			v = restAbs(c)
		}
		s.Apply(evAbs, c, v)
	}
}

// Tracker folds a stream of raw events into State, one report at a time, and survives the kernel dropping events.
type Tracker struct {
	State   State
	changed bool
	dropped bool
}

// Event takes one raw event. emit: a report finished and State changed, send it on. resync: events were lost, the
// broken report was thrown away, and the caller must Reload State from the device and then send it.
func (t *Tracker) Event(typ, code uint16, val int32) (emit, resync bool) {
	if typ == evSyn {
		switch code {
		case synDropped:
			t.dropped, t.changed = true, false
		case synReport:
			if t.dropped {
				t.dropped, t.changed = false, false
				return false, true
			}
			if t.changed {
				t.changed = false
				return true, false
			}
		}
		return false, false
	}
	if t.dropped { // the rest of a broken report: not to be trusted
		return false, false
	}
	if t.State.Apply(typ, code, val) {
		t.changed = true
	}
	return false, false
}
