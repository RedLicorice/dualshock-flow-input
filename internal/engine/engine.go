// Package engine is Flow's brain: pad state in, key strokes out. The left stick picks letters from a wheel the language
// model re-ranks after every letter; the right stick picks whole words (and, right after one, the words that
// follow it). Buttons are space, backspace, enter, shift, arrows. Pure: no devices, no clock of its own.
package engine

import (
	"strings"
	"time"
	"unicode"

	"flow/internal/config"
	"flow/internal/keys"
	"flow/internal/model"
	"flow/internal/pad"
)

// Slot is one place on a wheel.
type Slot struct {
	Text  string  // what is written there
	Sub   string  // a small second line (the word that follows a suggestion)
	P     float64 // how likely, 0..1 (a bar under the slot)
	Empty bool
	rune  rune
	word  string
	macro string
}

// View is everything the overlay draws.
type View struct {
	Left, Right       [8]Slot
	LeftSel, RightSel int // -1 when the stick is at rest
	Page, RightPage   string
	L1, L2, R1, R2    bool
	Typed             string // the last characters, for the strip
	Prefix            string // the word in progress
	Shift, Ctrl, Cap  bool
	Busy              bool // a stick is deflected or a modifier is held: the overlay should be up
}

const (
	repeatFirst = 400 * time.Millisecond
	repeatEvery = 45 * time.Millisecond
	wordSlots   = 24 // three pages of eight
)

type undoState struct {
	prefix   []rune
	prevWord string
	hist     []string
	erase    int
	typed    int
}

type held struct {
	next time.Time
	n    int
}

// Engine holds the typing context between calls.
type Engine struct {
	m     *model.Model
	get   func() config.Settings
	lay   *keys.Layout
	lname string

	prev        pad.State
	left, right picker
	repeat      map[pad.Button]*held

	prefix                       []rune // the word in progress, as typed (capitals kept)
	prevWord                     string // the word before it, lowercase; "" at the start of a sentence
	hist                         []string
	tail                         []rune // what was typed, for the strip
	lastSpace, lastApos          bool
	capNext, shiftOnce, ctrlOnce bool
	undo                         *undoState

	ranked []model.Scored
	words  []model.Cand
	dirty  bool
}

// New builds an engine. get returns the current settings (the menu changes them while Flow runs).
func New(m *model.Model, get func() config.Settings) *Engine {
	if m == nil {
		m = model.Empty()
	}
	e := &Engine{m: m, get: get, repeat: map[pad.Button]*held{}, dirty: true}
	e.relayout()
	return e
}

func (e *Engine) relayout() {
	n := e.get().Layout
	if e.lay != nil && n == e.lname {
		return
	}
	l, err := keys.ByName(n)
	if err != nil {
		l = keys.IT()
		n = "it"
	}
	e.lay, e.lname = l, n
}

// Resync tells the engine what is held right now without acting on it: after a menu closes, or the pad is regrabbed,
// the buttons still down must not fire.
func (e *Engine) Resync(st pad.State) {
	e.prev = st
	e.left.cancel()
	e.right.cancel()
	e.repeat = map[pad.Button]*held{}
}

func (e *Engine) refresh() {
	if !e.dirty {
		return
	}
	e.dirty = false
	p := strings.ToLower(string(e.prefix))
	e.ranked = e.m.Letters(e.prevWord, p)
	e.words = e.m.Suggest(e.prevWord, p, wordSlots)
}

// --- output helpers ---------------------------------------------------------------------------------------------

func (e *Engine) named(n string) keys.Stroke {
	s, _ := e.lay.Named(n)
	return s
}

var unaccent = map[rune]rune{'à': 'a', 'è': 'e', 'é': 'e', 'ì': 'i', 'ò': 'o', 'ù': 'u'}

