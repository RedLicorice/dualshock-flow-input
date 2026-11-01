package menu

import (
	"testing"
	"time"

	"flow/internal/pad"
)

var t0 = time.Unix(1000, 0)

func TestCursorWraps(t *testing.T) {
	m := &Menu{Items: []Item{{Label: "a", Do: func(int) {}}, {Label: "b", Do: func(int) {}}}}
	m.Handle(Up)
	if m.Sel != 1 {
		t.Fatalf("up from the top wraps to the bottom, got %d", m.Sel)
	}
	m.Handle(Down)
	if m.Sel != 0 {
		t.Fatalf("down from the bottom wraps to the top, got %d", m.Sel)
	}
}

func TestRowsChangeWithDirectionAndAccept(t *testing.T) {
	var got []int
	m := &Menu{Items: []Item{{Label: "x", Do: func(d int) { got = append(got, d) }}}}
	m.Handle(Left)
	m.Handle(Right)
	m.Handle(Accept)
	if len(got) != 3 || got[0] != -1 || got[1] != 1 || got[2] != 0 {
		t.Fatalf("got %v", got)
	}
	if !m.Handle(Back) {
		t.Fatal("back closes")
	}
}

func TestViewShowsValues(t *testing.T) {
	m := &Menu{Title: "T", Items: []Item{{Label: "mode", Value: func() string { return "flow" }, Do: func(int) {}}, {Label: "quit", Do: func(int) {}}}}
	v := m.View()
	if v.Rows[0].Value != "flow" || !v.Rows[0].Sel || v.Rows[1].Value != "" || v.Rows[1].Sel {
		t.Fatalf("%+v", v)
	}
}

func TestNavRepeatsAHeldDirection(t *testing.T) {
	var n Nav
	down := pad.State{}.With(pad.Down, true)
	if ev := n.Feed(down, t0); len(ev) != 1 || ev[0] != Down {
		t.Fatalf("first press: %v", ev)
	}
	if ev := n.Feed(down, t0.Add(200*time.Millisecond)); len(ev) != 0 {
		t.Fatal("no repeat yet")
	}
	if ev := n.Feed(down, t0.Add(400*time.Millisecond)); len(ev) != 1 {
		t.Fatalf("repeat after the delay: %v", ev)
	}
}

func TestNavStickCountsAsDirection(t *testing.T) {
	var n Nav
	st := pad.State{LY: 0.9, LX: 0.1}
	if ev := n.Feed(st, t0); len(ev) != 1 || ev[0] != Up {
		t.Fatalf("stick up: %v", ev)
	}
}

func TestResyncSwallowsHeldButtons(t *testing.T) {
	var n Nav
	held := pad.State{}.With(pad.Cross, true).With(pad.Down, true)
	n.Resync(held)
	if ev := n.Feed(held, t0.Add(time.Second)); len(ev) != 0 {
		t.Fatalf("buttons held while the menu opened must not act, got %v", ev)
	}
}
