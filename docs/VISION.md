# GoATTY Vision

> GoATTY is a **terminal emulator** for coding agents, written in Go: native
> Wayland windows, each attached to a session that a **session server** keeps
> alive, built to live in Hyprland tiles rather than to replace them. An
> **orchestrator** agent delegates work to **specialist** agents, each with its
> own skills, and every terminal keeps a searchable transcript.

This is the design: what GoATTY is, how it is built, and the order it is
built in. The user guide is [DOCUMENTATION.md](DOCUMENTATION.md); the API
guides are [SERVER_API_GUIDE.md](SERVER_API_GUIDE.md) (everything behind the
socket) and [WINDOW_API_GUIDE.md](WINDOW_API_GUIDE.md) (the window);
[LEARNING.md](LEARNING.md) is the route for building it from zero.

---

## 1. What GoATTY is

GoATTY is a terminal emulator for running and managing coding agents (Claude
Code, Codex, AGY, Pi, OpenCode). You launch it from Hyprland like kitty or
ghostty; there is no other terminal in between. It has four jobs:

1. **Keep sessions alive.** A background server owns the shells and agents, so
   closing a window never kills an agent mid-task.
2. **Resume anywhere.** A new window asks the server what is running and picks
   up any session, the way `claude --resume` picks up a conversation; after a
   reboot, sessions come back from disk.
3. **Orchestrate specialists.** Orchestrator agents delegate tasks to
   specialist agents, each in its own sub-session with its own skills.
4. **Remember everything.** Every terminal writes a transcript of
   `<prompt>`/`<result>` entries, with secrets censored, so agents can catch up
   on what happened.

### What makes it different

Multiplexers (tmux, zellij) assume they **are** the window manager: they split
one big terminal into panes. On Hyprland the compositor already tiles windows,
and does it better. GoATTY turns this around:

| Multiplexer way                   | GoATTY way                                                 |
| --------------------------------- | ---------------------------------------------------------- |
| One terminal window, many panes   | Many Hyprland windows, **one session each**                |
| Split with a prefix key           | Split with Hyprland (`SUPER+Enter`, dwindle/master)        |
| Chrome: tab bar, sidebar, borders | **Compact**: the terminal plus one status line             |
| Detach is an advanced feature     | Detach is the default: closing a window detaches           |
| Panes for everything              | Panes only for **interactive input** (passwords, prompts)  |
| Runs inside another terminal      | **Is** the terminal: its own window, keys, clipboard, GPU |

---

## 2. Concepts

```
goatty server
├── ★ session "api-work" (A)          orchestrator · claude   (Hyprland WS 1)
│   ├── ◆ sub-session "A2"             specialist ui-builder · codex
│   │   └── ▫ helper: sudo pacman -S go
│   └── ◆ sub-session "A3"             specialist go-tester · claude
├── ★ session "B1"                    orchestrator · codex    (Hyprland WS 3)
├── session "notes" (C)                free · nvim
└── session "D1"                       free · claude (a free agent)
```

| Term             | Meaning                                                                                                                                                                      |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Server**       | The `goatty server` daemon. Owns every terminal, agent and transcript, and the MCP server. One per user.                                                                      |
| **Window**       | A native Wayland window showing one session. A client of the server: closing it detaches.                                                                                    |
| **Session**      | A terminal you can come back to. It **starts as a shell** and holds **at most one agent**. An **orchestrator session** owns sub-sessions; a **free session** runs anything. |
| **Sub-session**  | A specialist's terminal, a child of an orchestrator session. Never attached on its own: it opens, resumes and closes with its parent.                                       |
| **Helper pane**  | A small split inside a session's window, **only for interactive input**: `sudo`, SSH passwords, y/n prompts. Never hosts an agent.                                         |
| **Agent**        | A coding agent process: Claude Code, Codex, AGY, Pi or OpenCode.                                                                                                             |
| **Orchestrator** | An agent allowed to spawn specialists; it manages only its own.                                                                                                              |
| **Free agent**   | An agent that is neither orchestrator nor specialist. It can be promoted.                                                                                                    |
| **Specialist**   | An agent in a sub-session, started from a profile, loading only skills of its subtag. Cannot spawn agents.                                                                   |
| **Skill**        | A folder with a `SKILL.md` in plain Claude Code format; GoATTY gives it subtags in `skills.yaml`.                                                                            |
| **Transcript**   | The `<prompt>`/`<result>` log each session and sub-session writes.                                                                                                           |

**Rules:**

- Sessions open terminals, not agents. A session becomes an **agent session**
  when an agent is launched in it (detected from the terminal's foreground
  process) and goes back to a shell when the agent exits. Only sub-sessions
  start with an agent, launched for the orchestrator.
- One agent per session or sub-session.
- Any number of orchestrators, each with its own specialists, within optional
  limits.

**Names.** Each new session gets the next free letter, and GoATTY asks for a
name with a default filled in (`A1`, `B1`, …): Enter keeps it, typing replaces
it. Sub-sessions are named with their parent's letter (`A2`, `A3`, …) and
shown with their profile (`A2 · ui-builder`), never asked. Renaming keeps the
letter; after `Z` come `AA`, `AB`, …. Auto mode never asks (`goatty --auto`);
`goatty --auto-with-naming` does.

---

## 3. The pillars

### 3.1 A terminal emulator of its own

**Goal:** GoATTY **is** your terminal. Hyprland launches `goatty` directly.

```
 GoATTY window (Gio, native Wayland)               goatty server (daemon)
 ┌───────────────────────────────────┐  frames:  ┌───────────────────────────────┐
 │ renderer: cells, fonts, cursor,   │◄─ changed ─│ PTY + emulator (tuios.dev/vt) │
 │ box drawing, images               │   cells    │ per session and sub-session   │
 │ input: keys, mouse, IME,          │─► keys, ──►│                               │
 │ selection, clipboard              │   paste,   │ MCP · skills · transcripts ·  │
 │ overlays: menus, dialogs, prompts │   resize   │ agent states · persistence    │
 │ status line, tabs                 │            └───────────────────────────────┘
 └───────────────────────────────────┘
```

What a window does:

- **Draws the cells itself.** The server's emulator keeps the screen; the
  window draws it with real fonts at its pixel size: colours, bold and italic,
  underline styles, wide characters, ligatures, colour emoji and cursor shapes.
  Box-drawing, block and braille characters are drawn as shapes, not glyphs, so
  borders join seamlessly whatever the font. The window turns its size into
  columns and rows for the PTY.