// stroke finds the key for r on this layout; a letter the layout cannot type loses its accent rather than vanishing.
func (e *Engine) stroke(r rune, upper bool) (keys.Stroke, bool) {
	if upper {
		if u, ok := e.lay.Upper(r); ok {
			r = u
		}
	}
	if s, ok := e.lay.Lookup(r); ok {
		return s, true
	}
	if b, ok := unaccent[unicode.ToLower(r)]; ok {
		return e.lay.Lookup(b)
	}
	return keys.Stroke{}, false
}

func (e *Engine) note(r rune) {
	e.tail = append(e.tail, r)
	if len(e.tail) > 60 {
		e.tail = e.tail[len(e.tail)-60:]
	}
}

func (e *Engine) unnote(n int) {
	if n > len(e.tail) {
		n = len(e.tail)
	}
	e.tail = e.tail[:len(e.tail)-n]
}

func isLetter(r rune) bool { i := model.Idx(unicode.ToLower(r)); return i >= 0 && r != '\'' }

// --- context ----------------------------------------------------------------------------------------------------

func (e *Engine) endWord() {
	w := strings.ToLower(string(e.prefix))
	e.prefix = e.prefix[:0]
	if w == "" {
		return
	}
	e.m.Learn(e.prevWord, w)
	e.hist = append(e.hist, w)
	if len(e.hist) > 16 {
		e.hist = e.hist[1:]
	}
	e.prevWord = w
	e.dirty = true
}

func (e *Engine) sentenceEnd() {
	e.prevWord = ""
	e.hist = nil
	e.dirty = true
}

// reset forgets the context: the caret may have moved anywhere.
func (e *Engine) reset() {
	e.endWord()
	e.sentenceEnd()
	e.lastSpace, e.lastApos, e.undo = false, false, nil
	e.capNext = false
}

// --- typing -----------------------------------------------------------------------------------------------------

// typeChar types one character from a wheel and keeps the context.
func (e *Engine) typeChar(r rune) []keys.Stroke {
	set := e.get()
	if e.ctrlOnce {
		e.ctrlOnce = false
		s, ok := e.stroke(unicode.ToLower(r), false)
		if !ok {
			return nil
		}
		s.Mods |= keys.Ctrl
		e.reset()
		return []keys.Stroke{s}
	}
	e.undo = nil
	switch {
	case isLetter(r):
		up := e.shiftOnce || e.capNext
		e.shiftOnce, e.capNext = false, false
		s, ok := e.stroke(r, up)
		if !ok {
			return nil
		}
		if up {
			r = unicode.ToUpper(r)
		}
		e.prefix = append(e.prefix, r)
		e.lastSpace, e.lastApos = false, false
		e.note(r)
		e.dirty = true
		return []keys.Stroke{s}
	case r == '\'':
		s, ok := e.stroke(r, false)
		if !ok {
			return nil
		}
		if len(e.prefix) > 0 { // an elision: "dell'" is a word of its own, the next one starts fresh
			e.prefix = append(e.prefix, '\'')
			e.endWord()
			e.lastApos = true
		}
		e.lastSpace = false
		e.note(r)
		e.dirty = true
		return []keys.Stroke{s}
	case strings.ContainsRune(".,;:?!", r):
		return e.punctuation(r, set)
	}
	// digits and other symbols
	e.endWord()
	s, ok := e.stroke(r, false)
	if !ok {
		return nil
	}
	e.lastSpace, e.lastApos = false, false
	e.shiftOnce = false
	e.note(r)
	e.dirty = true
	return []keys.Stroke{s}
}

func (e *Engine) punctuation(r rune, set config.Settings) []keys.Stroke {
	var out []keys.Stroke
	e.endWord()
	if set.SmartSpace && e.lastSpace { // "ciao ." becomes "ciao."
		out = append(out, e.named("backspace"))
		e.unnote(1)
	}
	s, ok := e.stroke(r, false)
	if !ok {
		return out
	}
	out = append(out, s)
	e.note(r)
	e.lastApos = false
	if strings.ContainsRune(".?!;:", r) {
		e.sentenceEnd()
	}
	e.lastSpace = false
	if set.SmartSpace {
		out = append(out, e.named("space"))
		e.note(' ')
		e.lastSpace = true
	}
	if set.AutoCap && strings.ContainsRune(".?!", r) {
		e.capNext = true
	}
	e.shiftOnce = false
	e.dirty = true
	return out
}

