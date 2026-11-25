# Building GoaTTY from zero

The route for building GoaTTY from an empty folder: what to learn, in what
order to build, how to check each step, and the traps on the way. It ties
together the other documents:

| Document                                     | Read it for                                             |
| -------------------------------------------- | ------------------------------------------------------- |
| [VISION.md](VISION.md)                       | what GoaTTY is, its design rules, the tasks and gates   |
| [SERVER_API_GUIDE.md](SERVER_API_GUIDE.md)   | PTY, emulator, event loop, protocol, MCP, persistence   |
| [WINDOW_API_GUIDE.md](WINDOW_API_GUIDE.md)     | the Gio window: drawing, text, input, overlays          |
| [DOCUMENTATION.md](DOCUMENTATION.md)         | the finished behaviour, and every config option         |

---

## 1. What you need to know first

You can build GoaTTY knowing Go well and the rest roughly. Learn each topic
when its step comes up; the order below matches the build route.

| Topic                                    | Why GoaTTY needs it                                              | Where to learn it                                                                                                                                                                              |
| ---------------------------------------- | ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Go concurrency                           | the server is one event loop fed by goroutines                   | [Go Concurrency Patterns](https://go.dev/talks/2012/concurrency.slide), [Share memory by communicating](https://go.dev/blog/codelab-share), `go test -race`                                     |
| How terminals work                       | PTYs, sessions, job control, SIGHUP, SIGWINCH                    | [The TTY demystified](https://www.linusakesson.net/programming/tty/)                                                                                                                           |
| Escape sequences                         | what the emulator parses and what keys must become               | [XTerm control sequences](https://invisible-island.net/xterm/ctlseqs/ctlseqs.html)                                                                                                             |
| The kitty protocols                      | modern key encoding; images                                      | [keyboard protocol](https://sw.kovidgoyal.net/kitty/keyboard-protocol/), [graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/)                                               |
| Semantic prompts (OSC 133)               | transcripts cut commands out of the shell exactly                | [the semantic prompts proposal](https://gitlab.freedesktop.org/Per_Bothner/specifications/blob/master/proposals/semantic-prompts.md)                                                           |
| Wayland basics                           | app ids, the clipboard, input methods                            | [The Wayland Protocol](https://wayland-book.com) (chapters on surfaces, seats and data devices)                                                                                                |
| Gio                                      | the window: immediate-mode drawing, events, text                 | [Get started](https://gioui.org/doc/learn/get-started), [Architecture](https://gioui.org/doc/architecture), `gioui.org/example`                                                               |
| MCP                                      | the tools agents call                                            | [MCP specification](https://modelcontextprotocol.io/specification), [Go SDK](https://github.com/modelcontextprotocol/go-sdk) and its examples                                                  |
| Hyprland IPC                             | workspaces, silent windows, focus                                | [Hyprland wiki](https://wiki.hypr.land/) (Dispatchers, Window Rules, `hyprctl`)                                                                                                                |
| Coding agents' hooks                     | exact agent states and resume ids                                | each agent's docs: Claude Code hooks (`~/.claude/settings.json`), Codex hooks, Pi extensions, OpenCode plugins                                                                                 |
| The Elm architecture (optional)          | only for in-process Bubble Tea screens                           | [the Elm guide](https://guide.elm-lang.org/architecture/), [Bubble Tea](https://github.com/charmbracelet/bubbletea) (use v2: `charm.land/bubbletea/v2`; most tutorials are v1)                 |

**Projects worth reading:** [TUIOS](https://github.com/Gaurav-Gosain/tuios)
(Go, the same emulator, PTY handling), kitty (key handling, graphics), tmux
(sessions, attach, the smallest-client rule) and btop (the dialog style).

**Machine setup** (Arch): `go`, `gcc` (cgo), `wayland`, `libxkbcommon`,
`mesa` (EGL), `vulkan-headers` for the Vulkan build, `wl-clipboard`,
`libnotify`, `fontconfig`, `ttf-firacode-nerd`, `noto-fonts-emoji`. Develop
with `go test` and headless screenshots; open real windows only for the gates.

---

## 2. The build route

Each step builds on the last and ends with a check you can run. The task ids
are VISION §7's.

### Step 1: a terminal in a test (tasks 1.2, 1.3)

Build `internal/pane`: start `$SHELL` on a PTY, feed its output to
`tuios.dev/vt`, copy the emulator's replies back. Put the emulator behind
`internal/emu` and define GoaTTY's own `grid.Screen` straight away; every
later layer speaks `grid`, never `vt`.

*Check:* a test writes `printf 'hi\n'` and finds `hi` in the screen's cells.
*Read:* SERVER_API_GUIDE §0–3.

### Step 2: a window that draws a grid (tasks 1.4, 1.5, 1.7)

A Gio window that draws a `grid.Screen` from a local pane: measure the cell
from the font, compute columns and rows, resize the pane, draw backgrounds,
text runs and the cursor. Redraw only when the pane says something changed.

*Check:* `ls --color` looks right; `yes` doesn't freeze the window; a headless
screenshot test renders a known screen. *Read:* WINDOW_API_GUIDE §1–3, §10.

### Step 3: input, selection, clipboard (tasks 1.6, 1.9–1.11)

Keys (the printable text from `EditEvent`, the rest from `key.Event`), the
legacy encoder plus `vt.EncodePaneKey`, mouse reporting, selection, copy on
select, safe paste, the Ctrl+Shift shortcut table from config.

*Check:* arrows and Ctrl+C in vim; a selected wrapped line copies as one line;
pasting `ESC[201~; echo injected` runs nothing. *Read:* WINDOW_API_GUIDE §6–7,
SERVER_API_GUIDE §2.3.

### Step 4: draw everything a TUI throws at you (tasks 1.12, R.6, R.7)

Box drawing, blocks and braille as shapes; the font fallback list; colour
emoji bitmaps; ligatures; underline styles; then images.

*Check:* btop's and Claude Code's borders join; `->` joins; 🐐 is colour;
`kitten icat` shows a picture that scrolls. **Gate 1.13.** *Read:*
WINDOW_API_GUIDE §3–5.

### Step 5: the server (tasks 2.1–2.7)

Move panes into `goatty server`: the event loop, the Unix socket, the protocol,
frames as diffs, attach and detach, the window starting the server, several
windows per session with the smallest-window rule. The window now draws a
`client.Remote` instead of a local pane; nothing else in it changes.

*Check:* start `htop`, close the window, `goatty attach`: same PID. **Gate 2.7.**
*Read:* SERVER_API_GUIDE §5–6.

### Step 6: sessions you can find again (tasks 3.1–3.9)

Names and letters, `last_touched_at`, the overlay style (one `boxScreen` for
every menu, dialog and prompt), the session menu with live rows, auto mode,
the CLI, the status line, switching with swap, window titles, Hyprland
workspaces (with the Lua-config fallback).

*Check:* three `SUPER+Enter` windows come back as the same three sessions.
**Gate 3.9.** *Read:* WINDOW_API_GUIDE §8, SERVER_API_GUIDE §13.

### Step 7: agents can drive (tasks 4.1–4.6)

The MCP server on the event loop's bridge, caller identity, the token, the
first four tools.

*Check:* the MCP Inspector lists the tools; Claude Code reads another
session's screen and runs a command there. **Gate 4.6.** *Read:*
SERVER_API_GUIDE §7.

### Step 8: helper panes (tasks 5.1–5.5)

A layout that splits one session's area into the main terminal and helpers
(down or right, with a blank row and a rule), focus between panes,
`open_input_pane`, `max_helpers`.

*Check:* an agent runs `sudo true`; you type the password; the agent gets
exit 0; `rg` finds the password nowhere. **Gate 5.5.**

### Step 9: transcripts and states (tasks 6.1–6.10)

OSC 133 shell integration, the transcript writer, agent turns from Claude
Code's JSONL, redaction, `goatty log`, `report-state` and hooks, screen states
from the bottom rows, notifications (silent in tests).

*Check:* ten minutes of a shell and Claude Code: entries and states are right
throughout, and only real approval prompts show `blocked`. **Gate 6.10.**
*Read:* SERVER_API_GUIDE §11–12, §14.

### Step 10: orchestration (tasks 7.1–7.15)

The orchestrator dialog, skills, tags and profiles, subtag enforcement,
`spawn_agent` (wait until the agent drew and is idle, answer its trust prompt,
then send the first prompt), reports and follow-ups, specialists as tabs,
windows or hidden, limits, and ending specialists with their orchestrator.

*Check:* an orchestrator runs two specialists of different subtags; each sees
only its skills; both report back. **Gate 7.15.** *Read:* SERVER_API_GUIDE §9,
§12.

### Step 11: surviving reboots (tasks 8.1–8.10)

`session.json`, coloured and redacted scrollback snapshots, sleeping sessions,
per-session history, the relaunch policy, trust on resume, orchestrators
coming back whole, workspaces restored.

*Check:* reboot; shells come back with coloured scrollback, Claude Code
conversations continue, `nvim` reopens, `htop` doesn't. **Gate 8.10.**
*Read:* SERVER_API_GUIDE §10.

### Step 12: release (R.1–R.9)

The complete config with `docs/config.example.toml` and its two tests, clean
shutdown, window resilience (§9 of the window guide), CI, packaging, docs.

*Check:* fresh Arch → `yay -S goatty-bin` → the run-through, twice.

---

## 3. How to test what you can't see

- **Fake programs.** A ten-line Python script that prints Claude Code's trust
  dialog (cursor on *No*) or a numbered approval menu tests prompt answering
  and state detection without a real agent. Start agents with a slow command
  (`sleep 3; claude`) to test what happens while they start.
- **Headless screenshots.** `GOATTY_SHOT=/tmp/s.png go test -tags headless
  -run Screenshot ./internal/window`, with `GOATTY_SHOT_CMD`, `_MENU`,
  `_DIALOG`, `_PROMPT`, `_TABS` and `_FONT` to choose what to draw. Look at
  the PNG.
- **Real servers in tests.** `server.New` with a temporary state folder and
  socket, a real shell, and `waitFor(condition, 15 s)` helpers; never sleep a
  fixed time.
- **`make check` before every commit:** build, vet for both renderers, gofmt,
  `go test -race`, `go mod tidy`.
- **One commit, one buildable step.** Every commit compiles and passes on its
  own.

---

## 4. Traps, and what avoids them

| Trap                                                                | Avoid it with                                                                |
| ------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| Sessions changed from several goroutines                            | one event loop; everything else posts functions                              |
| Programs hang on start                                              | copy the emulator's replies back to the PTY from day one                     |
| Agents ignore keys                                                  | the kitty keyboard protocol through `vt.EncodePaneKey`                       |
| Status updates lost                                                 | version counters, not booleans, for "changed since sent"                     |
| Agents shown `blocked` while answering                              | read only the bottom rows; require a real choice; let hooks win              |
| Specialists stuck at "trust this folder?"                           | recognise the dialog and press arrows to *Yes*, then Enter                   |
| The first prompt half-typed                                         | wait until the agent drew and is idle                                        |
| Windows closing when switching sessions                             | install the new terminal before releasing the old one                        |
| Windows vanishing under fast tiling                                 | recover around `e.Frame` and reopen on the same session                      |
| Borders with gaps                                                   | draw box characters yourself                                                 |
| Desktop flooded with notifications by tests                         | a silent notifier whenever `testing.Testing()`                               |
| Docs drifting from the code                                         | one example config file, compared with the code by tests                     |
| A secret scanner flagging the repo                                  | build fake tokens from pieces in tests                                       |
| Hyprland with a Lua config refusing dispatches                      | retry as `hl.dsp.exec_raw("…")`                                              |
