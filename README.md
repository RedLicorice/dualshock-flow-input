# Flow

The gamepad as a keyboard for the whole desktop. A systemd user service reads the DualSense (evdev), types into every
app through a virtual keyboard (uinput), and shows overlays through the compositor (Wayland layer-shell). One static Go
binary, no cgo, about 9 MB of RAM and no CPU while idle. The browser game in `../src` is a separate project.

## Using it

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

## Layout of the code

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

## Build, test, install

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

## What is verified, what is not

- Unit tests: engine, model, menu, app logic, pad codes (checked against the real DualSense), key codes (checked
  against `xkb/symbols/it`), uinput encoding.
- On this machine: the service starts, finds the pad, creates the virtual keyboard, and with a fake pad (uinput) the
  menu and both wheels appear on the real screen through layer-shell without taking focus.
- Not checked by a script: real typing into an app (the virtual keyboard's node is not readable without root).