func (e *Engine) space() []keys.Stroke {
	e.undo = nil
	if e.get().SmartSpace && e.lastSpace { // a word already put its space there
		return nil
	}
	e.endWord()
	e.lastSpace, e.lastApos = true, false
	e.note(' ')
	return []keys.Stroke{e.named("space")}
}

func (e *Engine) enter() []keys.Stroke {
	e.endWord()
	e.sentenceEnd()
	e.lastSpace, e.lastApos, e.undo = false, false, nil
	e.capNext = e.get().AutoCap
	e.note('¶')
	return []keys.Stroke{e.named("enter")}
}

func (e *Engine) backspace() []keys.Stroke {
	bs := e.named("backspace")
	if u := e.undo; u != nil { // right after taking a word: one press takes the whole word back
		e.undo = nil
		e.prefix, e.prevWord, e.hist = u.prefix, u.prevWord, u.hist
		e.lastSpace, e.lastApos = false, false
		e.unnote(u.typed)
		e.dirty = true
		out := make([]keys.Stroke, u.erase)
		for i := range out {
			out[i] = bs
		}
		return out
	}
	e.unnote(1)
	switch {
	case len(e.prefix) > 0:
		e.prefix = e.prefix[:len(e.prefix)-1]
	case e.lastApos && len(e.hist) > 0: // deleting the apostrophe reopens the word before it
		w := e.hist[len(e.hist)-1]
		e.hist = e.hist[:len(e.hist)-1]
		e.prefix = []rune(strings.TrimSuffix(w, "'"))
		e.prevWord = lastOf(e.hist)
	case e.lastSpace && len(e.hist) > 0: // deleting the space reopens the word before it
		w := e.hist[len(e.hist)-1]
		e.hist = e.hist[:len(e.hist)-1]
		e.prefix = []rune(w)
		e.prevWord = lastOf(e.hist)
	}
	e.lastSpace, e.lastApos = false, false
	e.dirty = true
	return []keys.Stroke{bs}
}

func lastOf(h []string) string {
	if len(h) == 0 {
		return ""
	}
	return h[len(h)-1]
}

// accept types the rest of a suggested word and a space.
func (e *Engine) accept(w string) []keys.Stroke {
	snap := &undoState{prefix: append([]rune(nil), e.prefix...), prevWord: e.prevWord, hist: append([]string(nil), e.hist...)}
	pl := strings.ToLower(string(e.prefix))
	if !strings.HasPrefix(w, pl) {
		return nil
	}
	up := (e.shiftOnce || e.capNext) && len(e.prefix) == 0
	var out []keys.Stroke
	for i, r := range []rune(w[len(pl):]) {
		s, ok := e.stroke(r, up && i == 0)
		if !ok {
			continue
		}
		if up && i == 0 {
			r = unicode.ToUpper(r)
		}
		out = append(out, s)
		e.prefix = append(e.prefix, r)
		e.note(r)
	}
	snap.typed = len(out)
	e.shiftOnce, e.capNext, e.ctrlOnce = false, false, false
	e.endWord()
	if strings.HasSuffix(w, "'") {
		e.lastSpace, e.lastApos = false, true
	} else {
		out = append(out, e.named("space"))
		e.note(' ')
		snap.typed++
		e.lastSpace, e.lastApos = true, false
	}
	snap.erase = len(out)
	e.undo = snap
	e.dirty = true
	return out
}

func (e *Engine) tap(name string) []keys.Stroke {
	s := e.named(name)
	if e.ctrlOnce {
		s.Mods |= keys.Ctrl
		e.ctrlOnce = false
	}
	e.reset()
	return []keys.Stroke{s}
}

