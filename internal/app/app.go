// Package app is the daemon's decision-making without any device: pad states in; strokes to type, whether to hold
// the pad, and what to draw out. The PS button opens the menu from any mode; the menu picks Game (pad stays free) or
// Flow (pad is taken and types).
package app

import (
	"time"

	"flow/internal/config"
	"flow/internal/engine"
	"flow/internal/keys"
	"flow/internal/menu"
	"flow/internal/model"
	"flow/internal/pad"
)

// Screen says what the overlay should show.
type Screen int

const (
	Hidden Screen = iota
	Wheels
	MenuScreen
)

// Frame is the answer to one pad state.
type Frame struct {
	Strokes []keys.Stroke
	Grab    bool // hold the pad exclusively
	Screen  Screen
	Wheels  engine.View
	Menu    menu.View
	Pad     pad.State
	Quit    bool
}

// Core is the state of the daemon.
type Core struct {
	Store *config.Store
	Model *model.Model

	eng      *engine.Engine
	menu     *menu.Menu
	nav      menu.Nav
	open     bool
	prev     pad.State
	touched  time.Time
	quit     bool
	lastView engine.View
}

const lingerAfterTyping = 1500 * time.Millisecond

// New wires the core.
func New(store *config.Store, m *model.Model) *Core {
	c := &Core{Store: store, Model: m}
	c.eng = engine.New(m, store.Get)
	c.menu = c.buildMenu()
	return c
}

var sensitivity = []struct {
	name           string
	press, release float64
}{{"alta", 0.50, 0.22}, {"media", 0.65, 0.30}, {"bassa", 0.80, 0.42}}

var sizes = []struct {
	name string
	zoom float64
}{{"piccola", 0.7}, {"media", 0.85}, {"grande", 1}}

func (c *Core) sizeIndex() int {
	z := c.Store.Get().Zoom
	best, bd := 1, 9.0
	for i, v := range sizes {
		if d := abs(v.zoom - z); d < bd {
			best, bd = i, d
		}
	}
	return best
}

func cycle(i, dir, n int) int {
	if dir == 0 {
		dir = 1
	}
	return ((i+dir)%n + n) % n
}

func yesno(b bool) string {
	if b {
		return "sì"
	}
	return "no"
}

func (c *Core) buildMenu() *menu.Menu {
	st := c.Store
	set := func(f func(*config.Settings)) { _ = st.Update(f) }
	layouts := []string{"it", "us"}
	return &menu.Menu{Title: "FLOW", Items: []menu.Item{
		{Label: "Modalità", Value: func() string {
			if st.Get().Mode == config.ModeFlow {
				return "Flow (tastiera)"
			}
			return "Gioco (pad libero)"
		}, Do: func(int) {
			set(func(s *config.Settings) {
				if s.Mode == config.ModeFlow {
					s.Mode = config.ModeGame
				} else {
					s.Mode = config.ModeFlow
				}
			})
		}},
		{Label: "Tastiera del desktop", Value: func() string { return st.Get().Layout }, Do: func(d int) {
			set(func(s *config.Settings) {
				i := 0
				for k, l := range layouts {
					if l == s.Layout {
						i = k
					}
				}
				s.Layout = layouts[cycle(i, d, len(layouts))]
			})
		}},
		{Label: "Maiuscole automatiche", Value: func() string { return yesno(st.Get().AutoCap) }, Do: func(int) {
			set(func(s *config.Settings) { s.AutoCap = !s.AutoCap })
		}},
		{Label: "Spaziatura intelligente", Value: func() string { return yesno(st.Get().SmartSpace) }, Do: func(int) {
			set(func(s *config.Settings) { s.SmartSpace = !s.SmartSpace })
		}},
		{Label: "Sensibilità stick", Value: func() string { return sensitivity[c.sensIndex()].name }, Do: func(d int) {
			i := cycle(c.sensIndex(), d, len(sensitivity))
			set(func(s *config.Settings) { s.Press, s.Release = sensitivity[i].press, sensitivity[i].release })
		}},
		{Label: "Dimensione a schermo", Value: func() string { return sizes[c.sizeIndex()].name }, Do: func(d int) {
			i := cycle(c.sizeIndex(), d, len(sizes))
			set(func(s *config.Settings) { s.Zoom = sizes[i].zoom })
		}},
		{Label: "Ruote a schermo", Value: func() string {
			if st.Get().Overlay == "off" {
				return "spente"
			}
			return "automatiche"
		}, Do: func(int) {
			set(func(s *config.Settings) {
				if s.Overlay == "off" {
					s.Overlay = "auto"
				} else {
					s.Overlay = "off"
				}
			})
		}},
		{Label: "Chiudi Flow", Do: func(int) { c.quit = true }},
	}}
}

func (c *Core) sensIndex() int {
	s := c.Store.Get()
	best, bd := 1, 9.0
	for i, v := range sensitivity {
		d := abs(v.press-s.Press) + abs(v.release-s.Release)
		if d < bd {
			best, bd = i, d
		}
	}
	return best
}

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// Step takes the pad as it is now.
func (c *Core) Step(st pad.State, now time.Time) Frame {
	f := Frame{Pad: st}
	if st.Down(pad.PS) && !c.prev.Down(pad.PS) {
		c.open = !c.open
		if c.open {
			c.nav.Resync(st)
			c.menu.Sel = 0
		} else {
			c.eng.Resync(st)
		}
	}
	if c.open {
		for _, ev := range c.nav.Feed(st, now) {
			if c.menu.Handle(ev) {
				c.open = false
				c.eng.Resync(st)
				break
			}
		}
	}
	set := c.Store.Get()
	switch {
	case c.open:
		f.Screen, f.Menu = MenuScreen, c.menu.View()
	case set.Mode == config.ModeFlow:
		f.Strokes = c.eng.Update(st, now)
		v := c.eng.View(st)
		if v.Busy || len(f.Strokes) > 0 {
			c.touched = now
		}
		if set.Overlay == "auto" && now.Sub(c.touched) < lingerAfterTyping {
			f.Screen, f.Wheels = Wheels, v
		}
	}
	f.Grab = c.open || set.Mode == config.ModeFlow
	f.Quit = c.quit
	c.prev = st
	return f
}

// Disconnect is the pad going away (or arriving): whatever was held is forgotten, not released, so a stick that was
// pushed when the cable came out does not type its letter.
func (c *Core) Disconnect(now time.Time) Frame {
	c.eng.Resync(pad.State{})
	c.nav.Resync(pad.State{})
	c.prev = pad.State{}
	return c.Step(pad.State{}, now)
}

// Wake says when Step should be called again with no new pad event.
func (c *Core) Wake(now time.Time) (time.Duration, bool) {
	var d time.Duration
	ok := false
	take := func(w time.Duration, k bool) {
		if k && (!ok || w < d) {
			d, ok = w, true
		}
	}
	if c.open {
		take(c.nav.Wake(now))
	} else if c.Store.Get().Mode == config.ModeFlow {
		take(c.eng.Wake(now))
		if !c.touched.IsZero() {
			if left := lingerAfterTyping - now.Sub(c.touched); left > 0 {
				take(left+time.Millisecond, true)
			}
		}
	}
	return d, ok
}

// Save writes what Flow learned about you.
func (c *Core) Save(path string) error { return c.Model.SaveUser(path) }
