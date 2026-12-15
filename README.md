<div align="center">

# 🎮 DualShock Flow Input

### Type anywhere on your Linux desktop with a PlayStation controller. No keyboard needed.

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-only-FCC624?logo=linux&logoColor=black)
![Wayland](https://img.shields.io/badge/Wayland-layer--shell-FFBC00?logo=wayland&logoColor=black)
![No cgo](https://img.shields.io/badge/cgo-none-success)
![RAM](https://img.shields.io/badge/RAM-~9%20MB-blueviolet)
![PlayStation](https://img.shields.io/badge/DualSense-ready-003791?logo=playstation&logoColor=white)

<img src="docs/img/wheels.png" alt="Flow's letter wheel and word wheel over a text field" width="820">

*Left stick: the 8 likeliest next letters. Right stick: the words that finish what you started.*

</div>

---

## ✨ Why Flow

- ⌨️ **Types into every app.** Flow is a virtual keyboard (uinput), so terminals, browsers, editors and chats all just work.
- 🧠 **Predicts as you go.** A compact Italian language model puts the likeliest letters and words under your thumbs, and a
  small user layer learns your own vocabulary while you type.
- 🪶 **Featherweight.** One static Go binary with no cgo. It uses about 9 MB of RAM and no CPU while idle.
- 🖼️ **Native overlays.** The wheels and the menu are drawn through Wayland layer-shell, on top of everything, without
  stealing focus.
- 🎯 **Game mode included.** Press PS: the pad goes back to your games and Steam, and Flow only listens for the next PS.
- 🛡️ **Runs as a systemd user service** with a watchdog, so a hang can never leave your controller grabbed.

<div align="center">
<img src="docs/img/wheels-words.png" alt="Word wheel after a word" width="400">
<img src="docs/img/menu.png" alt="The PS-button menu" width="300">
</div>

## 🚀 Quick start

```bash
git clone https://github.com/RedLicorice/dualshock-flow-input
cd dualshock-flow-input
deploy/install.sh "/path/to/a/book.epub"   # build, install the user service, train the model on a text you own
systemctl --user start flow
```

Needs Go 1.26+, a Wayland compositor with `zwlr_layer_shell_v1` (KDE Plasma, Sway, Hyprland...) and write access to
`/dev/uinput`.

## 🕹️ Controls

`systemctl --user start flow` (stop: `stop`; at login: `enable`). The PS button opens the menu from any mode.

| Mode | The pad is |
|---|---|
| Game | free: games and Steam see it. Flow only watches for the PS button. |
| Flow | taken exclusively and types. |

| Input (Flow mode) | Does |
|---|---|
| Left stick, push and let go | types the letter in that direction. The wheel shows the 8 likeliest letters after what you typed; each keeps its direction when it can |
| Right stick, push and let go | takes the word in that direction (rest of the word + space). Right after a word the wheel shows the words that follow |
| L1 / L2 held (any stick) | next pages of letters (9-16, 17-24, 25-32) or words |
| R1 held | left wheel = `. , ? ! ' : ; -`; with L1 brackets, with L2 `" / \ _ @ # & *` |
| R2 held | left wheel = digits; with L1 `9 0 + - * / = %`, with L2 `$ € £ ^ ~ \| ` °` |
| R1 + R2 held | left wheel = your shortcuts (`macros` in settings.json: ctrl+c, alt+tab, ...) |
| Cross / Square | space / enter |
| Circle | backspace (hold repeats). Right after a word it takes the whole word back |
| Triangle | shift for the next letter. Capitals also come after `. ? !` and a new line |
| D-pad | arrows (hold repeats); with L1: Home, End, PgUp, PgDn |
| Share / Options | Esc / Tab |
| L3 | Ctrl for the next key |

Punctuation takes the space the last word left and adds its own ("ciao ." -> "ciao. "). Switch it off in the menu.

## 🧩 Layout of the code

| Path | What |
|---|---|
| `cmd/flow` | the daemon: pad watcher, main loop, overlay scheduling, systemd notify/watchdog. `flow -png DIR` draws sample overlays |
| `cmd/flowtrain` | builds the Italian model from your texts (`.epub`, `.txt`). `flowtrain -eval text` measures it on held-out text |
| `internal/app` | decisions without devices: PS menu, mode, what to grab, what to show. `Step(padState) -> Frame` |
| `internal/engine` | the input brain: gestures, wheels, typing context, smart spacing, repeats. Pure |
| `internal/model` | letters and words from sorted arrays (a few MB) + a user layer that learns what you type |
| `internal/menu` | the menu list and its pad navigation |
| `internal/render` | the overlays, drawn with fogleman/gg in the thinboard look of lpc-mmorpg |
| `internal/wl` | a small Wayland client (wire protocol by hand): layer-shell overlay, shm buffers |
| `internal/{pad,evdev,keys,uinput}` | pad state from evdev events, the device, the keyboard layouts (it, us), the virtual keyboard |
| `internal/config` | `Env` (paths, names: environment, `FLOW_*`) and `Settings` (JSON, edited by the menu) |
| `deploy` | unit template, env example, `install.sh` |

Places and names are configuration, never hard-coded: see `deploy/flow.env.example` (`~/.config/flow/flow.env`).

## 🔧 Build, test, install

```
go test ./...
deploy/install.sh "/path/to/book.epub"     # builds, installs the unit (stopped), trains the model
```

The model is derived from your own texts and lives in `~/.local/share/flow/` (the texts are never copied).

### Your own vocabulary

```
deploy/sessions-text.py                    # your messages from the OpenCode database -> FLOW_VOCAB (default ~/.local/share/flow/vocab.txt, mode 0600)
systemctl --user stop flow                 # the daemon rewrites the user layer when it quits
go run ./cmd/flowtrain -user "$HOME/.local/share/flow/vocab.txt"
systemctl --user start flow
```

Words and word pairs you wrote at least twice go into the user layer (`FLOW_USER`), which outranks the book. It adds to
what is there: run it once, or from a fresh user file. `vocab.txt` holds your own words; keep it out of every repo.
Known gap: an English contraction splits at the apostrophe (`can't` is `can'` then `t`), like an Italian elision.

## ✅ What is verified, what is not

- Unit tests: engine, model, menu, app logic, pad codes (checked against the real DualSense), key codes (checked
  against `xkb/symbols/it`), uinput encoding.
- On this machine: the service starts, finds the pad, creates the virtual keyboard, and with a fake pad (uinput) the
  menu and both wheels appear on the real screen through layer-shell without taking focus.
- Not checked by a script: real typing into an app (the virtual keyboard's node is not readable without root).
