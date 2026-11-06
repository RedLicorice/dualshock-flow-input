package pad

import "testing"

// feed sends one report (events then SYN_REPORT) and returns what the tracker said about it.
func feed(t *Tracker, evs ...[3]int32) (emit, resync bool) {
	for _, e := range evs {
		em, rs := t.Event(uint16(e[0]), uint16(e[1]), e[2])
		emit, resync = emit || em, resync || rs
	}
	em, rs := t.Event(evSyn, synReport, 0)
	return emit || em, resync || rs
}

func TestTrackerEmitsOncePerReport(t *testing.T) {
	var tr Tracker
	emit, resync := feed(&tr, [3]int32{evKey, btnSouth, 1}, [3]int32{evAbs, absX, 200})
	if !emit || resync || !tr.State.Down(Cross) {
		t.Fatalf("emit=%v resync=%v cross=%v", emit, resync, tr.State.Down(Cross))
	}
	if emit, _ := feed(&tr); emit {
		t.Fatal("an empty report must not emit")
	}
}

func TestTrackerDroppedReportAsksForResyncAndIgnoresPartialEvents(t *testing.T) {
	var tr Tracker
	feed(&tr, [3]int32{evAbs, absHat0Y, -1}) // up held
	if !tr.State.Down(Up) {
		t.Fatal("up should be held")
	}
	// The kernel lost the release: it sends SYN_DROPPED, then the rest of a broken report.
	tr.Event(evSyn, synDropped, 0)
	tr.Event(evKey, btnSouth, 1) // partial: must not be applied
	emit, resync := tr.Event(evSyn, synReport, 0)
	if emit || !resync {
		t.Fatalf("after a drop: emit=%v resync=%v, want false,true", emit, resync)
	}
	if tr.State.Down(Cross) {
		t.Fatal("events of the broken report were applied")
	}
	// The caller reloads the real state: up is no longer held.
	tr.State.Reload(func(uint16) bool { return false }, func(code uint16) (int32, bool) {
		if code == absHat0X || code == absHat0Y {
			return 0, true
		}
		return 128, true
	})
	if tr.State.Down(Up) {
		t.Fatal("up still held after the reload: the key would repeat forever")
	}
	// Normal reports work again.
	if emit, resync := feed(&tr, [3]int32{evKey, btnEast, 1}); !emit || resync || !tr.State.Down(Circle) {
		t.Fatal("tracker did not recover")
	}
}

func TestReloadSetsEverythingFromTheDevice(t *testing.T) {
	var s State
	s.set(Left, true)
	s.set(R1, true)
	s.Reload(func(code uint16) bool { return code == btnTL }, func(code uint16) (int32, bool) {
		switch code {
		case absHat0X:
			return 1, true
		case absZ:
			return 255, true
		}
		return 0, true
	})
	if s.Down(Left) || !s.Down(Right) || s.Down(R1) || !s.Down(L1) || s.L2A != 1 {
		t.Fatalf("bad reload: %+v", s)
	}
}

func TestReloadTakesAnUnreadableAxisAsAtRest(t *testing.T) {
	var s State
	s.set(Up, true)
	s.LX = 1
	s.Reload(func(uint16) bool { return false }, func(uint16) (int32, bool) { return 0, false })
	if s.Down(Up) || s.LX > 0.01 || s.LX < -0.01 {
		t.Fatalf("not at rest: %+v", s)
	}
}
