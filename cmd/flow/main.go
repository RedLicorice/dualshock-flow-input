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
	"reflect"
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
		var tr pad.Tracker
		buf := make([]byte, evdev.BufSize)
		for {
			evs, err := dev.Read(buf)
			if err != nil {
				break
			}
			for _, e := range evs {
				emit, resync := tr.Event(e.Type, e.Code, e.Value)
				if resync { // the kernel dropped events (we were too slow): ask the pad what is really held
					log.Printf("pad: events were dropped, resyncing")
					reloadFrom(dev, &tr.State)
					emit = true
				}
				if emit {
					out <- padMsg{st: tr.State}
				}
			}
		}
		dev.Close()
		out <- padMsg{gone: true}
		log.Printf("pad: gone")
	}
}

// drawLoop owns the overlay and the renderer: it shows the newest frame at most every frameEvery, skips a frame that
// would look the same as the last one drawn, and takes the overlay off the screen when stop closes.
func drawLoop(frames <-chan app.Frame, stop <-chan struct{}, done chan<- struct{}, store *config.Store, rend *render.Renderer) {
	var ov wl.Overlay
	defer close(done)
	defer ov.Close()
	var (
		frame     app.Frame
		shown     app.Frame // what is on screen (valid when haveShown)
		haveShown bool
		dirty     bool
		lastDraw  time.Time
		lastWarn  time.Time
	)
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	draw := func(now time.Time) {
		if frame.Screen == app.Hidden {
			if ov.Visible() {
				ov.Hide()
				rend.Release()
			}
			dirty, haveShown = false, false
			return
		}
		set := store.Get()
		rend.SetScale(set.Scale)
		rend.SetZoom(set.Zoom)
		var sc render.Scene
		if frame.Screen == app.MenuScreen {
			sc = rend.Menu(frame.Menu)
		} else {
			sc = rend.Wheels(frame.Wheels, frame.Pad)
		}
		err := ov.Show(wl.Placement{W: sc.W, H: sc.H, Scale: set.Scale, Anchor: sc.Anchor, Margin: sc.Margin}, sc.Img)
		switch err {
		case nil:
			dirty, lastDraw, shown, haveShown = false, now, frame, true
		case wl.ErrBusy: // both buffers are still with the compositor: next tick
		default:
			dirty = false
			if time.Since(lastWarn) > 10*time.Second {
				lastWarn = time.Now()
				log.Printf("overlay: %v", err)
			}
		}
	}
	for {
		select {
		case f := <-frames:
			frame = f
			switch {
			case f.Screen == app.Hidden:
				draw(time.Now()) // hiding is immediate
			case !haveShown || !reflect.DeepEqual(f, shown):
				dirty = true
			}
		case <-timer.C:
		case <-stop:
			return
		}
		now := time.Now()
		if dirty && now.Sub(lastDraw) >= frameEvery {
			draw(now)
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		if dirty {
			due := frameEvery - now.Sub(lastDraw)
			if due < time.Millisecond {
				due = time.Millisecond
			}
			timer.Reset(due)
		} else {
			timer.Reset(time.Hour)
		}
	}
}

// reloadFrom sets st from what the pad reports right now, after the kernel lost events.
func reloadFrom(dev *evdev.Device, st *pad.State) {
	bits, err := dev.KeyState()
	if err != nil {
		log.Printf("pad: reading the held buttons: %v", err)
		bits = make([]byte, 96) // nothing held is the safe guess: a stuck key is worse than a missed one
	}
	st.Reload(
		func(code uint16) bool { return int(code/8) < len(bits) && bits[code/8]&(1<<(code%8)) != 0 },
		func(code uint16) (int32, bool) {
			v, err := dev.AbsValue(code)
			return v, err == nil
		},
	)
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
		lastWarn time.Time
	)
	warn := func(format string, a ...any) {
		if time.Since(lastWarn) > 10*time.Second {
			lastWarn = time.Now()
			log.Printf(format, a...)
		}
	}
	// The picture is drawn on its own goroutine: talking to the compositor can take seconds (a busy or restarting
	// KWin), and the pad must never wait for it. Only the newest frame matters, so the channel holds one.
	frames := make(chan app.Frame, 1)
	drawn := make(chan struct{})
	go drawLoop(frames, stop, drawn, store, rend)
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
		f.Strokes = nil // typed: the picture does not need them
		select {
		case frames <- f:
		default: // an older frame is still waiting: replace it
			select {
			case <-frames:
			default:
			}
			select {
			case frames <- f:
			default:
			}
		}
		return f.Quit
	}
	shutdown := func() {
		close(stop)
		select { // let the overlay come off the screen
		case <-drawn:
		case <-time.After(time.Second):
		}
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
		// sleep until something needs us: a key repeat or the overlay lingering out
		wait, ok := core.Wake(time.Now())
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