- **Shows images** sent with the kitty graphics protocol or sixel
  (`kitten icat`), scrolling with the text.
- **Owns all input:** keys (legacy encoding and the kitty keyboard protocol),
  mouse, input methods, selection and the Wayland clipboard. GoATTY's own
  shortcuts are Ctrl+Shift combinations, like kitty's (§3.10).
- **Draws GoATTY's own UI as overlays** on top of the terminal: the session
  menu, help, the orchestrator dialog, name prompts and the skill checklist.
  They share one look, a rounded box with a title in its top border, in the
  style of btop's dialogs, and the terminal stays visible around them.
- **Survives its GPU.** A window that loses its GPU device (some Vulkan
  drivers do while a tiling compositor resizes it many times a second) reopens
  on the same session instead of vanishing, and says why in `window.log`.
- **Has its own class**, `goatty`, and a title per session
  (`goatty: api-work`), so binds and window rules can find it.

Everything visible is configurable in `[font]`, `[window]` and `[colors]`
([DOCUMENTATION.md §12](DOCUMENTATION.md#12-configuration)). The default font
is **FiraCode Nerd Font Mono**: ligatures and the icons prompt themes and `lsd`
use. Characters it lacks fall back to the emoji font, then to symbol, CJK and
mono fonts.

**Building blocks:**

| Need                              | Library                                                                 |
| --------------------------------- | ----------------------------------------------------------------------- |
| Window, drawing, input, clipboard | **Gio** (`gioui.org` v0.10.3)                                           |
| Fonts: loading, shaping, fallback | Gio's text stack (go-text/typesetting), `fc-match` to resolve families |
| Images                            | parsed by `tuios.dev/vt` (kitty graphics, sixel); drawn by the window   |
| Primary selection                 | `wl-copy --primary` / `wl-paste --primary` (Gio has no primary)         |

**Why Gio.** The toolkit has to be a real Wayland client. Gio and Ebitengine
were compared with the same spike (a grid of monospace cells, key logging,
copying a row):

| Criterion     | Gio                                                                     | Ebitengine                                     |
| ------------- | ----------------------------------------------------------------------- | ---------------------------------------------- |
| Wayland       | **native** (xdg-shell); `app.ID = "goatty"` is the class Hyprland sees  | X11 only (GLFW), so XWayland on Hyprland       |
| Clipboard     | `clipboard.WriteCmd` / `ReadCmd` over `wl_data_device`                  | none                                           |
| Input methods | `zwp_text_input_v3`; composed text arrives as `key.EditEvent`           | through X11                                    |
| Redraw        | on demand (`FrameEvent` after `Invalidate`)                             | a game loop at a fixed tick                    |
| Text          | go-text/typesetting, with font fallback across a list of families       | the same library                               |

**Two builds, one renderer each.** Gio draws with OpenGL (EGL) or Vulkan, and
with both compiled in it tries OpenGL first on Wayland. So `make vulkan`
builds with `-tags noopengl` (needs `vulkan-headers`) and `make opengl` with
`-tags novulkan`. Both need cgo and the Wayland, EGL and xkbcommon headers.

### 3.2 Compact and Hyprland-native

**Goal:** a GoATTY window feels like a plain terminal that never loses its
state.

- **Compact:** the session fills the window, plus **one status line** (session
  name, agent state, windows attached, short messages like `copied 42 chars`).
  A tab row appears only when an orchestrator shows its specialists as tabs
  (§3.5), and a helper pane only while one is open (§3.6).
- **One window per session.** Hyprland tiles the windows; GoATTY splits a
  window only for a helper pane.
- **Titles name what's inside:** `goatty: api-work`, and
  `goatty: api-work › A3 · go-tester` for a specialist's own window.
- **Specialists' windows open on their orchestrator's workspace, silently.**
  If you watch a video on workspace 2 while the orchestrator works on
  workspace 1, a new specialist window opens on workspace 1 without taking
  focus. GoATTY finds the workspace with `hyprctl clients -j` (by PID or
  title) and opens the window with an exec rule:

  ```sh
  hyprctl dispatch exec "[workspace 1 silent] goatty attach api-work --sub A3"
  ```

  A Hyprland config written in Lua refuses that classic line; GoATTY then
  sends the same line through `hl.dsp.exec_raw("…")` and keeps using that form.
- **Binds** (documented, not required):

  ```ini
  bind = SUPER, Return,       exec, goatty --auto   # resume the last session
  bind = SUPER SHIFT, Return, exec, goatty          # pick a session
  bind = SUPER ALT, Return,   exec, goatty new      # always a new session
  ```

### 3.3 Session resume

**Goal:** `claude --resume`, but for terminals.

| Level           | When                                                    | What comes back                                                                                         |
| --------------- | ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| **Live resume** | the server still runs (window closed or crashed)        | everything: the same processes, screen, scrollback and agents mid-task                                  |
| **Cold resume** | after a reboot or a server restart                      | the session tree, names, folders, workspaces, transcripts, the coloured scrollback; agents and editors relaunched |

Each session records `id`, `letter`, `name`, `kind`, `cwd`, `command`,
`agent` and its own session id, `created_at`, `last_touched_at`, state,
attached windows, font size, workspace and its sub-sessions.

**"Last touched" is human activity only:** keystrokes, pastes and Enter from a
person. Resizes don't count (Hyprland re-tiles every window whenever one opens
or closes), and neither do agent output or an orchestrator's prompts.

**Cold resume brings back shells, not programs:**

| What was running | What GoATTY does                                                                                                                       |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| a shell          | a fresh shell in the same folder, the old scrollback **in its colours** above a `── resumed <date> ──` line, and the session's history |
| a coding agent   | relaunched with **its own resume command** (`claude --resume <id>`); the task is not sent again                                        |
| an editor        | relaunched with the same command line (`nvim main.go`)                                                                                 |
| anything else    | **not restarted**; a note says `── "htop" was running before the reboot; not restarted ──`                                            |

A program running before a reboot may be why you rebooted, so only agents and
editors (`[resume] relaunch_editors`) come back by themselves.

**A resumed agent is in a folder it already trusted.** Agents that ask
"trust this folder?" on start (Claude Code does) get yes from GoATTY on
resume (`[resume] trust_folders`, on by default).

**An orchestrator resumes whole:** attaching to it brings back every
specialist, each agent resumed. Sub-sessions are never picked on their own.

### 3.4 Client/server architecture

**Goal:** the server owns state; windows are thin and disposable.

```
 Hyprland window 1        Hyprland window 2        an agent in any session
 ┌────────────────┐       ┌────────────────┐       ┌──────────────────┐
 │ GoATTY window  │       │ GoATTY window  │       │  MCP tool calls  │
 └───────┬────────┘       └───────┬────────┘       └────────┬─────────┘
         │ Unix socket (JSON lines)│                         │ HTTP (MCP)
         ▼                         ▼                         ▼
 ┌──────────────────────────────────────────────────────────────────────┐
 │ goatty server: one event loop owns every session                     │
 │  sessions ─► sub-sessions ─► panes ─► PTY + terminal emulator         │
 │  MCP · skills · agent states · transcripts · persistence · Hyprland  │
 └──────────────────────────────────────────────────────────────────────┘
```

**Startup:**

```
$ goatty
  ├─ connect to $XDG_RUNTIME_DIR/goatty/goatty.sock
  │    └─ no server? → start `goatty server` (setsid), retry
  ├─ no sessions       → create one, ask its name (not in auto mode)
  ├─ --auto            → the most recently touched session that NO window
  │                      shows; none? → create one, named automatically
  └─ manual (default)  → the session menu
```

```
╭─ Which session do you want to resume? ───────────────╮
│ ▸ ★ api-work        claude   working   2 min ago      │
│       ◆ A2 · ui-builder   codex    idle               │
│     ● notes         nvim     idle      1 h ago        │
│     ◌ D1            claude   sleeping  3 h ago        │
│   + new session                                       │
╰───────────────────────────────────────────────────────╯
```

`★` orchestrator, `◆` its specialists (information only), `●` shown in
another window, `◌` sleeping (saved before a reboot).

**Auto mode never puts one session in two windows.** In Hyprland you open a
second window to work on something else, so auto mode skips sessions that are
already shown. The menu lists them (`●`) for when you do want two windows on
one session.

**Switching.** Ctrl+Shift+S opens the same menu over the current session; its
rows stay live while it is open. Switching to a session that another window
shows **swaps** the two windows' sessions, so each window still shows one
(`[window] swap_on_switch`, on by default). The session you leave keeps
running.

**Several windows on one session.** The session's grid fits the **smallest**
window showing it, as in tmux, so no window cuts text off; bigger windows show
blank space around it. Font size belongs to the session.

**CLI:**

```
goatty                 # the session menu (manual mode)
goatty --auto, -a      # last touched, unshown session (names automatically)
goatty --auto-with-naming
goatty new [name]      # a new session (a shell)
goatty attach <name>   # open a session by name or id
goatty ls              # sessions as a tree
goatty log <name>      # a transcript (--sub, --tail N, --grep PATTERN)
goatty kill <name>     # end a session and its sub-sessions
goatty server          # run the server in the foreground
goatty report-state <state>   # for agent hooks
```

`[resume] mode = "auto"` makes plain `goatty` act like `--auto`.

**MCP access.** The MCP server listens on `127.0.0.1:7777` with no token by
default, and the socket is user-only (`0600`). A token can come from the
config, a file or an environment variable (at most one); with one set,
requests must carry `Authorization: Bearer <token>`, and every terminal gets
it in `$GOATTY_MCP_TOKEN`. Listening beyond localhost requires a token. The
tools are listed in [DOCUMENTATION.md §11](DOCUMENTATION.md#11-mcp-tools-for-agents).

### 3.5 Orchestrator and specialists

**Goal:** one orchestrator agent delegates work to specialist agents, each with
its own skills loaded from the start.

```
 ★ orchestrator session "api-work"                  skills: orchestration
   │  spawn_agent(specialist="go-tester", task="add tests for pane.Resize")
   ├──────────────► ◆ sub-session A3 · go-tester     skills: go-testing
   │  spawn_agent(specialist="ui-builder", task="build the session menu")
   └──────────────► ◆ sub-session A2 · ui-builder    skills: gio-layout
            ▲                    │
            └── report_result ───┘
```

**Who is an orchestrator.** GoATTY never decides for you. When an agent starts
in a session, a dialog asks over the middle of the window:

```
╭─ Orchestrator ───────────────────────────────╮
│ claude started in D1.                         │
│ Make it an orchestrator?                      │
│                [ Yes ]   [ No ]               │
╰───────────────────────────────────────────────╯
```

**No** (the default, also `n` and Esc) leaves a free agent; **Yes** makes the
session an orchestrator session. Agents GoATTY starts itself (specialists,
resumed agents) are never asked. Ctrl+Shift+O promotes a free agent later,
with a warning when it wasn't started with the orchestration skill.
Specialists can't be promoted.

**Limits.** Any number of orchestrators, each managing only its own
specialists; none is paused when another starts. `[orchestration]
max_orchestrators` and `max_specialists` (0 = no limit) cap them, with
`max orchestrators reached (N)` and `max specialists reached for this
orchestrator (N)`.

**One level deep.** A specialist calling `spawn_agent` gets `specialists
cannot spawn agents`.

**When the orchestrator's agent exits,** its specialists exit with it, and the
session goes back to a shell. A reboot is not an exit.

**Where specialists appear** (`[specialists] show`):

| Mode               | What you see                                                                                                                                                                |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `"tabs"` (default) | rounded, browser-like tabs in the orchestrator's window: the orchestrator and each specialist. A tab's title is green when its agent is `done`, red when `blocked` or `unknown`. |
| `"window"`         | each specialist in its own window on the orchestrator's workspace, opened silently (§3.2)                                                                                   |
| `"hidden"`         | no window until the specialist needs you (a question or approval); then its window opens                                                                                   |

**Folder trust.** A specialist's agent that asks "trust this folder?" gets yes
from GoATTY (`[specialists] trust = "auto"`): its orchestrator already works
there. GoATTY reads the prompt off the screen and answers with the keys the
agent expects (Claude Code's dialog starts on *No*, so GoATTY moves the cursor
to *Yes* before Enter). `trust = "ask"` leaves it to you.

**Specialist profiles** are Markdown, one folder each:

```
~/.config/goatty/
├── tags.yaml                      # tags → subtags (the taxonomy)
├── skills.yaml                    # which subtags each skill has
├── skills/
│   └── go-testing/SKILL.md        # plain Claude Code skills, untouched
└── specialists/
    ├── go-tester/SPECIALIST.md    # subtag: unit
    └── ui-builder/SPECIALIST.md   # subtag: ui
```

```markdown
---
name: ui-builder
description: Builds Gio views and overlays.
subtag: ui                    # the team this specialist belongs to
agent: codex                  # claude | codex | agy | pi | opencode
skills: [gio-layout]          # defaults when nobody chooses
---
You are the UI specialist. Keep views compact.
Report back with report_result when done.
```

GoATTY ships an `orchestration` skill and two example profiles
(`ui-builder`, `go-tester`).

**Tags and subtags.** Skills sort into two levels: **tags** (`frontend`) group
**subtags** (`ui`, `ux`). Never deeper.

- A specialist belongs to one subtag and loads **any number of skills, but
  only skills with its subtag**.
- Tags are only for search: `search_skills(tag: "frontend")` finds every skill
  under `ui`, `ux`, …. They never allow or block anything.
- A skill can have several subtags; subtag names are unique across tags.

```yaml
# ~/.config/goatty/tags.yaml  (built-in defaults; add your own)
frontend: [ui, ux, accessibility, web, tui]
backend:  [api, database, auth, performance]
testing:  [unit, integration, e2e]
devops:   [ci, containers, packaging, infra]
docs:     [writing, reference]
security: [audit, secrets]
data:     [ml, analytics]
meta:     [orchestration]
```

**GoATTY's skill metadata lives in YAML, never in `SKILL.md`**, so one skill
folder works in both GoATTY and Claude Code, including skills in
`~/.claude/skills` that GoATTY must not write to:

```yaml
# ~/.config/goatty/skills.yaml
go-testing:    [unit]
gio-layout:    [ui, ux]
orchestration: [orchestration]
```

A skill with no entry is **untagged**: listed, but no specialist can load it.
Subtags are enforced on every path, and an error lists the valid skills.

**Who chooses a specialist's skills** (`skills_chooser`): the orchestrator by
default (it passes `skills` to `spawn_agent`; none means the profile's
defaults), or `"user"`: the specialist's window opens with a checklist
overlay, *"Which skills should this agent load?"*, ticked with the
orchestrator's choice and limited to the subtag.

**Skill sources** (`[skills] sources`): `goatty` (`~/.config/goatty/skills`),
`claude-global` (`~/.claude/skills`), `claude-project`
(`<project>/.claude/skills`). Agents that load skill folders by themselves are
started with that turned off, so a specialist gets skills only through GoATTY:

| Agent       | Flag                       | Effect                                                                          |
| ----------- | -------------------------- | ------------------------------------------------------------------------------- |
| Claude Code | `--disable-slash-commands` | no native skills; left out when `sources` holds a Claude source                 |
| Pi          | `--no-skills`              | no skill discovery                                                              |
| AGY         | none for interactive use   | can't be isolated yet                                                           |

(`--safe-mode` is not an option: it also turns off hooks and MCP, which GoATTY
needs.)

**How skills reach the agent:** each sub-session stores its skill list;
`list_skills` and `read_skill` are scoped to the calling session; the first
prompt is the profile's role, the task, and *"Your skills: go-testing. Read
them with `read_skill` before starting."*

**A specialist stays open after reporting.** `report_result` marks it `done`
and delivers the summary; `send_task` gives it a follow-up with its context
intact. `close_subsession` exists, and the orchestration skill discourages it.

**How the orchestrator catches up,** cheapest first: the report, then the end
of the transcript (`read_transcript`), then the live screen (`read_pane`).

**Agent states.** Every agent is `working`, `idle`, `blocked` (waiting for an
approval or a question), `done` (finished; becomes `idle` once you type there)
or `unknown`. The signals, most trusted first:

1. **Integrations:** the agent's hooks call `goatty report-state`, with the
   agent's name and its own session id. Once an agent has reported through a
   hook, the hook wins over the screen.
2. **The screen,** only its bottom rows, never the whole conversation:
   `blocked` needs a real choice on screen (a `❯ 1.` menu, a cursor plus a
   "Enter to confirm" hint, or `[y/n]`); `working` needs the agent's own
   "esc to interrupt" line. Words inside the agent's answers never change the
   state.
3. **The foreground process,** to know which agent runs at all (§3.8).

A hook's "waiting for your input" notice means idle, not blocked. When nothing
says otherwise the state is `unknown`, never a guessed `done`. States update
live in the status line, the tabs and the session menu.

**Notifications.** When an agent becomes `blocked` or `done`, GoATTY sends a
desktop notification (normal urgency, hides by itself), e.g. *"api-work ·
claude is waiting for approval"*, except when that window is focused.
`[notify] on` chooses the states.

### 3.6 Helper panes for interactive input

**Goal:** agents run commands that need a human to type, without ever seeing
what was typed.

1. The agent calls `open_input_pane(command, reason)`.
2. GoATTY splits the agent's window, runs the command in the new pane and
   notifies you.
3. You type the password.
4. When the command exits, GoATTY closes the pane and returns the exit code
   and the last lines of output.

**What you type in a helper pane is never written anywhere**; the transcript
records the command, who asked and the exit code.

**Layout.** A helper opens below the terminal, after a blank row and a thin
rule, or beside it past a rule column in a wide window (`[window]
helper_split`: `"auto"`, `"down"`, `"right"`). An agent's helper shows what it
runs and why inside its rule; nothing else is added. One helper per session by
default (`[window] max_helpers`, 0 = no limit, extra helpers stack): a second
Ctrl+Shift+Enter focuses the open one, and an agent's `open_input_pane` is
refused until it closes.

Ctrl+Shift+Enter opens a helper by hand, Ctrl+Shift+] and Ctrl+Shift+[ move
focus, Ctrl+Shift+W closes it.

**No agents in helper panes.** An agent detected as a helper's foreground
process is ended (SIGTERM, then SIGKILL) with `agents can't run in helper
panes`; `open_input_pane` refuses agent commands up front.

### 3.7 Transcripts

**Goal:** every terminal leaves a cheap, searchable record agents can read.

```
~/.local/state/goatty/sessions/
├── api-work/
│   ├── session.json      # name, kind, cwd, agent and its id, timestamps, workspace
│   ├── transcript.log    # <prompt>/<result> entries
│   ├── scrollback.snap   # the screen and scrollback, styled, for cold resume
│   └── subs/A3/          # the same three files per sub-session
└── notes/
```

```
<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoATTY" exit="0">
<prompt>ls -la</prompt>
<result>
drwxr-xr-x  4 kazekura kazekura    4096 Nov 20 21:52 .
drwxr-xr-x  9 kazekura kazekura    4096 Nov 18 17:28 ..
</result>
</entry>
```

Why tags: agents parse them reliably; plain text appends cheaply and costs
few tokens to tail; `rg -A8 '<prompt>.*go test'` finds things.

Rules: colours stripped; a literal `</result>` written as `&lt;/result>`;
long results keep their first and last 100 lines around
`<truncated lines="1234"/>`; `by` is `user`, `orchestrator` or `agent`; a file
never grows past `[transcripts] max_size` (1 MB; oldest entries dropped).

**Where entries come from:**

- **Shell commands:** OSC 133 marks from zsh and bash integration that GoATTY
  injects into the shells it starts: where each prompt, command and output
  begins, and the exit code.
- **Agent turns:** the prompt is what was submitted; the answer comes from the
  agent's own conversation log when it keeps one (Claude Code's JSONL), else
  from the screen. Entries carry `agent_session`, which resume uses.
- **Helper panes:** only the command and exit code.

**Secrets are censored before anything is written** or handed to an agent,
as `«redacted:<name>»`, in three layers:

1. **Known values:** secret-named environment variables (`*TOKEN*`,
   `*SECRET*`, `*KEY*`, `*PASSWORD*`, …) from the session's environment and
   from `export NAME=value`, plus GoATTY's MCP token; replaced wherever they
   appear later, so `echo $GITHUB_TOKEN` is censored too.
2. **Known formats:** gitleaks' default rules (GitHub, AWS, Slack, OpenAI and
   Anthropic keys, private keys, JWTs, …).