func (e *Engine) macro(spec string) []keys.Stroke {
	s, err := e.lay.Macro(spec)
	if err != nil {
		return nil
	}
	e.reset()
	return []keys.Stroke{s}
}

// --- the wheels -------------------------------------------------------------------------------------------------

func letterPage(st pad.State) int {
	p := 0
	if st.Down(pad.L1) {
		p |= 1
	}
	if st.Down(pad.L2) {
		p |= 2
	}
	return p
}

func fixed(title string, rs [8]rune) (string, [8]Slot) {
	var out [8]Slot
	for i, r := range rs {
		out[i] = Slot{Text: string(r), rune: r}
	}
	return title, out
}

func (e *Engine) leftSlots(st pad.State) (string, [8]Slot) {
	set := e.get()
	l1, l2 := st.Down(pad.L1), st.Down(pad.L2)
	switch {
	case st.Down(pad.R1) && st.Down(pad.R2):
		var out [8]Slot
		for i, spec := range set.Macros {
			out[i] = Slot{Text: spec, macro: spec, Empty: spec == ""}
		}
		return "scorciatoie", out
	case st.Down(pad.R1):
		switch {
		case l1 && l2:
			return fixed("segni 4", [8]rune{'ç', 'ñ', '§', '¿', '¡', '«', '»', '…'})
		case l1:
			return fixed("parentesi", pageBrack)
		case l2:
			return fixed("simboli", pageSymbols)
		}
		return fixed("punteggiatura", pageMarks)
	case st.Down(pad.R2):
		switch {
		case l1 && l2:
			return fixed("cifre 4", [8]rune{'¼', '½', '¾', '²', '³', '‰', '±', '×'})
		case l1:
			return fixed("cifre 2", pageNum2)
		case l2:
			return fixed("cifre 3", pageNum3)
		}
		return fixed("cifre", pageNum1)
	}
	e.refresh()
	pg := letterPage(st)
	from := pg * 8
	var rs []rune
	probs := map[rune]float64{}
	for _, s := range e.ranked[from : from+8] {
		rs = append(rs, s.R)
		probs[s.R] = s.P
	}
	placed := place(rs)
	var out [8]Slot
	for i, r := range placed {
		if r == 0 {
			out[i] = Slot{Empty: true}
			continue
		}
		t := string(r)
		if e.shiftOnce || e.capNext {
			if u, ok := e.lay.Upper(r); ok {
				t = string(u)
			}
		}
		out[i] = Slot{Text: t, P: probs[r], rune: r}
	}
	titles := [4]string{"lettere", "lettere 2", "lettere 3", "lettere 4"}
	return titles[pg], out
}

func (e *Engine) rightSlots(st pad.State) (string, [8]Slot) {
	e.refresh()
	pg := letterPage(st)
	var out [8]Slot
	for i := 0; i < 8; i++ {
		k := pg*8 + i
		if k >= len(e.words) {
			out[i] = Slot{Empty: true}
			continue
		}
		c := e.words[k]
		t := c.Word
		if len(e.prefix) == 0 && (e.shiftOnce || e.capNext) {
			t = strings.ToUpper(t[:1]) + t[1:]
		}
		sub := ""
		if c.Next != "" {
			sub = "› " + c.Next
		}
		out[i] = Slot{Text: t, Sub: sub, P: min(1, c.P*3), word: c.Word}
	}
	title := "parole"
	if len(e.prefix) == 0 {
		title = "dopo"
	}
	return title, out
}

// View is the picture state for the overlay.
func (e *Engine) View(st pad.State) View {
	e.relayout()
	v := View{LeftSel: -1, RightSel: -1}
	v.Page, v.Left = e.leftSlots(st)
	v.RightPage, v.Right = e.rightSlots(st)
	if e.left.on {
		v.LeftSel = e.left.sel
	}
	if e.right.on {
		v.RightSel = e.right.sel
	}
	v.L1, v.L2, v.R1, v.R2 = st.Down(pad.L1), st.Down(pad.L2), st.Down(pad.R1), st.Down(pad.R2)
	v.Typed = string(e.tail)
	v.Prefix = string(e.prefix)
	v.Shift, v.Ctrl, v.Cap = e.shiftOnce, e.ctrlOnce, e.capNext
	v.Busy = e.left.on || e.right.on || v.L1 || v.L2 || v.R1 || v.R2
	return v
}

