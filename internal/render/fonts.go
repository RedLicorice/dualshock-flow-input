// Package render draws Flow's overlay: the two wheels and the menu, in the look of the lpc-mmorpg thinboards (dark
// dithered glass, warm gold titles and selection ring). Software only (fogleman/gg), drawn when something changes.
package render

import (
	"os/exec"
	"strings"

	"github.com/fogleman/gg"
	"golang.org/x/image/font"
)

// Fonts are three TrueType files; empty means ask fontconfig (FLOW_FONT* in the environment overrides).
type Fonts struct{ Sans, Bold, Title string }

func match(pattern string) string {
	out, err := exec.Command("fc-match", "-f", "%{file}", pattern).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (f Fonts) resolved() Fonts {
	if f.Sans == "" {
		f.Sans = match("sans")
	}
	if f.Bold == "" {
		f.Bold = match("sans:bold")
	}
	if f.Title == "" {
		f.Title = match("serif:bold")
	}
	return f
}

type faceKey struct {
	path string
	px   float64
}

// face loads a font at a pixel size, once. A file that will not load gives gg's built-in bitmap font rather than a crash.
func (r *Renderer) face(path string, px float64) font.Face {
	k := faceKey{path, px}
	if f, ok := r.faces[k]; ok {
		return f
	}
	f, err := gg.LoadFontFace(path, px)
	if err != nil {
		r.faces[k] = nil
		return nil
	}
	r.faces[k] = f
	return f
}
