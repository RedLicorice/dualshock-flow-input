// flow turns a gamepad into a keyboard for the whole desktop: two sticks pick letters and words from wheels the
// language model keeps re-ranking, and the PS button opens a menu. It runs as a systemd user service.
//
//	flow            run the daemon
//	flow -png DIR   draw sample overlays into DIR (to look at the design without a screen)
package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"flow/internal/app"
	"flow/internal/config"
	"flow/internal/evdev"
	"flow/internal/model"
	"flow/internal/pad"
	"flow/internal/render"
	"flow/internal/uinput"
	"flow/internal/wl"
)

const (
	frameEvery = 16 * time.Millisecond // the overlay is redrawn at most this often
	saveEvery  = 2 * time.Minute
)

type padMsg struct {
	st   pad.State
	dev  *evdev.Device // set when a pad appears
	gone bool          // set when it went away
}

// watchPad finds the pad by name, reads it, and finds it again after a disconnect. It never holds the pad:
// grabbing is the main loop's decision.
func watchPad(name string, out chan<- padMsg, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		default:
		}
		path, err := evdev.FindByName(name)
		var dev *evdev.Device
		if err == nil {
			dev, err = evdev.Open(path)
		}
		if err != nil {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}
		log.Printf("pad: %s", path)
		out <- padMsg{dev: dev}
		var st pad.State
		buf := make([]byte, evdev.BufSize)
		changed := false
		for {
			evs, err := dev.Read(buf)
			if err != nil {
				break
			}
			for _, e := range evs {
				if e.Type == 0 { // EV_SYN: a whole report is in
					if changed {
						out <- padMsg{st: st}
						changed = false
					}
					continue
				}
				if st.Apply(e.Type, e.Code, e.Value) {
					changed = true
				}
			}
		}
		dev.Close()
		out <- padMsg{gone: true}
		log.Printf("pad: gone")
	}
}

func main() {
	pngDir := flag.String("png", "", "draw sample overlays into this directory and exit")
	flag.Parse()
	log.SetFlags(0)
	env := config.FromEnv()
	store := config.Load(env.Settings)
	fonts := render.Fonts{Sans: env.FontSans, Bold: env.FontBold, Title: env.FontTitle}

	m, err := model.Load(env.Model)
	if err != nil {
		log.Printf("model: %v (run flowtrain; using the plain Italian letter habits for now)", err)
		m = model.Empty()
	}
	m.LoadUser(env.User)

	if *pngDir != "" {
		if err := samples(*pngDir, store, m, fonts); err != nil {
			log.Fatal(err)
		}
		return
	}
	run(env, store, m, fonts)
}

func run(env config.Env, store *config.Store, m *model.Model, fonts render.Fonts) {
	kb, err := uinput.Open(env.Uinput, "Flow virtual keyboard")
	if err != nil {
		log.Fatalf("cannot create the virtual keyboard: %v (is %s writable for you?)", err, env.Uinput)
	}
	defer kb.Close()

	core := app.New(store, m)
	rend := render.New(fonts, store.Get().Scale)
	var ov wl.Overlay
	defer ov.Close()

	stop := make(chan struct{})
	padCh := make(chan padMsg, 64)
	go watchPad(env.PadName, padCh, stop)

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	hb := newHeartbeat()
	hb.ready()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	saveTick := time.NewTicker(saveEvery)
	defer saveTick.Stop()
	timer := time.NewTimer(time.Hour)

	var (
		dev      *evdev.Device
		last     pad.State
		grabbed  bool
		frame    app.Frame
		dirty    bool
		lastDraw time.Time
		lastWarn time.Time
	)
	warn := func(format string, a ...any) {
		if time.Since(lastWarn) > 10*time.Second {
			lastWarn = time.Now()
			log.Printf(format, a...)
		}
	}
	draw := func(now time.Time) {
		switch frame.Screen {
		case app.Hidden:
			if ov.Visible() {
				ov.Hide()
				rend.Release()
			}
			dirty = false
			return
		}
		rend.SetScale(store.Get().Scale)
		rend.SetZoom(store.Get().Zoom)
		var sc render.Scene
		if frame.Screen == app.MenuScreen {
			sc = rend.Menu(frame.Menu)
		} else {
			sc = rend.Wheels(frame.Wheels, frame.Pad)
		}
		err := ov.Show(wl.Placement{W: sc.W, H: sc.H, Scale: store.Get().Scale, Anchor: sc.Anchor, Margin: sc.Margin}, sc.Img)
		switch err {
		case nil:
			dirty = false
			lastDraw = now
		case wl.ErrBusy: // both buffers are still with the compositor: next tick
		default:
			dirty = false
			warn("overlay: %v", err)
		}
	}
	apply := func(f app.Frame, now time.Time) (quit bool) {
		for _, s := range f.Strokes {
			if err := kb.Tap(s); err != nil {
				warn("typing: %v", err)
			}
		}
		if dev != nil && f.Grab != grabbed {
			if err := dev.Grab(f.Grab); err != nil {
				warn("%v", err)
			} else {
				grabbed = f.Grab
			}
		}
		prevScreen := frame.Screen
		frame = f
		if f.Screen == app.Hidden && prevScreen != app.Hidden {
			draw(now) // hiding is immediate
		} else if f.Screen != app.Hidden {
			dirty = true
		}
		return f.Quit
	}
	shutdown := func() {
		close(stop)
		if dev != nil {
			dev.Grab(false)
			dev.Close()
		}
		if err := core.Save(env.User); err != nil {
			log.Printf("saving what you typed: %v", err)
		}
		hb.stopping()
	}

	apply(core.Step(last, time.Now()), time.Now())
	for {
		select {
		case msg := <-padCh:
			now := time.Now()
			switch {
			case msg.dev != nil:
				dev, grabbed = msg.dev, false
				last = pad.State{}
				apply(core.Disconnect(now), now)
			case msg.gone:
				dev, grabbed = nil, false
				last = pad.State{}
				apply(core.Disconnect(now), now)
			default:
				last = msg.st
				if apply(core.Step(last, now), now) {
					shutdown()
					return
				}
			}
		case now := <-timer.C:
			if apply(core.Step(last, now), now) {
				shutdown()
				return
			}
		case <-tick.C:
			hb.ping()
		case <-saveTick.C:
			if err := core.Save(env.User); err != nil {
				warn("saving what you typed: %v", err)
			}
		case <-sigs:
			shutdown()
			return
		}
		now := time.Now()
		if dirty && now.Sub(lastDraw) >= frameEvery {
			draw(now)
		}
		// sleep until something needs us: a key repeat, the overlay lingering out, a pending redraw
		wait, ok := core.Wake(now)
		if dirty {
			due := frameEvery - now.Sub(lastDraw)
			if due < time.Millisecond {
				due = time.Millisecond
			}
			if !ok || due < wait {
				wait, ok = due, true
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		if ok {
			timer.Reset(wait)
		} else {
			timer.Reset(time.Hour)
		}
	}
}