// --- the loop ---------------------------------------------------------------------------------------------------

func pressed(cur, prev pad.State, b pad.Button) bool { return cur.Down(b) && !prev.Down(b) }

// dpad maps a d-pad button to its key, with L1 for the long jumps.
func dpadKey(b pad.Button, l1 bool) string {
	switch b {
	case pad.Up:
		if l1 {
			return "pageup"
		}
		return "up"
	case pad.Down:
		if l1 {
			return "pagedown"
		}
		return "down"
	case pad.Left:
		if l1 {
			return "home"
		}
		return "left"
	}
	if l1 {
		return "end"
	}
	return "right"
}

// fire does what a repeatable button does once.
func (e *Engine) fire(b pad.Button, st pad.State) []keys.Stroke {
	switch b {
	case pad.Circle:
		return e.backspace()
	case pad.Up, pad.Down, pad.Left, pad.Right:
		return e.tap(dpadKey(b, st.Down(pad.L1)))
	}
	return nil
}

var repeatable = []pad.Button{pad.Circle, pad.Up, pad.Down, pad.Left, pad.Right}

// Update takes the pad as it is now and returns the strokes to type.
func (e *Engine) Update(st pad.State, now time.Time) []keys.Stroke {
	e.relayout()
	set := e.get()
	prev := e.prev
	var out []keys.Stroke

	if sel := e.left.feed(st.LX, st.LY, set.Press, set.Release); sel >= 0 {
		_, slots := e.leftSlots(prev) // the page that was shown while the stick was held
		if s := slots[sel]; !s.Empty {
			if s.macro != "" {
				out = append(out, e.macro(s.macro)...)
			} else {
				out = append(out, e.typeChar(s.rune)...)
			}
		}
	}
	if sel := e.right.feed(st.RX, st.RY, set.Press, set.Release); sel >= 0 {
		_, slots := e.rightSlots(prev)
		if s := slots[sel]; !s.Empty && s.word != "" {
			out = append(out, e.accept(s.word)...)
		}
	}

	if pressed(st, prev, pad.Cross) {
		out = append(out, e.space()...)
	}
	if pressed(st, prev, pad.Square) {
		out = append(out, e.enter()...)
	}
	if pressed(st, prev, pad.Triangle) {
		e.shiftOnce = !e.shiftOnce
	}
	if pressed(st, prev, pad.L3) {
		e.ctrlOnce = !e.ctrlOnce
	}
	if pressed(st, prev, pad.Share) {
		out = append(out, e.tap("esc")...)
	}
	if pressed(st, prev, pad.Options) {
		out = append(out, e.tap("tab")...)
	}

	for _, b := range repeatable {
		switch {
		case pressed(st, prev, b):
			out = append(out, e.fire(b, st)...)
			e.repeat[b] = &held{next: now.Add(repeatFirst)}
		case !st.Down(b):
			delete(e.repeat, b)
		default:
			if h := e.repeat[b]; h != nil {
				for n := 0; n < 3 && !now.Before(h.next); n++ {
					out = append(out, e.fire(b, st)...)
					h.next = h.next.Add(repeatEvery)
				}
				if now.After(h.next.Add(repeatEvery)) {
					h.next = now.Add(repeatEvery)
				}
			}
		}
	}

	e.prev = st
	return out
}

// Wake says when Update should be called again with no new pad event (a key is repeating). ok is false when there
// is nothing to wait for.
func (e *Engine) Wake(now time.Time) (d time.Duration, ok bool) {
	for _, h := range e.repeat {
		w := h.next.Sub(now)
		if w < 0 {
			w = 0
		}
		if !ok || w < d {
			d, ok = w, true
		}
	}
	return d, ok
}
