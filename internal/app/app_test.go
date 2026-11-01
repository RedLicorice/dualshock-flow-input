package app

import (
	"path/filepath"
	"testing"
	"time"

	"flow/internal/config"
	"flow/internal/menu"
	"flow/internal/model"
	"flow/internal/pad"
)

var t0 = time.Unix(1000, 0)

func newCore(t *testing.T) *Core {
	t.Helper()
	return New(config.Load(filepath.Join(t.TempDir(), "s.json")), model.Empty())
}

func TestStartsInGameModeAndLeavesThePadFree(t *testing.T) {
	c := newCore(t)
	f := c.Step(pad.State{}, t0)
	if f.Grab || f.Screen != Hidden || len(f.Strokes) != 0 {
		t.Fatalf("game mode touches nothing: %+v", f)
	}
	f = c.Step(pad.State{}.With(pad.Cross, true), t0)
	if len(f.Strokes) != 0 {
		t.Fatal("in game mode buttons are the game's, not ours")
	}
}

func TestPSOpensTheMenuAndGrabsThePad(t *testing.T) {
	c := newCore(t)
	f := c.Step(pad.State{}.With(pad.PS, true), t0)
	if !f.Grab || f.Screen != MenuScreen || len(f.Menu.Rows) < 5 {
		t.Fatalf("menu expected: %+v", f)
	}
	c.Step(pad.State{}, t0.Add(10*time.Millisecond))
	f = c.Step(pad.State{}.With(pad.PS, true), t0.Add(20*time.Millisecond))
	if f.Grab || f.Screen != Hidden {
		t.Fatalf("PS again closes the menu and frees the pad in game mode: %+v", f)
	}
}

func TestMenuSwitchesToFlowAndTheCrossIsNotTypedOnClose(t *testing.T) {
	c := newCore(t)
	c.Step(pad.State{}.With(pad.PS, true), t0)
	c.Step(pad.State{}, t0.Add(10*time.Millisecond))
	c.Step(pad.State{}.With(pad.Cross, true), t0.Add(20*time.Millisecond)) // first row: mode
	if c.Store.Get().Mode != config.ModeFlow {
		t.Fatal("cross on the mode row switches to flow")
	}
	// close with circle while cross is still down: nothing may fire
	f := c.Step(pad.State{}.With(pad.Cross, true).With(pad.Circle, true), t0.Add(30*time.Millisecond))
	if f.Screen == MenuScreen {
		t.Fatal("circle closes the menu")
	}
	if len(f.Strokes) != 0 {
		t.Fatalf("buttons held through the close must not type: %v", f.Strokes)
	}
	if !f.Grab {
		t.Fatal("flow mode keeps the pad")
	}
}

func TestFlowTypesAndShowsWheelsThenHides(t *testing.T) {
	c := newCore(t)
	_ = c.Store.Update(func(s *config.Settings) { s.Mode = config.ModeFlow })
	f := c.Step(pad.State{}.With(pad.Square, true), t0)
	if len(f.Strokes) != 1 {
		t.Fatalf("an enter expected, got %v", f.Strokes)
	}
	if f.Screen != Wheels {
		t.Fatal("the wheels show right after typing")
	}
	f = c.Step(pad.State{}, t0.Add(10*time.Second))
	if f.Screen != Hidden {
		t.Fatal("and hide when idle")
	}
	if !f.Grab {
		t.Fatal("flow keeps holding the pad while idle")
	}
}

func TestOverlayOffNeverShowsWheels(t *testing.T) {
	c := newCore(t)
	_ = c.Store.Update(func(s *config.Settings) { s.Mode = config.ModeFlow; s.Overlay = "off" })
	f := c.Step(pad.State{LX: 1}, t0)
	if f.Screen != Hidden {
		t.Fatal("overlay off")
	}
}

func TestQuitRow(t *testing.T) {
	c := newCore(t)
	c.Step(pad.State{}.With(pad.PS, true), t0)
	c.Step(pad.State{}, t0.Add(10*time.Millisecond))
	for i := 0; i < len(c.menu.Items)-1; i++ {
		c.Step(pad.State{}.With(pad.Down, true), t0.Add(time.Duration(20+i*40)*time.Millisecond))
		c.Step(pad.State{}, t0.Add(time.Duration(30+i*40)*time.Millisecond))
	}
	f := c.Step(pad.State{}.With(pad.Cross, true), t0.Add(time.Second))
	if !f.Quit {
		t.Fatal("last row quits")
	}
}

func TestSizeRowCyclesAndSaves(t *testing.T) {
	c := newCore(t)
	c.menu.Sel = 5
	if c.menu.Items[5].Label != "Dimensione a schermo" {
		t.Fatalf("row 5 is %q", c.menu.Items[5].Label)
	}
	c.menu.Handle(menu.Right)
	if z := c.Store.Get().Zoom; z != 1 {
		t.Fatalf("media -> grande, got %v", z)
	}
	c.menu.Handle(menu.Right)
	if z := c.Store.Get().Zoom; z != 0.7 {
		t.Fatalf("grande wraps to piccola, got %v", z)
	}
}

func TestSensitivityRowCyclesAndSaves(t *testing.T) {
	c := newCore(t)
	c.menu.Sel = 4
	c.menu.Handle(menu.Right)
	if s := c.Store.Get(); s.Press != 0.80 {
		t.Fatalf("media -> bassa, got press %v", s.Press)
	}
	c.menu.Handle(menu.Left)
	c.menu.Handle(menu.Left)
	if s := c.Store.Get(); s.Press != 0.50 {
		t.Fatalf("bassa -> media -> alta, got press %v", s.Press)
	}
}

func TestDisconnectDoesNotTypeTheHeldStick(t *testing.T) {
	c := newCore(t)
	_ = c.Store.Update(func(s *config.Settings) { s.Mode = config.ModeFlow })
	c.Step(pad.State{LX: 1}, t0) // pushed right, not yet let go
	f := c.Disconnect(t0.Add(time.Second))
	if len(f.Strokes) != 0 {
		t.Fatalf("a pad that vanishes must not type: %v", f.Strokes)
	}
}
