package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"flow/internal/app"
	"flow/internal/config"
	"flow/internal/engine"
	"flow/internal/model"
	"flow/internal/pad"
	"flow/internal/render"
)

// wallpaper is something to see the glass against: a dark green gradient with a pale window of text-like lines.
func wallpaper(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		g := uint8(24 + y*30/h)
		draw.Draw(img, image.Rect(0, y, w, y+1), &image.Uniform{color.RGBA{14, g, 22, 255}}, image.Point{}, draw.Src)
	}
	win := image.Rect(w/12, h/10, w*11/12, h*9/10)
	draw.Draw(img, win, &image.Uniform{color.RGBA{236, 238, 242, 255}}, image.Point{}, draw.Src)
	for y := win.Min.Y + 30; y < win.Max.Y-20; y += 26 {
		draw.Draw(img, image.Rect(win.Min.X+24, y, win.Min.X+24+(y*37)%(win.Dx()-120), y+9), &image.Uniform{color.RGBA{120, 126, 140, 255}}, image.Point{}, draw.Src)
	}
	return img
}

func save(dir, name string, sc render.Scene) error {
	bg := wallpaper(sc.Img.Rect.Dx()+120, sc.Img.Rect.Dy()+120)
	draw.Draw(bg, sc.Img.Rect.Add(image.Pt(60, 60)), sc.Img, image.Point{}, draw.Over)
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, bg)
}

// samples drives the real engine with synthetic stick gestures and draws what the overlay would show.
func samples(dir string, store *config.Store, m *model.Model, fonts render.Fonts) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	r := render.New(fonts, store.Get().Scale)
	r.SetZoom(store.Get().Zoom)
	e := engine.New(m, store.Get)
	t := time.Now()
	var rest pad.State
	dirs := [8][2]float64{{0, 1}, {.7, .7}, {1, 0}, {.7, -.7}, {0, -1}, {-.7, -.7}, {-1, 0}, {-.7, .7}}
	flick := func(left bool, sector int) {
		st := rest
		if left {
			st.LX, st.LY = dirs[sector][0], dirs[sector][1]
		} else {
			st.RX, st.RY = dirs[sector][0], dirs[sector][1]
		}
		e.Update(st, t)
		e.Update(rest, t)
	}
	typeWord := func(w string) {
		for _, c := range w {
			for i, s := range e.View(rest).Left {
				if strings.EqualFold(s.Text, string(c)) {
					flick(true, i)
					break
				}
			}
		}
	}
	typeWord("ciao")
	e.Update(rest.With(pad.Cross, true), t)
	e.Update(rest, t)
	typeWord("co")

	mid := rest
	mid.LX, mid.LY = 0.55, 0.78
	mid.RX, mid.RY = 0, 0
	e.Update(mid, t)
	v := e.View(mid)
	if err := save(dir, "wheels.png", r.Wheels(v, mid)); err != nil {
		return err
	}
	both := mid.With(pad.R1, true)
	if err := save(dir, "wheels-marks.png", r.Wheels(e.View(both), both)); err != nil {
		return err
	}
	rt := rest
	rt.RX, rt.RY = 0.7, 0.7
	e.Update(rest, t)
	e.Update(rt, t)
	if err := save(dir, "wheels-words.png", r.Wheels(e.View(rt), rt)); err != nil {
		return err
	}

	c := app.New(store, m)
	f := c.Step(rest.With(pad.PS, true), t)
	f = c.Step(rest, t.Add(time.Second))
	if err := save(dir, "menu.png", r.Menu(f.Menu)); err != nil {
		return err
	}
	fmt.Println("wrote wheels.png wheels-marks.png wheels-words.png menu.png to", dir)
	return nil
}