3. **Command shapes:** `--password=…`, auth headers, `user:password@` in URLs,
   `NAME=value` for secret names.

This covers transcripts, snapshots, `session.json`, the server log,
`read_transcript` and `read_pane`. The window shows the real text. A command
starting with a space is left out entirely. Limits: a secret with no telling
name and no known format can't be recognised, and neither can text typed
ahead while a command still runs (the terminal echoes it in fragments). The
state folder is `0700`, its files `0600`.

### 3.8 Supported agents

| Agent       | Command    | Resume after a reboot                                 | Session id from              | Integration       |
| ----------- | ---------- | ----------------------------------------------------- | ---------------------------- | ----------------- |
| Claude Code | `claude`   | `claude --resume <id>`, else `claude --continue`      | hook input `session_id`      | hooks             |
| AGY         | `agy`      | `agy --conversation <id>`, else `agy --continue`      | hook input `conversationId`  | hooks             |
| Pi          | `pi`       | `pi --session <id>`, else `pi --continue`             | its session manager          | extension         |
| Codex       | `codex`    | `codex resume <id>`, else `codex resume --last`       | hook input `session_id`      | hooks             |
| OpenCode    | `opencode` | `opencode --session <id>`, else `opencode --continue` | plugin events                | plugin            |

Commands live in `[agents.<name>]`. **The resume id** comes from the
integration while the agent runs, is saved in `session.json` and on transcript
entries, and falls back to the agent's continue flag in the same folder.
Specialists get their id up front where the agent allows it
(`claude --session-id <uuid>`).

