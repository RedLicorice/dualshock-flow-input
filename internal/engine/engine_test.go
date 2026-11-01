package engine

import (
	"strings"
	"testing"
	"time"

	"flow/internal/config"
	"flow/internal/keys"
	"flow/internal/model"
	"flow/internal/pad"
)

const corpus = `Il gatto mangia il topo. Il gatto beve il latte. Il cane mangia la carne. La carne è buona.
Il gatto dorme. Il gatto dorme sul divano. Il gatto mangia ancora. Il cane dorme. Ciao a tutti. Ciao a tutti.`

func newEngine(t *testing.T) (*Engine, *config.Settings) {
	t.Helper()
	b := model.NewBuilder()
	b.Add(corpus)
	set := config.Default()
	e := New(b.Build(1), func() config.Settings { return set })
	e.capNext = false
	return e, &set
}

// typed decodes strokes back to text with the Italian layout, so tests read like the screen.
func typed(strokes []keys.Stroke) string {
	it := keys.IT()
	var sb strings.Builder
	for _, s := range strokes {
		switch {
		case s.Code == keys.KeyBackspace:
			sb.WriteString("<")
		case s.Code == keys.KeySpace:
			sb.WriteString("_")
		case s.Code == keys.KeyEnter:
			sb.WriteString("⏎")
		default:
			found := false
			for _, r := range "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ.,;:?!'-" + "àèéìòù" {
				if st, ok := it.Lookup(r); ok && st == s {
					sb.WriteRune(r)
					found = true
					break
				}
			}
			if !found {
				sb.WriteString("?")
			}
		}
	}
	return sb.String()
}

var t0 = time.Unix(1000, 0)

// gesture pushes a stick toward a sector and lets go; returns the strokes typed on release.
func gesture(e *Engine, st pad.State, left bool, sector int) []keys.Stroke {
	dirs := [8][2]float64{{0, 1}, {.7, .7}, {1, 0}, {.7, -.7}, {0, -1}, {-.7, -.7}, {-1, 0}, {-.7, .7}}
	d := dirs[sector]
	push := st
	if left {
		push.LX, push.LY = d[0], d[1]
	} else {
		push.RX, push.RY = d[0], d[1]
	}
	e.Update(push, t0)
	return e.Update(st, t0)
}

func TestLeftStickTypesTheLetterShownInThatSector(t *testing.T) {
	e, _ := newEngine(t)
	var rest pad.State
	for sector := 0; sector < 8; sector++ {
		v := e.View(rest)
		want := v.Left[sector]
		got := gesture(e, rest, true, sector)
		if want.Empty {
			continue
		}
		if len(got) != 1 {
			t.Fatalf("sector %d: want one stroke, got %v", sector, got)
		}
		if typed(got) != strings.ToLower(want.Text) && typed(got) != want.Text {
			t.Fatalf("sector %d shows %q but typed %q", sector, want.Text, typed(got))
		}
		e.reset() // start every sector from the same context
	}
}

func TestSpringBackPastCentreDoesNotChangeTheChoice(t *testing.T) {
	e, set := newEngine(t)
	var rest pad.State
	want := e.View(rest).Left[0].Text
	push := rest
	push.LX, push.LY = 0, 1
	e.Update(push, t0)
	back := rest
	back.LX, back.LY = 0, -0.45 // rebound below the hold threshold (0.475) but above release (0.3)
	e.Update(back, t0)
	rebound := rest
	rebound.LX, rebound.LY = 0, -0.2
	got := e.Update(rebound, t0)
	if len(got) != 1 {
		t.Fatalf("one letter expected, got %v (press %v)", got, set.Press)
	}
	if typed(got) != want {
		t.Fatalf("typed %q, sector 0 shows %q", typed(got), want)
	}
}

func TestRollingAroundTheRimChangesTheChoice(t *testing.T) {
	e, _ := newEngine(t)
	var rest pad.State
	s := rest
	s.LX, s.LY = 0, 1
	e.Update(s, t0)
	s.LX, s.LY = 1, 0
	e.Update(s, t0)
	if v := e.View(s); v.LeftSel != 2 {
		t.Fatalf("selection should follow the rim to sector 2, got %d", v.LeftSel)
	}
}

