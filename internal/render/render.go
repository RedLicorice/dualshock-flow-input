package render

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"

	"flow/internal/engine"
	"flow/internal/menu"
	"flow/internal/pad"
	"flow/internal/wl"
)

// Scene is a finished picture and where it goes.
type Scene struct {
	Img    *image.RGBA
	W, H   int // logical size
	Anchor uint32
	Margin [4]int
}

// Palette: the thinboard colours of lpc-mmorpg.
var (
	glass    = color.NRGBA{22, 22, 24, 232}
	glassLo  = color.NRGBA{18, 18, 20, 200}
	line     = color.NRGBA{0, 0, 0, 190}
	ink      = color.NRGBA{243, 230, 208, 255}
	muted    = color.NRGBA{205, 184, 148, 255}
	gold     = color.NRGBA{246, 210, 138, 255}
	ring     = color.NRGBA{255, 190, 90, 224}
	warmFill = color.NRGBA{128, 88, 34, 240}
	teal     = color.NRGBA{95, 214, 200, 235}
)

const (
	hudW, hudH   = 1000, 360
	menuW        = 560
	rowH, rowGap = 40, 6
)

// Renderer keeps its big pixel buffers only while something is on screen.
type Renderer struct {
	fonts Fonts
	scale int
	zoom  float64
	faces map[faceKey]font.Face
	px    float64 // logical size of the face last set
	hud   *gg.Context
	menu  *gg.Context
	dith  *image.NRGBA
}

// New makes a renderer. scale is pixels per logical pixel (2 is sharp on a HiDPI screen).
func New(f Fonts, scale int) *Renderer {
	if scale < 1 {
		scale = 1
	}
	return &Renderer{fonts: f.resolved(), scale: scale, zoom: 1, faces: map[faceKey]font.Face{}}
}

// SetScale changes the pixel density; the next picture is drawn at it.
func (r *Renderer) SetScale(s int) {
	if s != r.scale && s >= 1 {
		r.scale = s
		r.Release()
		r.faces = map[faceKey]font.Face{}
		r.dith = nil
	}
}

// SetZoom sizes the pictures (1 is the design size).
func (r *Renderer) SetZoom(z float64) {
	if z >= 0.5 && z <= 1.5 {
		r.zoom = z
	}
}

// Release frees the pixel buffers (the overlay is hidden).
func (r *Renderer) Release() { r.hud, r.menu = nil, nil }

// ---- small drawing helpers ------------------------------------------------------------------------------------

func rgba(c color.NRGBA) (float64, float64, float64, float64) {
	return float64(c.R) / 255, float64(c.G) / 255, float64(c.B) / 255, float64(c.A) / 255
}

func (r *Renderer) setColor(dc *gg.Context, c color.NRGBA) { dc.SetRGBA(rgba(c)) }

func (r *Renderer) sans(dc *gg.Context, px float64)  { r.setFace(dc, r.fonts.Sans, px) }
func (r *Renderer) bold(dc *gg.Context, px float64)  { r.setFace(dc, r.fonts.Bold, px) }
func (r *Renderer) title(dc *gg.Context, px float64) { r.setFace(dc, r.fonts.Title, px) }

func (r *Renderer) setFace(dc *gg.Context, path string, px float64) {
	r.px = px
	if f := r.face(path, px); f != nil { // logical size: gg scales glyphs by the context transform itself
		dc.SetFontFace(f)
	}
}

// width of a string in logical pixels.
func (r *Renderer) width(dc *gg.Context, s string) float64 {
	w, _ := dc.MeasureString(s)
	return w
}

// text draws s in logical coordinates: x anchored by ax (0 left, 0.5 centre, 1 right), y at the middle of the capitals.
func (r *Renderer) text(dc *gg.Context, s string, x, y, ax float64) {
	dc.DrawString(s, x-ax*r.width(dc, s), y+0.36*r.px)
}

// fit draws s centred at (x,y), shrinking the face until it fits maxW.
func (r *Renderer) fit(dc *gg.Context, face func(*gg.Context, float64), s string, px, minPx, maxW, x, y float64) {
	for ; px > minPx; px -= 1 {
		face(dc, px)
		if r.width(dc, s) <= maxW {
			break
		}
	}
	face(dc, px)
	r.text(dc, s, x, y, 0.5)
}

func (r *Renderer) ditherPattern() gg.Pattern {
	if r.dith == nil {
		n := 2 * r.scale
		im := image.NewNRGBA(image.Rect(0, 0, n, n))
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				if ((x/r.scale)+(y/r.scale))%2 == 0 {
					im.SetNRGBA(x, y, color.NRGBA{0, 0, 0, 23})
				} else {
					im.SetNRGBA(x, y, color.NRGBA{255, 255, 255, 9})
				}
			}
		}
		r.dith = im
	}
	return gg.NewSurfacePattern(r.dith, gg.RepeatBoth)
}

