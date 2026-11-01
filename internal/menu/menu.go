// Package menu is the PS-button menu: a list of rows the pad walks with up/down and changes with left/right or the
// cross. State only; the picture is render's job and what a row does is the closure it carries.
package menu

import (
	"math"
	"time"

	"flow/internal/pad"
)

// Event is one thing the pad said to the menu.
type Event int

const (
	Up Event = iota
	Down
	Left
	Right
	Accept
	Back
)

// Item is a row. Value is the text on the right ("" for an action); Do gets -1/+1 for left/right and 0 for accept.
type Item struct {
	Label string
	Value func() string
	Do    func(dir int)
}

// Row is a row as drawn.
type Row struct {
	Label, Value string
	Sel          bool
}

// View is the menu as drawn.
type View struct {
	Title string
	Rows  []Row
}

// Menu is the list and the cursor.
type Menu struct {
	Title string
	Items []Item
	Sel   int
}

// Handle applies an event and reports whether the menu should close.
func (m *Menu) Handle(ev Event) (closeIt bool) {
	n := len(m.Items)
	if n == 0 {
		return ev == Back
	}
	switch ev {
	case Up:
		m.Sel = (m.Sel + n - 1) % n
	case Down:
		m.Sel = (m.Sel + 1) % n
	case Left:
		m.Items[m.Sel].Do(-1)
	case Right:
		m.Items[m.Sel].Do(1)
	case Accept:
		m.Items[m.Sel].Do(0)
	case Back:
		return true
	}
	return false
}

// View snapshots the menu.
func (m *Menu) View() View {
	v := View{Title: m.Title}
	for i, it := range m.Items {
		r := Row{Label: it.Label, Sel: i == m.Sel}
		if it.Value != nil {
			r.Value = it.Value()
		}
		v.Rows = append(v.Rows, r)
	}
	return v
}

// Nav turns pad states into menu events: d-pad or left stick to move, with auto-repeat; cross accepts; circle goes back.
type Nav struct {
	prev pad.State
	dir  [4]*rep
}

type rep struct{ next time.Time }

const (
	navFirst = 380 * time.Millisecond
	navEvery = 120 * time.Millisecond
	navDead  = 0.6
)

func dirs(st pad.State) [4]bool {
	var d [4]bool
	ax, ay := math.Abs(st.LX), math.Abs(st.LY)
	d[0] = st.Down(pad.Up) || (st.LY > navDead && ay >= ax)
	d[1] = st.Down(pad.Down) || (st.LY < -navDead && ay >= ax)
	d[2] = st.Down(pad.Left) || (st.LX < -navDead && ax > ay)
	d[3] = st.Down(pad.Right) || (st.LX > navDead && ax > ay)
	return d
}

// Resync forgets what was held: buttons down when the menu opened must not act.
func (n *Nav) Resync(st pad.State) {
	n.prev = st
	n.dir = [4]*rep{}
	for i, down := range dirs(st) {
		if down { // held through the open: start repeating only after it is released and pressed again
			n.dir[i] = &rep{next: time.Time{}}
		}
	}
}

// Feed returns the events this state produces.
func (n *Nav) Feed(st pad.State, now time.Time) []Event {
	var out []Event
	evs := [4]Event{Up, Down, Left, Right}
	for i, down := range dirs(st) {
		r := n.dir[i]
		switch {
		case !down:
			n.dir[i] = nil
		case r == nil:
			out = append(out, evs[i])
			n.dir[i] = &rep{next: now.Add(navFirst)}
		case !r.next.IsZero() && !now.Before(r.next):
			out = append(out, evs[i])
			r.next = now.Add(navEvery)
		}
	}
	if st.Down(pad.Cross) && !n.prev.Down(pad.Cross) {
		out = append(out, Accept)
	}
	if st.Down(pad.Circle) && !n.prev.Down(pad.Circle) {
		out = append(out, Back)
	}
	n.prev = st
	return out
}

// Wake is when Feed should be called again with no new pad event.
func (n *Nav) Wake(now time.Time) (time.Duration, bool) {
	var d time.Duration
	ok := false
	for _, r := range n.dir {
		if r == nil || r.next.IsZero() {
			continue
		}
		w := r.next.Sub(now)
		if w < 0 {
			w = 0
		}
		if !ok || w < d {
			d, ok = w, true
		}
	}
	return d, ok
}