**Recognising an agent,** most trusted first: its integration (which names
it); the foreground process name (`/proc/<pid>/comm`: `claude`, `agy`); and as
a fallback, an interpreter's command line (`node …/bin/pi`).

### 3.9 Selection, copy and paste

**Goal:** copy and paste work like in a good terminal, and GoATTY never takes
a key a program needs.

| Action         | Key or gesture                                       | What GoATTY does                                                      |
| -------------- | ---------------------------------------------------- | --------------------------------------------------------------------- |
| Select         | drag (**Shift+drag** when the program uses the mouse) | highlights; double-click a word, triple-click a line                 |
| Copy on select | release the mouse (on by default)                    | copies, and the status line says `copied 42 chars`                    |
| Copy           | Ctrl+Shift+C                                         | copies the selection                                                  |
| Paste          | Ctrl+Shift+V                                         | pastes safely (below)                                                 |
| Ctrl+C, Ctrl+V | never GoATTY's                                       | always reach the program                                              |

**Safe paste:** control characters are stripped (tabs and newlines stay), the
text is wrapped in bracketed paste when the program asked for it, and
optionally GoATTY asks before pasting several lines into a program that
didn't. A hidden `ESC[201~` can't end the paste early.

Copied text comes from the cells, with trailing spaces trimmed and soft-wrapped
rows joined, so a long wrapped command copies as one line. It goes to the
clipboard, the primary selection, or both (`[clipboard] target`).