// board paints a thinboard: dark glass, a 2px dither, a thin black edge.
func (r *Renderer) board(dc *gg.Context, x, y, w, h, rad float64, base color.NRGBA) {
	dc.DrawRoundedRectangle(x, y, w, h, rad)
	r.setColor(dc, base)
	dc.FillPreserve()
	dc.SetFillStyle(r.ditherPattern())
	dc.FillPreserve()
	r.setColor(dc, line)
	dc.SetLineWidth(1)
	dc.Stroke()
}

// canvas returns a cleared context for a picture of w x h design pixels, shown at the current zoom, and its size in
// logical pixels (what the compositor is told).
func (r *Renderer) canvas(cur **gg.Context, w, h int) (dc *gg.Context, lw, lh int) {
	lw, lh = int(math.Ceil(float64(w)*r.zoom)), int(math.Ceil(float64(h)*r.zoom))
	if *cur != nil && ((*cur).Width() != lw*r.scale || (*cur).Height() != lh*r.scale) {
		*cur = nil
	}
	if *cur == nil {
		*cur = gg.NewContext(lw*r.scale, lh*r.scale)
	}
	dc = *cur
	dc.Identity()
	dc.Scale(float64(r.scale)*r.zoom, float64(r.scale)*r.zoom)
	dc.SetRGBA(0, 0, 0, 0)
	dc.Clear()
	return dc, lw, lh
}

// pos is where slot i of a compass sits: 0 up, clockwise.
func pos(i int, cx, cy, rx, ry float64) (float64, float64) {
	a := float64(i) * math.Pi / 4
	return cx + rx*math.Sin(a), cy - ry*math.Cos(a)
}

// ---- the wheels -----------------------------------------------------------------------------------------------

// Wheels draws the two compasses, the page chips and the typing strip.
func (r *Renderer) Wheels(v engine.View, st pad.State) Scene {
	dc, lw, lh := r.canvas(&r.hud, hudW, hudH)
	const cy = 150.0
	lcx, rcx := 205.0, 784.0

	// left: letters as keycaps
	for i, s := range v.Left {
		x, y := pos(i, lcx, cy, 112, 112)
		sel := v.LeftSel == i
		r.keycap(dc, s, x, y, sel)
	}
	r.hub(dc, lcx, cy, st.LX, st.LY, v.LeftSel >= 0)

	// right: words as pills
	for i, s := range v.Right {
		x, y := pos(i, rcx, cy, 160, 112)
		sel := v.RightSel == i
		r.pill(dc, s, x, y, sel)
	}
	r.hub(dc, rcx, cy, st.RX, st.RY, v.RightSel >= 0)

	// middle: what each wheel is, the modifiers, the flags
	mid := 457.0
	r.title(dc, 21)
	r.setColor(dc, gold)
	r.text(dc, strings.ToUpper(v.Page), mid, 54, 0.5)
	r.setColor(dc, muted)
	r.sans(dc, 15)
	r.text(dc, "parole: "+v.RightPage, mid, 84, 0.5)
	chips := []struct {
		l  string
		on bool
	}{{"L1", v.L1}, {"L2", v.L2}, {"R1", v.R1}, {"R2", v.R2}}
	for i, c := range chips {
		r.chip(dc, c.l, mid-69+float64(i)*46, 122, c.on)
	}
	var flags []string
	if v.Shift || v.Cap {
		flags = append(flags, "MAIUSC")
	}
	if v.Ctrl {
		flags = append(flags, "CTRL")
	}
	if len(flags) > 0 {
		r.bold(dc, 13)
		r.setColor(dc, teal)
		r.text(dc, strings.Join(flags, "  "), mid, 164, 0.5)
	}

	// the strip: what you have typed, the word in progress underlined
	r.strip(dc, v.Typed, v.Prefix, 70, 304, 860, 42)
	return Scene{Img: dc.Image().(*image.RGBA), W: lw, H: lh, Anchor: wl.AnchorBottom, Margin: [4]int{0, 0, 48, 0}}
}

func (r *Renderer) hub(dc *gg.Context, cx, cy, sx, sy float64, active bool) {
	dc.DrawCircle(cx, cy, 34)
	r.setColor(dc, glassLo)
	dc.FillPreserve()
	if active {
		r.setColor(dc, ring)
	} else {
		r.setColor(dc, line)
	}
	dc.SetLineWidth(2)
	dc.Stroke()
	dc.DrawCircle(cx+sx*20, cy-sy*20, 7)
	if active {
		r.setColor(dc, gold)
	} else {
		r.setColor(dc, color.NRGBA{205, 184, 148, 130})
	}
	dc.Fill()
}

