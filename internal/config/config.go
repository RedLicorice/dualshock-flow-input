// Package config holds Flow's two kinds of settings: where things are (environment, set once by the service unit) and
// how the input behaves (a JSON file the menu edits at run time).
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Env is every path and device name. Nothing here is hard-coded in the code that uses it: it comes from the
// environment (FLOW_*), with XDG defaults for the files Flow owns.
type Env struct {
	PadName   string // exact evdev name of the gamepad
	Uinput    string // the uinput node
	Settings  string // settings JSON (the menu writes it)
	Model     string // language model built by flowtrain
	User      string // what Flow learned from what you type
	FontSans  string // TTF files; empty means ask fontconfig
	FontBold  string
	FontTitle string
}

func xdg(envVar, fallbackRel string) string {
	if v := os.Getenv(envVar); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, fallbackRel)
}

func get(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// FromEnv reads the environment.
func FromEnv() Env {
	cfg := xdg("XDG_CONFIG_HOME", ".config")
	data := xdg("XDG_DATA_HOME", ".local/share")
	return Env{
		PadName:   get("FLOW_PAD_NAME", "DualSense Wireless Controller"),
		Uinput:    get("FLOW_UINPUT", "/dev/uinput"),
		Settings:  get("FLOW_SETTINGS", filepath.Join(cfg, "flow", "settings.json")),
		Model:     get("FLOW_MODEL", filepath.Join(data, "flow", "model.gob")),
		User:      get("FLOW_USER", filepath.Join(data, "flow", "user.json")),
		FontSans:  os.Getenv("FLOW_FONT"),
		FontBold:  os.Getenv("FLOW_FONT_BOLD"),
		FontTitle: os.Getenv("FLOW_FONT_TITLE"),
	}
}

// Mode is what the pad does right now.
type Mode string

const (
	ModeGame Mode = "game" // the pad is free: games and Steam see it
	ModeFlow Mode = "flow" // the pad is taken and types
)

// Settings is the behaviour the menu edits. All access goes through Get/Update so the menu, the engine and the
// overlay (separate goroutines in the daemon) never race.
type Settings struct {
	Mode       Mode      `json:"mode"`
	Layout     string    `json:"layout"`      // keyboard layout of the desktop: it, us
	AutoCap    bool      `json:"auto_cap"`    // capital after . ? ! and a new line
	SmartSpace bool      `json:"smart_space"` // space after punctuation, none before it
	Press      float64   `json:"press"`       // stick deflection that starts a gesture
	Release    float64   `json:"release"`     // stick deflection that ends it (the letter is typed here)
	Overlay    string    `json:"overlay"`     // "auto": wheels show while you use them; "off"
	Scale      int       `json:"scale"`       // render scale of the overlay: 1 or 2 (2 is sharp on HiDPI)
	Zoom       float64   `json:"zoom"`        // size of the overlay: 0.7 small, 0.85 medium, 1 large
	Macros     [8]string `json:"macros"`      // the macro page: R1+R2 and the left stick, clockwise from up
}

// Default is what a fresh install starts with.
func Default() Settings {
	return Settings{
		Mode: ModeGame, Layout: "it", AutoCap: true, SmartSpace: true,
		Press: 0.65, Release: 0.30, Overlay: "auto", Scale: 2, Zoom: 0.85,
		Macros: [8]string{"ctrl+c", "ctrl+v", "ctrl+x", "ctrl+z", "ctrl+a", "alt+tab", "ctrl+s", "super"},
	}
}

// Store is Settings plus its file.
type Store struct {
	mu   sync.Mutex
	path string
	s    Settings
}

// Load reads the file; a missing or broken file gives the defaults (a broken one is left alone until the next save).
func Load(path string) *Store {
	st := &Store{path: path, s: Default()}
	if raw, err := os.ReadFile(path); err == nil {
		var s Settings
		s = Default()
		if json.Unmarshal(raw, &s) == nil {
			st.s = s.sane()
		}
	}
	return st
}

func (s Settings) sane() Settings {
	d := Default()
	if s.Mode != ModeFlow && s.Mode != ModeGame {
		s.Mode = d.Mode
	}
	if s.Layout == "" {
		s.Layout = d.Layout
	}
	if s.Press < 0.3 || s.Press > 0.95 {
		s.Press = d.Press
	}
	if s.Release < 0.1 || s.Release >= s.Press {
		s.Release = d.Release
	}
	if s.Zoom < 0.5 || s.Zoom > 1.5 {
		s.Zoom = d.Zoom
	}
	if s.Scale != 1 && s.Scale != 2 {
		s.Scale = d.Scale
	}
	if s.Overlay != "auto" && s.Overlay != "off" {
		s.Overlay = d.Overlay
	}
	return s
}

// Get returns a copy.
func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

// Update changes the settings and writes the file.
func (st *Store) Update(f func(*Settings)) error {
	st.mu.Lock()
	f(&st.s)
	st.s = st.s.sane()
	s := st.s
	st.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(st.path), 0o755); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(s, "", "  ")
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}