### 3.10 Keys

GoATTY works like kitty: **no prefix key.** Every shortcut is `goatty_mod`
(Ctrl+Shift by default) plus one key, on kitty's key wherever the action
matches. Everything else goes to the program.

| Key                                                | Action                                          |
| -------------------------------------------------- | ----------------------------------------------- |
| Ctrl+Shift+C / V                                   | copy / paste                                    |
| Ctrl+Shift+Up/Down, PageUp/PageDown, Home/End      | scroll                                          |
| Ctrl+Shift+= / - / Backspace                       | bigger / smaller / reset font (per session)     |
| Ctrl+Shift+Enter, Ctrl+Shift+W                     | open / close a helper pane                      |
| Ctrl+Shift+] / [                                   | next / previous pane                            |
| Ctrl+Shift+Left / Right                            | previous / next tab                             |
| Ctrl+Shift+S                                       | session menu (switch)                           |
| Ctrl+Shift+O                                       | make this agent an orchestrator                 |
| Ctrl+Shift+F1                                      | help                                            |

Every shortcut has a name in `[keys]` and can be rebound or turned off.

---

## 4. Design rules

1. **The server owns all state; windows only draw and send input.** One
   goroutine, the event loop, changes sessions and panes. PTY readers, socket
   handlers and MCP handlers send it functions to run and wait for them.
2. **The emulator sits behind GoATTY's own interface** (`internal/emu`), so
   `tuios.dev/vt` can be swapped in one package. Above it, everything speaks
   GoATTY's own screen model (`internal/grid`).
3. **Frames carry cells, and only the ones that changed:** a full screen on
   attach, then diffs, at most 60 a second per window. Nothing between server
   and window is pre-rendered ANSI.
4. **Every terminal gets `GOATTY_SESSION`, `GOATTY_PANE_ID` and
   `GOATTY_MCP_URL`**, so agents know where they are and where to call.
5. **Compact first.** Every row of chrome has to earn its place: the terminal,
   one status line, tabs and helpers only when they exist.
6. **GoATTY's UI is overlays drawn by the window,** one shared style, never a
   program in the terminal and never a separate window.
7. **Sessions start as terminals; one agent per terminal; each orchestrator
   manages only its own specialists.**
8. **Skills are scoped per sub-session** and limited to the subtag;
   `SKILL.md` is never written.
9. **Secrets never reach a file or an agent.** Helper-pane input is never
   recorded; everything else is censored first.
10. **Never take a program's keys:** only `goatty_mod` combinations.
11. **A window failing is not a session failing.** Drawing errors and lost GPU
    devices reopen the window on the same session; the server never depends on
    a window.
12. **Every option is documented, with its default,** in one example file that
    tests keep in step with the code.

---

## 5. Tech stack

| Need                              | Library                                                    |
| --------------------------------- | ---------------------------------------------------------- |
| Window, drawing, input, clipboard | `gioui.org` v0.10.3 (cgo; OpenGL or Vulkan build)          |
| Real shells                       | `github.com/creack/pty`                                    |
| Terminal emulator                 | `tuios.dev/vt` (kitty graphics, sixel, OSC 133)            |
| Foreground process                | `golang.org/x/sys/unix` (`TIOCGPGRP`), `/proc`             |
| Client/server transport           | Unix socket, newline-delimited JSON (stdlib)               |
| MCP server                        | `github.com/modelcontextprotocol/go-sdk`                   |
| Config                            | `github.com/BurntSushi/toml`                               |
| Skills, tags, profiles            | `go.yaml.in/yaml/v3`, `github.com/fsnotify/fsnotify`       |
| Secret detection                  | `github.com/zricethezav/gitleaks/v8`                       |
| Hyprland                          | `hyprctl -j`                                               |
| Notifications                     | `notify-send`                                              |
| In-process screens (`goatty page`) | `charm.land/bubbletea/v2`                                 |

### Layout

```
cmd/goatty/            # main: calls internal/cli
internal/cli           # CLI, and the controller that wires a window to the server
internal/server        # the daemon: event loop, sessions, helpers, layout, orchestration,
                       # agent states, persistence, frames to windows
internal/protocol      # client⇄server messages
internal/client        # the window's side of the socket: a remote terminal
internal/window        # the Gio window: renderer, fonts, box drawing, images, input,
                       # selection, clipboard, overlays, tabs, status line
internal/grid          # GoATTY's screen model: cells, cursor, modes, diffs
internal/emu           # the emulator adapter over tuios.dev/vt
internal/pane          # one program on a PTY with an emulator
internal/input         # key, mouse and position types
internal/session       # session metadata and names
internal/shellinteg    # OSC 133 scripts for zsh and bash
internal/transcript    # transcript writer, reader, search
internal/redact        # secret censoring
internal/agents        # agent commands, recognition, screen states, prompts
internal/hypr          # hyprctl: workspaces, silent windows
internal/notify        # notify-send
internal/mcpserver     # MCP tools and the bridge to the event loop
internal/skills        # skills, profiles, tags; built-in skill and specialists
internal/config        # config.toml
internal/ui            # Bubble Tea screens and the shortcut descriptions
docs/config.example.toml   # every option with its default
unit_test/             # every test, one external test package per package
packaging/             # systemd unit
```

---

## 6. Milestones and versions

Each version is usable on its own and ends with a **gate**, a real-world test
that must pass before the next starts.

| Version | Codename       | Theme                                        | Gate                                                                                                |
| ------- | -------------- | -------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| v0.1    | **Kid**        | a native terminal window, one process        | `vim`, `htop`, `claude` work in a GoATTY window; copy and paste work                                |
| v0.2    | **Herd**       | server and windows, detach and attach        | close the window, reopen: the same `htop` still runs                                                |
| v0.3    | **Homecoming** | names, the session menu, auto mode, Hyprland | three `SUPER+Enter` windows come back as the same three sessions                                    |
| v0.4    | **Bleat**      | MCP server                                   | an agent reads another session's screen and runs a command there                                    |
| v0.5    | **Pasture**    | helper panes                                 | an agent runs `sudo`, you type the password, the agent gets exit 0, the password is on disk nowhere |
| v0.6    | **Scribe**     | transcripts and agent states                 | `goatty log` is right and states follow a real Claude Code turn                                     |
| v0.7    | **Shepherd**   | orchestrators, specialists, skills           | an orchestrator runs two specialists that report back                                               |
| v0.8    | **Hibernate**  | cold resume across reboots                   | reboot: shells come back with scrollback, agents and editors relaunch, nothing else does            |
| v1.0    | **GOAT**       | fonts, images, full config                   | a fresh `make install` passes the full run-through twice                                            |

Milestones: **M1 Usable terminal** = v0.1 · **M2 Never lose a session** = v0.2
+ v0.3 · **M3 Agents drive** = v0.4 to v0.7 · **M4 Survives reboots** = v0.8 ·
**M5 Release** = v1.0.

---

## 7. Tasks

Each task has a **done when**. IDs follow the version (`1.4` is v0.1, `R.2`
is v1.0). 🚦 marks a gate.

### v0.0 Foundations

- [x] **0.1** Go module, `cmd/goatty` and `internal/…` layout; `make check`
  (build, vet for both renderers, gofmt, `go test -race`, `go mod tidy`).
- [x] **0.2** README, CONTRIBUTING, this vision, the API guides, the learning
  route.

### v0.1 Kid: a native terminal window

- [x] **1.1** Choose the toolkit with a spike in Gio and Ebitengine. *Done
  when:* the reasons are in §3.1.
- [x] **1.2** `pane.New`: `$SHELL` on a PTY with the `GOATTY_*` variables.
  *Done when:* a test writes `ls\n` and reads the output.
- [x] **1.3** `internal/emu` over `tuios.dev/vt`, replies routed back to the
  PTY; `internal/grid` as the screen model. *Done when:* a test feeds `printf`
  output and reads the right cells.
- [x] **1.4** Renderer: cells with colours, attributes, wide characters and
  cursor shapes; class `goatty` and a title. *Done when:* `ls --color` looks
  right.
- [x] **1.5** Redraw only on change, at most 60 fps. *Done when:* `yes` doesn't
  freeze the window.
- [x] **1.6** Keys: legacy encoding plus the kitty keyboard protocol; shortcuts
  are `goatty_mod` combinations. *Done when:* arrows, Ctrl+A, Ctrl+C and Tab
  work in bash and vim.
- [x] **1.7** Resize: pixels → cells → PTY and emulator together. *Done when:*
  `tput cols` is right after Hyprland re-tiles.
- [x] **1.8** Shell exit closes the window. *Done when:* no orphans.
- [x] **1.9** Selection: drag, Shift+drag over mouse programs, word and line
  clicks, into the scrollback; trailing spaces trimmed, soft wraps joined.
- [x] **1.10** Copy: on select and with Ctrl+Shift+C, to clipboard and/or
  primary. *Done when:* `wl-paste` prints the selection.
- [x] **1.11** Paste: sanitized, bracketed, optional multi-line question.
  *Done when:* pasting `ESC[201~; echo injected` runs nothing.
- [x] **1.12** Box drawing, blocks and braille drawn as shapes. *Done when:*
  btop's and Claude Code's borders join with no gaps.
- [x] **1.13** 🚦 **Gate:** `vim`, `htop`, `less`, `claude`, `codex` render and
  take input; copy and paste work.

### v0.2 Herd: server and windows

- [x] **2.1** `internal/protocol`: `hello`, `list_sessions`, `create_session`,
  `attach`, `detach`, `input`, `resize`, `scroll`, `frame`, `session_event`, …;
  versioned. *Done when:* round-trip tests pass.
- [x] **2.2** `goatty server`: the socket (`0600`) and one event loop.
- [x] **2.3** Terminals live in the server; frames are a full screen, then
  diffs. *Done when:* typing a character sends a few cells.
- [x] **2.4** A window starts the server when the socket is missing.
- [x] **2.5** Closing a window detaches. *Done when:* `htop` survives.
- [x] **2.6** Several windows per session: input from any, the grid fits the
  smallest, font size per session.
- [x] **2.7** 🚦 **Gate:** `htop`, close, `goatty attach`: same PID, same
  screen.

### v0.3 Homecoming: names, the session menu, Hyprland

- [x] **3.1** Session metadata and names (`A1`, `B1`; `A2` for sub-sessions);
  `last_touched_at` counts only human input.
- [x] **3.2** Overlays: one box style for menus, dialogs and prompts; menus
  filter as you type, keep the selection, refresh live, and keep each row's
  detail visible by shortening its label. *Done when:* the session menu,
  the help and the name prompt share the look.
- [x] **3.3** The session menu: tree with `★`, `◆`, `●`, `◌`, relative times,
  `+ new session`, Ctrl+X to kill. *Done when:* picking attaches and `+ new`
  asks a name.
- [x] **3.4** Auto mode and `--auto-with-naming`. *Done when:* `goatty -a` in two
  windows gives two sessions.
- [x] **3.5** CLI `new`, `attach`, `ls`, `kill`; `[resume] mode`.
- [x] **3.6** Status line; Ctrl+Shift+F1 help; Ctrl+Shift+S switches, swapping
  with a window that shows the target (`swap_on_switch`). *Done when:*
  switching keeps both sessions running and no window closes.
- [x] **3.7** Window titles and the Hyprland binds in the README.
- [ ] **3.8** `internal/hypr`: a window's workspace, silent windows on another
  workspace, the Lua-config form. *Done when:* a window opens on workspace 1
  while you stay on workspace 2.
- [x] **3.9** 🚦 **Gate:** three `SUPER+Enter` windows, close all, three
  `SUPER+Enter`: the same three sessions, most recent first.

### v0.4 Bleat: MCP server

- [x] **4.1** MCP over Streamable HTTP on `127.0.0.1:7777`.
- [x] **4.2** The bridge: handlers run functions on the event loop, with a
  timeout.
- [x] **4.3** Caller identity: the `X-GoATTY-Session` header or a `caller`
  argument.
- [x] **4.4** `list_sessions`, `new_session`, `read_pane`, `send_text`.
- [x] **4.5** Optional token (`token`, `token_file`, `token_env`), required
  beyond localhost.
- [x] **4.6** 🚦 **Gate:** Claude Code reads another session's screen and runs a
  command there.

### v0.5 Pasture: helper panes

- [x] **5.1** Helper panes as splits, down or right (`helper_split`), with a
  blank row and a rule, the agent's reason in the rule.
- [x] **5.2** `open_input_pane`: open, run, notify, wait, return exit code and
  last lines, close.
- [x] **5.3** Helper input never recorded. *Done when:* a fake password is
  nowhere under `~/.local/state/goatty`.
- [x] **5.4** Keys to open, close and move between panes; `max_helpers`.
- [x] **5.5** 🚦 **Gate:** an agent runs `sudo true`, you type the password, the
  agent gets exit 0.

### v0.6 Scribe: transcripts and agent states

- [x] **6.1** Transcript writer: format, escaping, truncation, size cap.
- [x] **6.2** OSC 133 shell integration for zsh and bash.
- [x] **6.3** Agent turns from the agent's log, else the screen;
  `agent_session`.
- [x] **6.4** `goatty log` and `read_transcript`.
- [x] **6.5** States for Claude Code: hooks (which win once they report), the
  bottom rows of the screen (a real choice for `blocked`), the foreground
  process; `done` becomes `idle` on input; live updates everywhere. *Done
  when:* the status line follows a real turn and only an approval shows
  `blocked`.
- [ ] **6.6** Integrations for AGY (hooks) and Pi (extension); Codex and
  OpenCode screen patterns. *Done when:* `pi` is recognised under node.
- [x] **6.7** Notifications on `blocked` and `done`, not for a focused window;
  never from tests.
- [x] **6.8** Agents ended in helper panes.
- [x] **6.9** Redaction everywhere text leaves the terminal. *Done when:* after
  `export GITHUB_TOKEN=ghp_…`, a Bearer header and `user:pass@`, `rg` over the
  state folder finds no secret.
- [x] **6.10** 🚦 **Gate:** a shell and a Claude Code session for ten minutes:
  the transcript and the states are right throughout.

### v0.7 Shepherd: orchestrators and specialists

- [x] **7.1** The orchestrator dialog on agent launch; Ctrl+Shift+O with its
  warning; specialists can't be promoted.
- [x] **7.2** Skills loader: sources, `tags.yaml`, `skills.yaml`, hot reload.
- [x] **7.3** Specialist profiles and `list_specialists`.
- [x] **7.4** Subtag enforcement, `list_skills`, `search_skills`.
- [x] **7.5** `skills_chooser` and the checklist overlay.
- [x] **7.6** `spawn_agent`: a sub-session, the agent started, the first prompt
  sent once the agent has drawn and is idle.
- [x] **7.7** Skill scoping per sub-session, including `skill://{name}`.
- [x] **7.8** `report_result`, `send_task`, `close_subsession`,
  `list_subsessions`.
- [x] **7.9** `[specialists] show`: tabs (default, coloured by state), windows
  on the orchestrator's workspace, or hidden until needed.
- [x] **7.10** `[specialists] trust`: answer the agent's folder-trust prompt.
  *Done when:* a fresh Claude Code specialist starts in an untrusted folder
  without help.
- [x] **7.11** Per-agent skill isolation flags.
- [x] **7.12** The `orchestration` skill and two example specialists.
- [x] **7.13** `max_orchestrators`, `max_specialists`.
- [x] **7.14** The orchestrator's exit ends its specialists.
- [x] **7.15** 🚦 **Gate:** while you watch something on workspace 2, an
  orchestrator spawns two specialists of different subtags (skills chosen once
  by it, once by you); each sees only its skills; a specialist's spawn is
  refused; both report back.

### v0.8 Hibernate: cold resume

- [x] **8.1** `session.json` per session, written on change, debounced.
- [x] **8.2** Scrollback snapshots, styled and redacted, gzipped and capped, on
  shutdown and periodically.
- [x] **8.3** Sleeping sessions (`◌`); resuming shows the old scrollback in its
  colours above the divider.
- [x] **8.4** Per-session shell history, without secret-looking commands.
- [x] **8.5** Relaunch policy: agents with their resume command, editors with
  their command line, a note for anything else.
- [x] **8.6** Orchestrators come back with their specialists.
- [x] **8.7** `[resume] trust_folders`: answer the trust prompt of a resumed
  agent.
- [x] **8.8** systemd user unit; `exec-once = goatty server`.
- [x] **8.9** Windows return to their saved workspaces.
- [x] **8.10** 🚦 **Gate:** reboot; `goatty --auto` brings back shells with
  scrollback and history, Claude Code conversations, `nvim`, and **not**
  `htop`.

### v1.0 GOAT: release

- [x] **R.1** Every option with its default in `docs/config.example.toml`, the
  same text as DOCUMENTATION §12; tests fail when an option is missing or the
  two differ.
- [x] **R.2** Clean shutdown: SIGHUP every process group, close PTYs, stop
  HTTP; no orphans.
- [x] **R.3** CI: vet, gofmt, `go test -race`.
- [x] **R.5** Docs: README with the Hyprland setup, the user guide, a man page.
- [x] **R.6** Fonts: FiraCode Nerd Font Mono by default, ligatures, colour emoji,
  fallback fonts. *Done when:* `->` joins and 🐐 draws in colour.
- [x] **R.7** Images: kitty graphics and sixel. *Done when:* `kitten icat` shows
  a picture that scrolls with the text.
- [x] **R.8** Window resilience: drawing panics and lost GPU devices reopen the
  window on the same session (at most five times a minute); `window.log` keeps
  the reason and crash traces. *Done when:* fast tile swapping in Hyprland
  never loses a window.
- [ ] **R.9** 🚦 **Gate:** fresh Arch → `make install` → the full
  run-through passes twice.

### v1.0.2 fixes

- [x] **F.1** Ctrl+Shift+V pastes again. Gio's Wayland clipboard read stayed
  blocked for good after one read with nothing to read, and it missed the
  standard `text/plain;charset=utf-8` type. *Done when:* paste works after
  pasting from an empty clipboard.

### v1.1

- [x] **U.1** A right-click menu like Ghostty's: Copy, Paste, and more.
  *Done when:* right-click outside mouse-reporting programs opens it, and
  Copy and Paste work from it.

### Later

- A git worktree per specialist (`spawn_agent --worktree`).
- Remote sessions over SSH.
- Search across every transcript (`goatty log --all --grep`).
- Splits inside a window, for desktops without tiling.
- A text-mode client (cells drawn as ANSI) for SSH and plain TTYs.
- A skills viewer (Markdown, filter by tag).

---

## 8. Key decisions

| Decision                                                             | Why                                                                                                            |
| -------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| GoATTY is its own terminal emulator                                  | owning keys, clipboard and drawing is the only way to never fight another terminal                             |
| Gio for the window                                                   | native Wayland, clipboard, input methods, on-demand redraw (§3.1)                                              |
| One build per renderer                                               | Gio prefers OpenGL when both are compiled in                                                                   |
| The server owns everything, one event loop                           | windows can crash, close and swap freely; no locks around sessions                                             |
| Frames are cell diffs                                                | cheap to send, exact to draw, no ANSI round trip                                                               |
| UI as window overlays                                                | one look for every menu and dialog; the terminal stays visible; nothing to run in a PTY                       |
| Box drawing by hand                                                  | font glyphs leave gaps between cells                                                                           |
| The grid fits the smallest window                                    | no window ever cuts text off                                                                                   |
| Switching swaps windows' sessions                                    | each window keeps showing one session                                                                          |
| No prefix key; Ctrl+Shift like kitty                                 | programs keep every key they use                                                                               |
| Auto mode skips shown sessions                                       | a second window is for something else                                                                          |
| "Last touched" is human input only                                   | Hyprland re-tiling would otherwise reorder everything                                                          |
| Sessions start as shells; one agent each                             | a session is a terminal first; the agent is what runs in it                                                    |
| You choose orchestrators, default no                                 | GoATTY never guesses a role                                                                                    |
| Specialists as tabs by default                                       | many specialists don't flood the workspace; colours show who needs you                                         |
| Trust prompts answered for specialists and resumed agents            | the folder was already trusted by its orchestrator or its earlier run                                          |
| Hooks win over the screen; the screen reads only the bottom rows      | an agent's answer text must never change its state                                                             |
| Skills metadata in YAML; two-level tags                              | `SKILL.md` stays portable; subtags scope, tags search                                                          |
| Transcripts in tags, capped, redacted before writing                 | cheap for agents to read; secrets never on disk                                                                |
| Cold resume restarts only agents and editors                         | the program that ran before a reboot may be why you rebooted                                                   |
| Windows reopen after GPU loss                                        | a driver's bad moment must not lose your place                                                                 |
| One example config, checked by tests                                 | the documentation can't drift from the code                                                                    |

---

## 9. References

- Reference projects: [TUIOS](https://github.com/Gaurav-Gosain/tuios) (Go,
  `tuios.dev/vt`), kitty (keys, graphics protocol), tmux and zellij (sessions
  and attach), btop (dialog style).
- [Gio](https://gioui.org) · [tuios.dev/vt](https://pkg.go.dev/tuios.dev/vt) ·
  [creack/pty](https://pkg.go.dev/github.com/creack/pty) ·
  [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)
- [Hyprland wiki: binds, window rules, IPC](https://wiki.hypr.land/)
- [kitty keyboard protocol](https://sw.kovidgoyal.net/kitty/keyboard-protocol/) ·
  [kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/)