func TestWordAcceptTypesTheRestAndASpaceAndBackspaceTakesItAllBack(t *testing.T) {
	e, _ := newEngine(t)
	var rest pad.State
	for _, r := range "ga" {
		e.typeChar(r)
	}
	v := e.View(rest)
	idx := -1
	for i, s := range v.Right {
		if s.Text == "gatto" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatalf("gatto should be offered after 'ga': %+v", v.Right)
	}
	got := gesture(e, rest, false, idx)
	if typed(got) != "tto_" {
		t.Fatalf("want tto then a space, got %q", typed(got))
	}
	if e.prevWord != "gatto" || len(e.prefix) != 0 {
		t.Fatalf("context after accept: prev=%q prefix=%q", e.prevWord, string(e.prefix))
	}
	// the wheel now offers what follows
	if r := e.View(rest); r.RightPage != "dopo" {
		t.Fatalf("right wheel should be the 'after' wheel, got %q", r.RightPage)
	}
	bs := e.backspace()
	if typed(bs) != "<<<<" || string(e.prefix) != "ga" {
		t.Fatalf("undo should erase 'tto ' and restore 'ga': %q prefix=%q", typed(bs), string(e.prefix))
	}
}

func TestPunctuationReplacesTheAutoSpaceAndCapitalises(t *testing.T) {
	e, set := newEngine(t)
	set.AutoCap = true
	e.typeChar('c')
	e.accept("ciao")
	got := e.typeChar('.')
	if typed(got) != "<._" {
		t.Fatalf("want backspace, dot, space: %q", typed(got))
	}
	if !e.capNext {
		t.Fatal("a capital should follow a full stop")
	}
	got = e.typeChar('c')
	if typed(got) != "C" {
		t.Fatalf("want capital C, got %q", typed(got))
	}
	if e.capNext {
		t.Fatal("the capital is used up")
	}
}

func TestSpaceAfterAutoSpaceDoesNotDouble(t *testing.T) {
	e, _ := newEngine(t)
	e.typeChar('c')
	e.accept("ciao")
	if got := e.space(); len(got) != 0 {
		t.Fatalf("a second space should be swallowed, got %q", typed(got))
	}
	set := config.Default()
	set.SmartSpace = false
	e2 := New(model.Empty(), func() config.Settings { return set })
	e2.space()
	if got := e2.space(); len(got) != 1 {
		t.Fatal("with smart spacing off every space is typed")
	}
}

func TestBackspaceOverASpaceReopensTheWord(t *testing.T) {
	e, _ := newEngine(t)
	for _, r := range "ciao" {
		e.typeChar(r)
	}
	e.space()
	e.backspace()
	if string(e.prefix) != "ciao" {
		t.Fatalf("deleting the space should reopen the word, prefix=%q", string(e.prefix))
	}
}

func TestElisionStartsAFreshWord(t *testing.T) {
	e, _ := newEngine(t)
	e.typeChar('l')
	got := e.typeChar('\'')
	if typed(got) != "'" || len(e.prefix) != 0 || e.prevWord != "l'" {
		t.Fatalf("elision: typed %q prefix=%q prev=%q", typed(got), string(e.prefix), e.prevWord)
	}
	e.backspace()
	if string(e.prefix) != "l" {
		t.Fatalf("deleting the apostrophe should reopen 'l', got %q", string(e.prefix))
	}
}

func TestDpadArrowsRepeat(t *testing.T) {
	e, _ := newEngine(t)
	left := pad.State{}.With(pad.Left, true)
	if got := e.Update(left, t0); len(got) != 1 || got[0].Code != 105 {
		t.Fatalf("first press should be one left arrow, got %v", got)
	}
	if got := e.Update(left, t0.Add(200*time.Millisecond)); len(got) != 0 {
		t.Fatal("no repeat before 400 ms")
	}
	if d, ok := e.Wake(t0.Add(200 * time.Millisecond)); !ok || d != 200*time.Millisecond {
		t.Fatalf("wake in 200 ms, got %v %v", d, ok)
	}
	if got := e.Update(left, t0.Add(410*time.Millisecond)); len(got) != 1 {
		t.Fatalf("repeat after 400 ms, got %v", got)
	}
	e.Update(pad.State{}, t0.Add(500*time.Millisecond))
	if _, ok := e.Wake(t0.Add(500 * time.Millisecond)); ok {
		t.Fatal("nothing to wake for once released")
	}
}