func (r *Renderer) keycap(dc *gg.Context, s engine.Slot, x, y float64, sel bool) {
	rad := 28.0
	if sel {
		rad = 31
	}
	dc.DrawCircle(x, y, rad)
	switch {
	case s.Empty:
		r.setColor(dc, color.NRGBA{22, 22, 24, 90})
	case sel:
		r.setColor(dc, warmFill)
	default:
		r.setColor(dc, glass)
	}
	dc.FillPreserve()
	if sel {
		r.setColor(dc, ring)
		dc.SetLineWidth(3)
	} else {
		r.setColor(dc, line)
		dc.SetLineWidth(1.5)
	}
	dc.Stroke()
	if s.Empty {
		return
	}
	r.bold(dc, 28)
	if utf8.RuneCountInString(s.Text) > 2 {
		r.fit(dc, r.bold, s.Text, 22, 9, 50, x, y-3)
	} else {
		r.setColor(dc, ink)
		r.text(dc, s.Text, x, y-3, 0.5)
	}
	if s.P > 0 { // how likely: a short bar under the letter
		w := 6 + math.Min(1, s.P*2.2)*26
		dc.DrawRoundedRectangle(x-w/2, y+15, w, 3, 1.5)
		r.setColor(dc, teal)
		dc.Fill()
	}
}

func (r *Renderer) pill(dc *gg.Context, s engine.Slot, x, y float64, sel bool) {
	w, h := 108.0, 52.0
	if sel {
		w, h = 114, 56
	}
	dc.DrawRoundedRectangle(x-w/2, y-h/2, w, h, 9)
	switch {
	case s.Empty:
		r.setColor(dc, color.NRGBA{22, 22, 24, 90})
	case sel:
		r.setColor(dc, warmFill)
	default:
		r.setColor(dc, glass)
	}
	dc.FillPreserve()
	if sel {
		r.setColor(dc, ring)
		dc.SetLineWidth(3)
	} else {
		r.setColor(dc, line)
		dc.SetLineWidth(1.5)
	}
	dc.Stroke()
	if s.Empty {
		return
	}
	r.setColor(dc, ink)
	ty := y - 1.0
	if s.Sub != "" {
		ty = y - 8
	}
	r.fit(dc, r.bold, s.Text, 19, 10, w-14, x, ty)
	if s.Sub != "" {
		r.setColor(dc, muted)
		r.fit(dc, r.sans, s.Sub, 12, 8, w-14, x, y+11)
	}
	if s.P > 0 {
		bw := 6 + math.Min(1, s.P)*(w-26)
		dc.DrawRoundedRectangle(x-bw/2, y+h/2-5, bw, 2.5, 1.2)
		r.setColor(dc, teal)
		dc.Fill()
	}
}

func (r *Renderer) chip(dc *gg.Context, label string, x, y float64, on bool) {
	dc.DrawRoundedRectangle(x-20, y-14, 40, 28, 6)
	if on {
		r.setColor(dc, warmFill)
	} else {
		r.setColor(dc, glassLo)
	}
	dc.FillPreserve()
	if on {
		r.setColor(dc, ring)
		dc.SetLineWidth(2)
	} else {
		r.setColor(dc, line)
		dc.SetLineWidth(1)
	}
	dc.Stroke()
	r.bold(dc, 13)
	if on {
		r.setColor(dc, ink)
	} else {
		r.setColor(dc, muted)
	}
	r.text(dc, label, x, y, 0.5)
}

func (r *Renderer) strip(dc *gg.Context, typed, prefix string, x, y, w, h float64) {
	r.board(dc, x, y, w, h, 7, glass)
	r.sans(dc, 23)
	rs := []rune(typed)
	for len(rs) > 1 && r.width(dc, string(rs)) > w-44 {
		rs = rs[1:]
	}
	text := string(rs)
	tx := x + 20
	cy := y + h/2
	r.setColor(dc, ink)
	r.text(dc, text, tx, cy, 0)
	end := tx + r.width(dc, text)
	if p := []rune(prefix); len(p) > 0 && len(p) <= len(rs) {
		pw := r.width(dc, string(p))
		dc.DrawRectangle(end-pw, cy+13, pw, 2)
		r.setColor(dc, teal)
		dc.Fill()
	}
	dc.DrawRectangle(end+2, cy-13, 2, 26) // the caret
	r.setColor(dc, gold)
	dc.Fill()
}