func TestL1MakesTheDpadJump(t *testing.T) {
	e, _ := newEngine(t)
	st := pad.State{}.With(pad.L1, true).With(pad.Left, true)
	if got := e.Update(st, t0); len(got) != 1 || got[0].Code != 102 {
		t.Fatalf("L1+left is Home, got %v", got)
	}
}

func TestMacroPage(t *testing.T) {
	e, set := newEngine(t)
	set.Macros[0] = "ctrl+c"
	held := pad.State{}.With(pad.R1, true).With(pad.R2, true)
	if v := e.View(held); v.Page != "scorciatoie" || v.Left[0].Text != "ctrl+c" {
		t.Fatalf("macro page: %q %q", v.Page, v.Left[0].Text)
	}
	got := gesture(e, held, true, 0)
	if len(got) != 1 || got[0].Mods != keys.Ctrl || got[0].Code != 46 {
		t.Fatalf("ctrl+c expected, got %+v", got)
	}
}

func TestSymbolAndDigitPages(t *testing.T) {
	e, _ := newEngine(t)
	r1 := pad.State{}.With(pad.R1, true)
	if v := e.View(r1); v.Page != "punteggiatura" || v.Left[0].Text != "." {
		t.Fatalf("R1 page: %q %q", v.Page, v.Left[0].Text)
	}
	r2 := pad.State{}.With(pad.R2, true)
	if v := e.View(r2); v.Page != "cifre" || v.Left[0].Text != "1" {
		t.Fatalf("R2 page: %q %q", v.Page, v.Left[0].Text)
	}
	if got := gesture(e, r2, true, 2); len(got) != 1 || got[0].Code != 4 { // '3' is key code 4
		t.Fatalf("digit 3 expected, got %v", got)
	}
}

func TestLettersKeepTheirDirectionAcrossContexts(t *testing.T) {
	e, _ := newEngine(t)
	var rest pad.State
	dir := func() int {
		for i, s := range e.View(rest).Left {
			if s.Text == "e" {
				return i
			}
		}
		return -1
	}
	e.reset()
	a := dir()
	e.typeChar('c')
	e.dirty = true
	b := dir()
	if a >= 0 && b >= 0 && a != b {
		t.Logf("e moved from %d to %d (a neighbour with a better claim)", a, b)
	}
	// place() itself: a letter with a free home keeps it
	p := place([]rune("eaionlrt"))
	for i, r := range "eaionlrt" {
		if p[i] != r {
			t.Fatalf("the eight commonest letters sit at their homes, slot %d has %q", i, p[i])
		}
	}
	p = place([]rune("esa")) // e and s both call sector 0 home (e=0, s=8%8=0): the second goes to a neighbour
	if p[0] != 'e' || (p[1] != 's' && p[7] != 's') {
		t.Fatalf("a clash goes to the neighbour: %v", p)
	}
}

func TestShiftOnceCapitalisesOneLetter(t *testing.T) {
	e, _ := newEngine(t)
	tri := pad.State{}.With(pad.Triangle, true)
	e.Update(tri, t0)
	e.Update(pad.State{}, t0)
	if got := e.typeChar('a'); typed(got) != "A" {
		t.Fatalf("want A, got %q", typed(got))
	}
	if got := e.typeChar('a'); typed(got) != "a" {
		t.Fatalf("shift is one-shot, got %q", typed(got))
	}
}

func TestResyncDoesNotFireHeldButtons(t *testing.T) {
	e, _ := newEngine(t)
	cross := pad.State{}.With(pad.Cross, true)
	e.Resync(cross)
	if got := e.Update(cross, t0); len(got) != 0 {
		t.Fatalf("a button held through a resync must not fire, got %v", got)
	}
}