// ---- the menu -------------------------------------------------------------------------------------------------

// Menu draws the PS-button menu.
func (r *Renderer) Menu(v menu.View) Scene {
	h := 24 + 40 + len(v.Rows)*(rowH+rowGap) + 8 + 44 + 14
	dc, lw, lh := r.canvas(&r.menu, menuW, h)
	r.board(dc, 1, 1, menuW-2, float64(h)-2, 8, color.NRGBA{22, 22, 24, 238})

	// title: gold serif, letter-spaced, with the warm rule under it
	r.title(dc, 22)
	r.setColor(dc, gold)
	x := 30.0
	for _, ch := range v.Title {
		s := string(ch)
		r.text(dc, s, x, 42, 0)
		x += r.width(dc, s) + 4
	}
	grad := gg.NewLinearGradient(16, 0, menuW-16, 0)
	grad.AddColorStop(0, color.NRGBA{255, 190, 90, 0})
	grad.AddColorStop(0.5, color.NRGBA{255, 190, 90, 190})
	grad.AddColorStop(1, color.NRGBA{255, 190, 90, 0})
	dc.SetFillStyle(grad)
	dc.DrawRectangle(16, 62, menuW-32, 1)
	dc.Fill()

	y := 78.0
	for _, row := range v.Rows {
		r.row(dc, row, y)
		y += rowH + rowGap
	}

	// footer: the buttons, drawn as shapes (no font has the PlayStation glyphs)
	fy := float64(h) - 34
	items := []struct {
		kind  string
		label string
	}{{"dpad", "muovi"}, {"cross", "cambia"}, {"circle", "chiudi"}}
	r.sans(dc, 13)
	total := 0.0
	for _, it := range items {
		total += 24 + r.width(dc, it.label) + 22
	}
	fx := (menuW - total + 22) / 2
	for _, it := range items {
		r.glyph(dc, it.kind, fx+10, fy)
		r.setColor(dc, muted)
		r.text(dc, it.label, fx+26, fy, 0)
		fx += 24 + r.width(dc, it.label) + 22
	}
	return Scene{Img: dc.Image().(*image.RGBA), W: lw, H: lh}
}

func (r *Renderer) row(dc *gg.Context, row menu.Row, y float64) {
	dc.DrawRoundedRectangle(16, y, menuW-32, rowH, 6)
	if row.Sel {
		r.setColor(dc, color.NRGBA{40, 32, 22, 245})
	} else {
		r.setColor(dc, color.NRGBA{255, 255, 255, 12})
	}
	dc.FillPreserve()
	if row.Sel {
		r.setColor(dc, ring)
		dc.SetLineWidth(2)
	} else {
		r.setColor(dc, color.NRGBA{0, 0, 0, 0})
		dc.SetLineWidth(0.01)
	}
	dc.Stroke()
	r.bold(dc, 17)
	r.setColor(dc, ink)
	r.text(dc, row.Label, 36, y+rowH/2, 0)
	if row.Value == "" {
		return
	}
	val := row.Value
	if row.Sel {
		val = "‹  " + val + "  ›"
		r.setColor(dc, gold)
	} else {
		r.setColor(dc, muted)
	}
	r.sans(dc, 16)
	r.text(dc, val, menuW-36, y+rowH/2, 1)
}

// glyph draws a controller symbol in a small badge.
func (r *Renderer) glyph(dc *gg.Context, kind string, x, y float64) {
	switch kind {
	case "dpad":
		r.setColor(dc, muted)
		dc.SetLineWidth(2)
		for _, d := range []float64{-1, 1} {
			dc.MoveTo(x-5, y+d*3.5)
			dc.LineTo(x, y+d*8)
			dc.LineTo(x+5, y+d*3.5)
			dc.Stroke()
		}
		return
	}
	dc.DrawCircle(x, y, 10)
	r.setColor(dc, color.NRGBA{0, 0, 0, 120})
	dc.FillPreserve()
	r.setColor(dc, color.NRGBA{205, 184, 148, 90})
	dc.SetLineWidth(1)
	dc.Stroke()
	dc.SetLineWidth(2)
	switch kind {
	case "cross":
		dc.SetRGBA255(122, 184, 255, 255)
		dc.DrawLine(x-4, y-4, x+4, y+4)
		dc.DrawLine(x-4, y+4, x+4, y-4)
		dc.Stroke()
	case "circle":
		dc.SetRGBA255(255, 107, 107, 255)
		dc.DrawCircle(x, y, 4.5)
		dc.Stroke()
	}
}
