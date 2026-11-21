# GoaTTY Vision

> GoaTTY is a **terminal emulator** for coding agents, written in Go: native
> Wayland windows, each attached to a session that a **session server** keeps
> alive, built to live in Hyprland tiles rather than to replace them. One
> **orchestrator** agent delegates work to **specialist** agents, each with its
> own skills, and every terminal keeps a searchable transcript.

Status: pre-alpha (`v0.0`). Last updated: 2026-11-20.

---

## 1. What GoaTTY is

GoaTTY is a terminal emulator for running and managing coding agents (Claude
Code, Codex, AGY, Pi, OpenCode): you launch it from Hyprland like kitty or
ghostty, and there's no other terminal in between. It has four jobs:

1. **Keep sessions alive.** A background server owns the shells and agents, so
   closing a window never kills an agent mid-task.
2. **Resume anywhere.** Opening a GoaTTY window asks the server what's running and
   lets you pick up any session, the way `claude --resume` picks up a
   conversation.
3. **Orchestrate specialists.** Orchestrator agents delegate tasks to
   specialist agents, each in its own sub-session with its own skills.
4. **Remember everything.** Every session writes a transcript of
   `<prompt>`/`<result>` entries, so agents can catch up on what happened and
   sessions can come back after a reboot.

### What makes it different

Most multiplexers (tmux, zellij) assume they **are** the window manager: they
split one big terminal into panes. On Arch + Hyprland the compositor already
tiles windows, and does it better. GoaTTY flips this around:

| Multiplexer way                   | GoaTTY way (Hyprland mode)                           |
| --------------------------------- | ---------------------------------------------------- |
| One terminal window, many panes   | Many Hyprland windows, **one session each**          |
| Split with a prefix key           | Split with Hyprland (`SUPER+Enter`, dwindle/master)  |
| Chrome: tab bar, sidebar, borders | **Compact**: content plus one status line            |
| Detach is an advanced feature     | Detach is the default: closing a window detaches     |
| Panes for everything              | Panes only for **interactive input** (passwords)     |
| Runs inside another terminal      | **Is** the terminal: its own window, keys, clipboard |

---

## 2. Concepts

```
goatty server
├── ★ session "api-work" (A)          orchestrator · agent: claude   (Hyprland WS 1)
│   ├── ◆ sub-session "A2"             specialist ui-builder · codex  (own window, WS 1)
│   │   └── ▫ pane: sudo pacman -S go  helper input pane
│   └── ◆ sub-session "A3"             specialist go-tester · claude  (own window, WS 1)
├── ★ session "B1"                    orchestrator · agent: codex    (Hyprland WS 3)
├── session "notes" (C)                free · nvim
└── session "D1"                       free · agent: claude           (a free agent)
```

| Term             | Meaning                                                                                                                                                                                                                                                                                            |
| ---------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Server**       | The `goatty server` daemon. Owns every terminal, agent, transcript and the MCP server. One per user.                                                                                                                                                                                               |
| **Window**       | A GoaTTY window: a native Wayland terminal window showing one session or sub-session. A client of the server; closing it detaches.                                                                                                                                                                 |
| **Session**      | A top-level unit you can attach to. It **starts as a terminal** (`$SHELL`), not an agent, and holds **at most one agent**. Two kinds: **orchestrator sessions** (the agent is an orchestrator, and the session owns its sub-sessions) and **free sessions** (a shell, an editor, or a free agent). |
| **Sub-session**  | A specialist's terminal, a child of the orchestrator session. Runs exactly one specialist agent. **Not attachable on its own**: it opens, resumes and closes with its parent. In Hyprland mode it gets its own window.                                                                             |
| **Pane**         | A helper terminal inside a session or sub-session, **only for interactive input**: `sudo` passwords, SSH passwords, y/n prompts. Panes never host agents.                                                                                                                                          |
| **Agent**        | A coding agent process: Claude Code, Codex, AGY, Pi or OpenCode.                                                                                                                                                                                                                                   |
| **Orchestrator** | An agent allowed to spawn specialists; it manages only its own. Any number per server, up to `max_orchestrators` (§3.5).                                                                                                                                                                           |
| **Free agent**   | An agent in a free session: neither an orchestrator nor a specialist. It can be promoted to orchestrator (§3.5).                                                                                                                                                                                   |
| **Specialist**   | An agent in a sub-session, started from a specialist profile, with skills from its subtag. Cannot spawn agents.                                                                                                                                                                                    |
| **Skill**        | A `SKILL.md` folder in plain Claude Code format; GoaTTY gives it subtags in `skills.yaml`.                                                                                                                                                                                                         |
| **Transcript**   | The `<prompt>`/`<result>` log each session and sub-session writes.                                                                                                                                                                                                                                 |

**Rules:**

- Sessions open terminals, not agents: `goatty new` gives you a shell. A
  session becomes an **agent session** when you type `claude`, `codex`, `agy`,
  `pi` or `opencode` in it (GoaTTY detects the agent from the terminal's
  foreground process), and goes back to a shell when the agent exits.
  Only sub-sessions start with an agent directly, launched by the orchestrator.
- One agent per session or sub-session.
- Any number of orchestrators, each with its own specialists, within the
  optional limits in `[orchestration]` (§3.5).

**Names** *(decided 2026-11-21)*. Each new session gets the next free letter,
and GoaTTY asks for a name with a default filled in: `Name this session: B1`.
Enter keeps `B1`; typing replaces it (`api-work`). Sub-sessions are never
asked: they're named automatically with their parent's letter, `A2`, `A3`, …,
and shown with their specialist (`A2 · ui-builder`). Renaming a session keeps
its letter; after `Z` come `AA`, `AB`, …. Auto mode never asks:
`goatty --auto` names a new session automatically, and
`goatty --auto-with-naming` asks like the picker does.

---

## 3. The pillars

### 3.1 A terminal emulator of its own

**Goal:** GoaTTY **is** your terminal: a native Wayland window, like kitty or
ghostty, with sessions, agents and transcripts built in. Hyprland launches
`goatty` directly; no other terminal sits in between. *(Decided 2026-11-20.)*

```
 GoaTTY window (native Wayland)                 goatty server (daemon)
 ┌────────────────────────────────┐  cells,    ┌───────────────────────────────┐
 │ renderer: draws the cell grid  │◄─ cursor, ─│ PTY + emulator (tuios.dev/vt) │
 │ (fonts, colours, cursor)       │   modes    │ per session and sub-session   │
 │ input: keys, mouse, IME,       │─► keys, ──►│                               │
 │ selection, clipboard           │   paste,   │ MCP · skills · transcripts    │
 │ GoaTTY screens: picker, status │   resize   └───────────────────────────────┘
 │ line, prompts (Bubble Tea)     │
 └────────────────────────────────┘
```

What a GoaTTY window does:

- **Draws the cells itself.** The server's emulator keeps the screen; the
  window draws it with real fonts (colours, bold/italic, cursor shapes, wide
  characters, ligatures and colour emoji) at the window's pixel size, and
  turns that size into columns and rows for the PTY.
- **Shows images**, like kitty: programs draw pictures with the kitty graphics
  protocol (or sixel). `tuios.dev/vt` already parses both and keeps the image
  state (`KittyState`, sixel markers in cells); the window draws the pictures.
  *(Decided 2026-11-21: ligatures, colour emoji and images by v1.0.)*
- **Looks the way you set it:** the font, its size, ligatures, padding,
  scrollback length, cursor and colours come from `[font]`, `[window]` and
  `[colors]` in `config.toml`. Every option, with its default, is listed in
  [DOCUMENTATION.md §12](DOCUMENTATION.md#12-configuration).
- **Owns all input.** Keys (encoded for the program, including the kitty
  keyboard protocol), mouse, input methods, selection and the Wayland clipboard
  (§3.9). Nothing else gets to the keys first. GoaTTY's own shortcuts are
  Ctrl+Shift combinations, like kitty's (§3.10).
- **Has its own window class**, `goatty`, and a title per session
  (`goatty: api-work`), so Hyprland binds launch it directly and window rules
  can match it.
- **Draws GoaTTY's own screens with Bubble Tea** *(decided 2026-11-21)*. The session
  picker, the skill picker, the skills viewer, prompts and the status line are
  Bubble Tea v2 programs that GoaTTY runs in-process; their output feeds an
  emulator grid that the window draws like any other terminal
  (`tea.WithInput`, `tea.WithOutput`, `tea.WithWindowSize`). Everything in
  [CHARM_API_GUIDE.md](CHARM_API_GUIDE.md) still applies, and these screens can
  be tested headlessly.

Building blocks:

| Need                              | Library                                                                              |
| --------------------------------- | ------------------------------------------------------------------------------------ |
| Window, drawing, input, clipboard | **Gio** (`gioui.org` v0.10.3)                                                        |
| Fonts: loading, shaping, fallback | `github.com/go-text/typesetting` v0.3.5 (Gio's own text stack), `golang.org/x/image` |
| Images                            | parsed by `tuios.dev/vt` (kitty graphics, sixel); drawing them is the window's job   |

**The GUI toolkit is Gio** *(decided 2026-11-21, task 1.1)*. The same spike
(an 80×24 grid of monospace cells from a font, logging key presses and typed
text, copying a row with Ctrl+Shift+C) was written for Gio v0.10.3 and
Ebitengine v2.10.6. Both compile on this machine. They weren't opened here (no
GUI programs during development sessions), so the comparison reads each
toolkit's source:

| Criterion         | Gio                                                                                                                                                | Ebitengine                                                                          |
| ----------------- | -------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------- |
| Wayland           | **native** (`app/os_wayland.go`, xdg-shell, xdg-decoration); `app.ID = "goatty"` sets the Wayland app id, which Hyprland matches as `class:goatty` | **none**: its GLFW is X11-only, so on Hyprland it runs through XWayland             |
| Clipboard         | `clipboard.WriteCmd` / `ReadCmd` over `wl_data_device`                                                                                             | no clipboard API                                                                    |
| Input methods     | `zwp_text_input_v3`; typed and composed text arrives as `key.EditEvent`                                                                            | `exp/textinput` (through X11 on Linux)                                              |
| Text              | go-text/typesetting v0.3.5, the library already planned                                                                                            | the same library, via `text/v2`                                                     |
| Redraw            | only when asked (`FrameEvent`), which is what task 1.5 wants                                                                                       | a game loop at a fixed tick by default; `FPSModeVsyncOffMinimum` makes it on-demand |
| Fit with the rest | a UI toolkit (layout, widgets) if GoaTTY ever needs native widgets                                                                                 | a game engine                                                                       |

Gio fits best with what GoaTTY already uses: Hyprland and Wayland (window
class, clipboard, input methods), go-text/typesetting, and on-demand
redrawing. Text quality and frame time still have to be measured when the
spike first runs on a desktop (tasks 1.4 and 1.5).

Things to know about Gio:

- **It needs cgo** and the Wayland, EGL and xkbcommon development files
  (present on Arch); the Vulkan backend also needs `vulkan-headers`.
- **Two builds, one renderer each** *(decided 2026-11-21)*: `make vulkan`
  (`-tags noopengl`) and `make opengl` (`-tags novulkan`). With both
  backends compiled in, Gio on Wayland tries OpenGL first and only falls back
  to Vulkan (`app/os_wayland.go`, `NewContext`), so a Vulkan build has to
  leave OpenGL out.
- **No primary selection.** Gio's Wayland code has no
  `zwp_primary_selection` support, so middle-click paste
  (`[clipboard] target = "primary"`) needs its own small piece of Wayland code
  or `wl-copy --primary` as a fallback (task 1.10).

### 3.2 Compact and Hyprland-native

**Goal:** a GoaTTY window should feel like a plain terminal that happens to
never lose its state.

- **Compact:** no borders, no tab bar, no sidebar. The session fills the
  window, plus **one status line** (session name, agent state, attached
  clients).

- **One GoaTTY window per session (or sub-session).** Hyprland tiles the
  windows; GoaTTY only splits a window for a helper pane.

- **Window titles** name what's inside, so Hyprland window rules and
  `hyprctl clients` can identify it: `goatty: api-work` and
  `goatty: api-work › A3 · go-tester`.

- **Sub-sessions open on their orchestrator's workspace, not the focused one.**
  If you're watching a video on workspace 2 while the orchestrator works on
  workspace 1, a new specialist window opens on **workspace 1**, silently (no
  focus change). GoaTTY finds the orchestrator window's workspace through
  Hyprland IPC (`hyprctl clients -j`, matched by PID or title) and launches with
  an exec rule:
  
  ```sh
  hyprctl dispatch exec "[workspace 1 silent] goatty attach api-work --sub A3"
  ```

- **Hyprland keybinds** (documented, not required; hyprlang syntax, adapt for
  a Lua config):
  
  ```ini
  bind = SUPER, Return,       exec, goatty --auto   # resume last session
  bind = SUPER SHIFT, Return, exec, goatty          # pick a session
  bind = SUPER ALT, Return,   exec, goatty new      # always a new session
  windowrule {                                      # rules can match GoaTTY windows
      name = goatty
      match:class = ^(goatty)$
      opacity = 0.95
  }
  ```

### 3.3 Terminal session resume

**Goal:** `claude --resume`, but for terminals.

What "resume" means, in two levels:

| Level                  | When                                                                     | What comes back                                                                                                                                             |
| ---------------------- | ------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Live resume** (v0.3) | server still running (window closed, client crashed, Hyprland restarted) | everything: the same processes, screen, scrollback and agents mid-task                                                                                      |
| **Cold resume** (v0.8) | after a reboot or a server restart                                       | the session tree, names, cwd, Hyprland workspace, transcripts and **the shell's scrollback**; only agents and editors are relaunched (see the policy below) |

Each session records: `id`, `letter`, `name`, `kind` (`orchestrator` | `free`),
`cwd`, `command`, `agent`, `created_at`, **`last_touched_at`**, agent state,
attached clients, font size, and its sub-sessions.

**"Last touched" means the last human activity** *(decided 2026-11-20)*.
`last_touched_at` updates only on **keystrokes, pastes and Enter from a human**
that reach the session. Resizes don't count (Hyprland re-tiles every window
whenever one opens or closes), and neither do agent output or prompts sent by
the orchestrator.

**Cold resume brings back shells, not programs** *(decided 2026-11-20)*.
GoaTTY does not try to restore a program's live state. After a reboot:

| What was running       | What GoaTTY does                                                                                                                                                                                         |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| a plain shell          | starts a fresh shell in the same cwd, with the old **scrollback** above a `── resumed <date> ──` divider, so you can scroll up through every `ls` and its output, plus the session's command **history** |
| a coding agent         | relaunches it with **the agent's own resume command** (e.g. `claude --resume <id>`), so the conversation continues; the task is not re-sent (§3.8: where the id comes from)                              |
| an editor (vim, nvim…) | relaunches it with the same command line and cwd (the same files open)                                                                                                                                   |
| anything else          | **not restarted.** The shell shows its scrollback and a note: `── "htop" was running before the reboot; not restarted ──`                                                                                |

Why not restart everything: the program running before the reboot may be the
reason you rebooted (it crashed or froze the system). Agents and editors are
safe to relaunch; for everything else you decide. The editors list is a
setting:

```toml
[resume]
mode             = "manual"   # "manual" (picker) | "auto" (as goatty --auto)
relaunch_editors = ["nvim", "vim", "hx", "nano"]
```

**An orchestrator session resumes as a whole.** Attaching to it (manually or
in auto mode) reopens every specialist sub-session in its own window on the
orchestrator's workspace. Sub-sessions are never picked on their own.

### 3.4 Client/server architecture

**Goal:** the server owns state; windows are thin and disposable.

```
 Hyprland window 1        Hyprland window 2        an agent in any session
 ┌────────────────┐       ┌────────────────┐       ┌──────────────────┐
 │ GoaTTY window  │       │ GoaTTY window  │       │  MCP tool calls  │
 └───────┬────────┘       └───────┬────────┘       └────────┬─────────┘
         │ Unix socket (JSON)     │                         │ HTTP (MCP)
         ▼                        ▼                         ▼
 ┌──────────────────────────────────────────────────────────────────────┐
 │ goatty server (daemon)                                                │
 │  sessions ─► sub-sessions ─► panes ─► PTY + terminal emulator         │
 │  MCP server · skills · agent state detection · transcripts · resume  │
 └──────────────────────────────────────────────────────────────────────┘
```

**Startup flow:**

```
$ goatty
  ├─ connect to $XDG_RUNTIME_DIR/goatty/goatty.sock
  │    └─ not running? → start `goatty server` in the background, retry
  ├─ request: list_sessions
  ├─ no sessions        → create one (a shell), attach; it asks for a name,
  │                       except in auto mode
  ├─ --auto             → attach to the most recently touched session
  │                       that has NO client attached; none? → create one,
  │                       named automatically
  └─ manual (default)   → picker
```

```
Which session do you want to resume?
▸ ★ api-work        claude   working   2 min ago
      ├ ◆ A2 · ui-builder   codex    idle
      └ ◆ A3 · go-tester    claude   working
  ★ B1              codex    idle      20 min ago
  ● notes           nvim     idle      1 h ago    attached
    D1              claude   blocked   3 h ago
  + new session
```

`★` marks orchestrator sessions, `◆` their specialists (listed for
information; they come with their parent) and `●` a session already open in
another window.

> **Why "no client attached" in auto mode:** in Hyprland you open a *second*
> window to work on something *else*. If auto mode picked a session that's
> already open, both windows would mirror the same session. Auto mode skips
> attached sessions; the manual picker shows them (marked `● attached`) in
> case you *want* to mirror.

**Worked example** (one existing session, `A1`, with no window open):

| Step | Action                        | Auto mode (`goatty --auto`)                                    | Manual mode (`goatty`)                                                          |
| ---- | ----------------------------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| 1    | Open terminal **A**           | A resumes `A1` (last touched, unattached)                      | Picker: `A1`, `+ new session` → pick `A1`; A shows `A1`                         |
| 2    | Open terminal **B**           | `A1` is attached to A → B **creates `B1`**                     | Picker: `A1 ● attached`, `+ new session`                                        |
| 2a   | (manual) pick `A1`            | n/a                                                            | A and B are **linked**: both show `A1`, typing in either reaches the same shell |
| 2b   | (manual) pick `+ new session` | n/a                                                            | B gets a new `B1`, independent of A                                             |
| 3    | Close A, then open **C**      | `A1` is unattached again and was touched last → C resumes `A1` | Picker lists `A1` and `B1` (`B1` marked attached if B is still open)            |

Rule of thumb: **auto mode never links two windows to one session; manual
mode lets you choose to link or to create a new session.** If `A1` were the
orchestrator session, steps 1 and 3 would also reopen its specialists' windows.

**Size with several windows** *(decided 2026-11-21; replaces "the most
recently used window")*. When windows are linked to one session, the
session's grid (columns and rows) fits the **smallest** of them, as in tmux,
so no window ever cuts the text off. Bigger windows draw the same grid with
blank space around it. When the smallest window closes or detaches, the grid
grows to fit the next smallest. Font size belongs to the session, so zooming
in one window zooms that session in every window that shows it, and each
session keeps its own.

**CLI shape:**

```
goatty                 # picker (manual mode)
goatty --auto, -a      # resume last touched, unattached session (auto names)
goatty --auto-with-naming
                       # the same, but asks for a name when it creates one
goatty new [name]      # new session (a shell), attach; asks for a name if none
goatty attach <name>   # attach by name or id
goatty ls              # list sessions as a tree (for scripts and Hyprland binds)
goatty log <name>      # print a transcript (--sub, --tail N, --grep PATTERN)
goatty kill <name>     # end a session (and its sub-sessions)
goatty server          # run the daemon in the foreground (debugging)
goatty report-state <state>
                       # for agent hooks: working, idle, blocked or done
goatty --help, -h      # usage; the full text is in DOCUMENTATION.md §4
```

`goatty attach <session> --sub <name>` exists only for GoaTTY itself, to open
a specialist's window; the picker never offers it.

Config: `~/.config/goatty/config.toml` with `[resume] mode = "manual" | "auto"`,
so `goatty` alone can default to auto mode.

**MCP access** *(decided 2026-11-21)*. By default the MCP server listens on
localhost only and needs no token, and the Unix socket is user-only (`0600`).
A token is optional and can come from one of three places:

```toml
[mcp]
listen     = "127.0.0.1:7777"            # localhost by default
token      = ""                          # the token itself, or
token_file = "~/.config/goatty/mcp.key"  # a file that holds it, or
token_env  = "GOATTY_MCP_TOKEN"          # an environment variable
```

Set at most one of the three. With a token set, GoaTTY refuses MCP requests
that don't carry it (as `Authorization: Bearer <token>`) and hands it to the agents it starts (how each agent sends
an MCP header is still to check). Listening beyond localhost, for example for
agents on another machine, requires a token.

Every MCP tool, with its arguments, is listed in the user guide:
[DOCUMENTATION.md §11](DOCUMENTATION.md#11-mcp-tools-for-agents).

### 3.5 Orchestrator and specialists

**Goal:** one **orchestrator** agent delegates work to **specialist** agents.
Each specialist runs in its own sub-session, with its own skills loaded from
the start.

```
 ★ orchestrator session "api-work"                  skills: orchestration
   │  spawn_agent(specialist="go-tester", task="add tests for pane.Resize")
   ├──────────────► ◆ sub-session A3 · go-tester     skills: go-testing, go-race
   │  spawn_agent(specialist="ui-builder", task="build the session picker")
   └──────────────► ◆ sub-session A2 · ui-builder    skills: bubbletea, lipgloss-layout
            ▲                    │
            └── report_result ───┘
```

**Who is an orchestrator** *(decided 2026-11-21; replaces the
one-orchestrator rule)*. GoaTTY never decides for you. Whenever you launch an
agent in a session (by typing `claude`, `codex`…), it asks in a btop-style
dialog over the middle of the window *(changed 2026-11-21; was the status
line)*:

```
claude started in D1. Make it an orchestrator? [y/N]
```

The dialog takes one answer (`y`, `n`/Esc, or a button) and then gives the
keyboard back to the agent. **No** (the default) leaves it a **free agent**; **yes** makes
the session an orchestrator session (`★`). Agents that GoaTTY starts itself
(specialists, agents relaunched by resume) are never asked. You can promote a
free agent later: focus its window and press Ctrl+Shift+O. When it wasn't
started with the orchestration skills, GoaTTY warns first:

```
Make "D1 · claude" an orchestrator?
It was not started with the orchestration skills, so it may not know how to
delegate. [y/N]
```

**Specialists can't be promoted.** Ctrl+Shift+O in a sub-session is refused:
`specialists can't become orchestrators`.

**Several orchestrators at once.** GoaTTY manages any number of orchestrators
side by side. Each one spawns and manages only its own specialists, and
starting a new one never freezes or suspends the others. Both counts can be
limited:

```toml
[orchestration]
max_orchestrators = 0   # per user; 0 = no limit
max_specialists   = 0   # per orchestrator; 0 = no limit
```

At a limit, GoaTTY says so instead of going ahead:
`max orchestrators reached (3)` (shown instead of the launch question, and on
Ctrl+Shift+O) or `max specialists reached for this orchestrator (4)` (returned
by `spawn_agent`).

**Only orchestrators delegate.** Delegation is exactly one level deep: an
orchestrator spawns specialists, and a specialist calling `spawn_agent` gets an
error (`specialists cannot spawn agents`).

**When an orchestrator's agent exits** *(decided 2026-11-21)*, its specialists
exit with it: GoaTTY ends their agents and closes their sub-sessions and
windows, and the session goes back to a free session running a shell. Their
transcripts stay on disk. A reboot or a server stop is not an exit: cold
resume brings the orchestrator back with its specialists (§3.3).

**Specialist profiles are Markdown**: one folder per specialist with a
`SPECIALIST.md` (YAML frontmatter + role prompt), mirroring the skills layout.
They are GoaTTY's own files, so their frontmatter carries GoaTTY fields:

```
~/.config/goatty/
├── tags.yaml                      # tags → subtags (the taxonomy)
├── skills.yaml                    # which subtags each skill has
├── skills/
│   ├── go-testing/SKILL.md        # plain Claude Code skills, untouched
│   ├── bubbletea/SKILL.md
│   └── lipgloss-layout/SKILL.md
└── specialists/
    ├── go-tester/SPECIALIST.md    # subtag: unit
    └── ui-builder/SPECIALIST.md   # subtag: ui
```

```markdown
---
name: ui-builder
description: Builds Bubble Tea views and Lip Gloss layouts.
subtag: ui                          # the team this specialist belongs to
agent: codex                        # claude | codex | agy | pi | opencode
skills: [bubbletea, lipgloss-layout]  # defaults when nobody chooses
---
You are the UI specialist. Keep views compact; one status line max.
Report back with report_result when done.
```

**Tags and subtags** *(decided 2026-11-20)*. Skills are organised in a
two-level taxonomy: **tags** (e.g. `frontend`) group **subtags** (e.g. `ui`,
`ux`). There are only two levels, never sub-subtags.

- **Agents use subtags.** Each specialist belongs to exactly one subtag and
  can load **as many skills as it wants, but only skills with its subtag**: a
  `ui` specialist can't load a `unit` (testing) skill.
- **Tags are only for search.** Filtering by `frontend` in the skills viewer,
  or `search_skills(tag: "frontend")`, lists every skill under `ui`, `ux`, …,
  so you (and the orchestrator) can find things more easily. Tags never allow
  or block anything.
- A skill can have several subtags (an accessibility skill can be both `ui`
  and `ux`). Subtag names are unique across tags, so `ui` always means the
  same team.
- GoaTTY ships a default list, and you can add your own tags and subtags:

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

**GoaTTY's skill metadata lives in YAML, never in `SKILL.md`** *(decided
2026-11-20)*. `SKILL.md` stays exactly in Claude Code's format, so one skill
folder works in both tools, and Claude Code never reads GoaTTY's files.
Subtags are assigned in `skills.yaml`, which also covers skills in
`~/.claude/skills` or a project's `.claude/skills` without writing into those
folders:

```yaml
# ~/.config/goatty/skills.yaml
bubbletea:       [ui]
lipgloss-layout: [ui, ux]
go-testing:      [unit]
orchestration:   [orchestration]
```

A skill with no entry is **untagged**: the skills viewer shows it and offers to
tag it, but no specialist can load it until it has a subtag. GoaTTY enforces
subtags on every path (orchestrator choice, user choice, profile defaults) and
rejects a skill outside the specialist's subtag with an error that lists the
valid ones. Orchestrators load the `orchestration` subtag and can search
every skill, so they can choose skills for their specialists.

**Who chooses a specialist's skills?**

| Mode (`skills_chooser`)    | Who picks                                                                                                                                                                         | Picker shown?                                                |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------ |
| `"orchestrator"` (default) | the orchestrator passes `skills` in `spawn_agent` (it can browse them with `list_skills(subtag)` and `search_skills`); if it passes none, the profile defaults apply              | no                                                           |
| `"user"`                   | the human, in a multi-select picker (*"Which skills should this agent load?"*), pre-checked with the orchestrator's choice or the defaults and limited to the specialist's subtag | yes, in the specialist's new window, before the agent starts |

**Skill sources are a setting** *(decided 2026-11-20)*. You choose which skill
folders agents may load from:

```toml
[skills]
sources = ["goatty"]   # add "claude-global" and/or "claude-project" to opt in
```

| Source           | Folder                     |
| ---------------- | -------------------------- |
| `goatty`         | `~/.config/goatty/skills`  |
| `claude-global`  | `~/.claude/skills`         |
| `claude-project` | `<project>/.claude/skills` |

Some agents load their own skill folders natively (Claude Code reads
`~/.claude/skills` and the project's `.claude/skills` by itself).
*(Researched 2026-11-21, task 7.11.)* GoaTTY starts specialists with the
agent's own skill loading turned off, so they get skills only through
`read_skill`:

| Agent           | Flag (checked with `--help`)                        | Effect                                                                                               |
| --------------- | --------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Claude Code     | `--disable-slash-commands`                          | no native skills or slash commands; added unless `sources` holds `claude-global` or `claude-project` |
| Pi              | `--no-skills` (and `--skill <path>`)                | no skill discovery; exact isolation                                                                  |
| AGY             | `--disable-slash-commands` works only in print mode | can't isolate an interactive AGY yet                                                                 |
| Codex, OpenCode | not installed here                                  | not checked                                                                                          |

`--safe-mode` (Claude Code) was rejected: it also turns off hooks and MCP
servers, which GoaTTY needs.

**How skills reach the agent** (works for every supported agent):

- Each sub-session stores its `skills` list. The MCP tools `list_skills` and
  `read_skill` are **scoped to the calling session** (identified via
  `GOATTY_SESSION`/`GOATTY_PANE_ID`), so a specialist only sees *its* skills.
- The first prompt GoaTTY sends is built from the profile: role prompt + task +
  *"Your skills: bubbletea, lipgloss-layout. Read them with `read_skill`
  before starting."*

**After a specialist reports back, it stays open.** `report_result(summary,
status)` marks the specialist `done` and delivers the report to the
orchestrator, but the sub-session keeps running and can take a follow-up task
(`send_task`). It closes only if the orchestrator calls `close_subsession`, and
the orchestration skill discourages that (an open specialist keeps its context
and its transcript stays live). You can always close it yourself.

**Knowing when an agent is working.** Each agent has a state: `working`,
`idle`, `blocked` (waiting on an approval or a question), `done` or `unknown`.
GoaTTY combines three signals, most trusted first:

1. **Agent integrations:** hooks installed into each agent that call
   `goatty report-state <state>` (e.g. Claude Code hooks on prompt submit,
   stop and notification). They also report the agent's name and its own
   session id, for resume (§3.8).
2. **Screen detection:** per-agent patterns on the plain-text bottom of the
   screen (approval dialogs → `blocked`, spinners → `working`, an empty input
   box → `idle`).
3. **Foreground process** of the terminal (`TIOCGPGRP` → `/proc/<pid>/comm`),
   to know which agent is running at all (§3.8 has the full order).

When the signals disagree or are missing, the state is `unknown`, never a
guessed `done`.

**Agent states drive notifications** *(decided 2026-11-20)*. When an agent
becomes `blocked` or `done`, GoaTTY sends a desktop notification (`notify-send`,
shown by swaync on Hyprland; normal urgency, hides by itself) naming the
session and agent, e.g. *"api-work · claude is waiting for approval"*. It stays
quiet when that agent's window is already focused. Clicking the notification
can focus the window (`hyprctl dispatch focuswindow`). Configurable:

```toml
[notify]
on = ["blocked", "done"]
```

**How the orchestrator catches up** on a specialist, in this order:

1. its **report** (`report_result`), if it sent one;
2. the **tail of its transcript** (`read_transcript`; every sub-session's
   transcript path is returned by `spawn_agent` and listed by
   `list_subsessions`);
3. its **live screen** (`read_pane`), as a last resort.

### 3.6 Helper panes for interactive input

**Goal:** agents can run commands that need a human to type something, without
ever seeing what was typed.

Agents can't type passwords. When one needs `sudo`, an SSH password or any
interactive prompt:

1. The agent calls `open_input_pane(command, reason)`.
2. GoaTTY opens a helper pane in that agent's window (a split, like a tmux
   pane; never a floating window), runs the command there and notifies you
   (`notify-send`, normal urgency, hides by itself).
3. You type the password into the pane.
4. GoaTTY waits for the command to exit, returns the **exit code and the last
   lines of output** to the agent, and closes the pane.

**What you type in a helper pane is never logged.** Transcripts record only the
command, who asked for it and the exit code.

You can also open a helper pane yourself (Ctrl+Shift+Enter), move between it
and the agent (Ctrl+Shift+] and Ctrl+Shift+[), and close it (Ctrl+Shift+W).

**No agents in helper panes** *(decided 2026-11-21)*. Helper panes are for
typing input, never for agents. If GoaTTY detects an agent as a helper pane's
foreground process (§3.8), it kills that process (SIGTERM, then SIGKILL if it
doesn't exit) and prints `agents can't run in helper panes`.
`open_input_pane` refuses an agent command up front.

### 3.7 Transcripts

**Goal:** every terminal leaves a cheap, searchable record that agents can
read.

Each session and sub-session appends to its own transcript:

```
~/.local/state/goatty/sessions/
├── api-work/
│   ├── session.json            # metadata (name, kind, cwd, agent, timestamps, workspace)
│   ├── transcript.log          # <prompt>/<result> entries
│   ├── scrollback.snap         # rendered screen + scrollback, for cold resume
│   └── subs/
│       └── A3/                 # same three files per sub-session
└── notes/
```

**Format** *(decided 2026-11-20)*: tagged entries, one per command or agent
turn:

```
<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoaTTY" exit="0">
<prompt>ls -la</prompt>
<result>
drwxr-xr-x  4 kazekura kazekura    4096 Nov 20 21:52 .
drwxr-xr-x  9 kazekura kazekura    4096 Nov 18 17:28 ..
</result>
</entry>
```

Why this format:

- **Easy for agents to read:** they parse XML-style tags reliably, and the
  orchestrator is the main reader.
- **Cheap:** plain text, append-only, no quoting on every line (unlike JSON),
  so tailing the last few entries costs few tokens.
- **Searchable:** `rg -A8 '<prompt>.*go test' transcript.log`, `goatty log
  api-work --grep 'go test'`, or the last N entries with `--tail N`.

Rules: ANSI codes are stripped; a literal `</result>` inside output is written
as `&lt;/result>`; long results keep the first and last 100 lines around a
`<truncated lines="1234"/>` marker (the full output stays in the scrollback
snapshot). `by` is `user`, `orchestrator` or `agent`.

**Size cap** *(decided 2026-11-21)*. A transcript file never grows past
`max_size`, 1 MB by default. When a new entry would push it over, the oldest
entries are dropped (the scrollback snapshot is separate and capped on its
own).

```toml
[transcripts]
max_size = "1MB"   # per transcript file, e.g. "512KB" or "5MB"
```

**Secrets are redacted** *(decided 2026-11-21)*. Commands and their output
can carry secrets: `export GITHUB_TOKEN=…`, `echo $API_KEY`, a password in a
URL, a key printed by a tool. GoaTTY censors them **before** anything is
written to disk or handed to an agent, so the original never reaches a file.
A secret becomes `«redacted:<name>»`, where the name says what it was
(`«redacted:GITHUB_TOKEN»`, `«redacted:github-pat»`).

What is censored, in three layers:

1. **Known values.** The values of environment variables whose names look
   secret (`*TOKEN*`, `*SECRET*`, `*KEY*`, `*PASSWORD*`, …), read from the
   shell's environment when the session starts and from the commands that set
   them (`export NAME=value`, `NAME=value cmd`), plus GoaTTY's own MCP token.
   These are replaced as literal text wherever they show up later, so
   `echo $GITHUB_TOKEN` is censored in its output too.
2. **Known formats.** The default rules of gitleaks
   (`github.com/zricethezav/gitleaks/v8`, used as a library) recognise
   GitHub, AWS, Slack, OpenAI and Anthropic keys, private key blocks, JWTs,
   and many more, even without a telling name. Verified: a `ghp_…` token in
   `export GITHUB_TOKEN=…` came out as `«redacted:github-pat»`.
3. **Command shapes** gitleaks doesn't cover, as GoaTTY's own rules:
   `--password=…`/`--token=…` flags, `Authorization: Bearer …` and other
   auth headers, `user:password@` in URLs, and `NAME=value` where `NAME`
   matches `env_names` (verified: gitleaks alone left `Bearer x` alone).

Where it applies: transcripts, scrollback snapshots, the command lines saved
in `session.json`, the server log, and the MCP tools `read_transcript` and
`read_pane` (an agent reading another session's screen). The window itself
shows the real text: it's your terminal.

**Keeping a command out entirely:** like zsh's `HIST_IGNORE_SPACE`, a command
that starts with a space is left out of the transcript. Helper-pane input is
never recorded (§3.6).

**Limits:** a secret with no telling name and no known format (a password
typed as a plain argument) can't be recognised. The state folder is
`0700` and its files `0600`, so only you can read them. Shell history files
are written by the shell, not GoaTTY, so they follow the shell's own rules.

```toml
[transcripts.redact]
enabled   = true            # false: write everything as it is (not recommended)
env_names = ["*TOKEN*", "*SECRET*", "*KEY*", "*PASSWORD*", "*PASSWD*",
             "*CREDENTIAL*", "*AUTH*", "*COOKIE*"]   # env names whose values are secret
patterns  = []              # extra regular expressions to redact
allow     = []              # values never redacted (false positives)
```

Where entries come from:

- **Shell commands:** shell integration marks (OSC 133 "semantic prompt"
  sequences, from zsh/bash scripts GoaTTY injects into the shells it starts)
  tell GoaTTY where each prompt, command and output starts and ends, and the
  exit code.
- **Agent turns:** `<prompt>` is the text submitted to the agent (by you or
  the orchestrator); `<result>` is the agent's answer once its state settles,
  taken from the agent's own conversation log when it has one (exact and
  complete; Claude Code writes one JSONL file per conversation), and
  otherwise read from the rendered screen (agents are full-screen apps, so
  the raw byte stream isn't readable text). *(Decided 2026-11-21.)* Agent
  entries also carry the agent's session id (`agent_session="…"`), so resume
  can find it in the transcript.
- **Helper panes:** only the command and exit code (§3.6).

Cold resume (v0.8) uses `session.json`, `scrollback.snap` and the transcripts
to rebuild the session tree after a reboot.

### 3.8 Supported agents

*(Decided 2026-11-20.)* Agent commands live in `config.toml`, so each can be
adjusted:

| Agent       | Command    | Resume after a reboot                                 | Session id comes from                      | Integration                                |
| ----------- | ---------- | ----------------------------------------------------- | ------------------------------------------ | ------------------------------------------ |
| Claude Code | `claude`   | `claude --resume <id>`, else `claude --continue`      | hook input `session_id`                    | hooks (to build)                           |
| AGY         | `agy`      | `agy --conversation <id>`, else `agy --continue`      | hook input `conversationId`                | hooks (to build)                           |
| Pi          | `pi`       | `pi --session <id>`, else `pi --continue`             | extension: `sessionManager.getSessionId()` | extension (to build)                       |
| Codex       | `codex`    | `codex resume <id>`, else `codex resume --last`       | hook input `session_id`                    | hooks (like Claude Code's; not tried here) |
| OpenCode    | `opencode` | `opencode --session <id>`, else `opencode --continue` | plugin events (`session.idle`)             | plugin (not tried here)                    |

The flags were checked with each agent's `--help` on 2026-11-21; Codex's and
OpenCode's come from their documentation (2026-11-21), since neither is
installed here.

```toml
[agents.claude]
command  = "claude"
resume   = "claude --resume {id}"   # {id} = the agent's own session id
continue = "claude --continue"      # when no id is known
```

**Where the resume id comes from** *(decided 2026-11-21)*:

1. **While the agent runs**, its integration reports its own session id
   (Claude Code's hook input carries `session_id`; AGY's hook reports
   `conversationId`; Pi's extension asks its session manager). GoaTTY saves it
   in `session.json` and on the agent's transcript entries.
2. **On cold resume**, GoaTTY uses the id in `session.json`; if that's
   missing, the last `agent_session` in the session's transcript.
3. **No id at all:** the agent's continue flag in the session's cwd
   (`claude --continue`, `pi --continue`, `agy --continue`).

Specialists that GoaTTY starts itself get their id up front where the agent
allows it (`claude --session-id <uuid>`, `pi --session-id <id>`).

**How GoaTTY recognises an agent** *(decided 2026-11-21)*, most trusted first:

1. **Its integration:** the agent's hook or extension reports the agent's
   name, so an agent that runs under node or python is still recognised.
2. **The foreground process name** (`/proc/<pid>/comm`): `claude` and `agy`
   are native binaries and show up by name.
3. **Last resort, the command line:** when the foreground process is an
   interpreter (`node`, `bun`, `python3`, `deno`), GoaTTY looks for an agent's
   launcher in its arguments (`/proc/<pid>/cmdline`). `pi`, for example, runs
   as `node …/node_modules/.bin/pi`. This can misfire, so it's only a
   fallback.

### 3.9 Selection, copy and paste

**Goal:** copy and paste work like in a good terminal, and GoaTTY never takes
a key that a program needs. Because GoaTTY is the terminal, it owns these keys
and the Wayland clipboard directly; there's nothing to configure elsewhere.
*(Decided 2026-11-20.)*

| Action                             | Key or gesture                                                                                | What GoaTTY does                                                                                                                                                     |
| ---------------------------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Select                             | drag with the mouse (**Shift+drag** when the program uses the mouse itself, e.g. vim or htop) | highlights the text; double-click selects a word, triple-click a line                                                                                                |
| Copy on select (**on by default**) | release the mouse                                                                             | copies the selection to the clipboard and shows `copied 42 chars` in the status line                                                                                 |
| Copy                               | **Ctrl+Shift+C**                                                                              | copies the current selection (the way to copy when copy on select is off)                                                                                            |
| Paste                              | **Ctrl+Shift+V**                                                                              | pastes the clipboard into the program, safely (below)                                                                                                                |
| Ctrl+C, Ctrl+V                     | (not GoaTTY's)                                                                                | **always go to the program**: Ctrl+C interrupts; Ctrl+V is the program's own key (literal next character in shells, block select in vim, image paste in Claude Code) |

**Safe paste.** Pasted text can hide escape sequences that a program would run
as keystrokes. A classic trick is a hidden `ESC[201~` that ends bracketed paste
early, followed by a command. Before anything reaches the program, GoaTTY:

- strips control characters (escape, other C0/C1 controls; tab and newlines
  stay) with `vt.SanitizePaste`;
- wraps the text in bracketed paste when the program enabled it, so shells and
  agents treat it as one paste, not as typed commands;
- optionally asks before pasting several lines into a program that did **not**
  enable bracketed paste.

**Where the text comes from and goes.** The selection is read from the
emulator's cells (screen and scrollback): trailing spaces are trimmed and
soft-wrapped rows are joined, so copying a long wrapped command gives one line.
It goes to the Wayland clipboard, and optionally to the primary selection
(middle-click paste).

```toml
[clipboard]
copy_on_select = true            # false: copy only with Ctrl+Shift+C
copy_key       = "goatty_mod+c"   # goatty_mod is Ctrl+Shift by default (§3.10)
paste_key      = "goatty_mod+v"
target         = "clipboard"     # "clipboard" | "primary" | "both"
confirm_multiline_paste = false  # ask before pasting several lines without bracketed paste
```

### 3.10 Keys

**Goal:** GoaTTY's shortcuts never take a key that a program needs.
*(Decided 2026-11-21.)*

GoaTTY works like kitty: there is **no prefix key**. Every GoaTTY shortcut is
`goatty_mod` plus one key, and `goatty_mod` is Ctrl+Shift by default, the same
as kitty's `kitty_mod`. Where kitty has the same action, GoaTTY uses kitty's
key. Every other key goes to the program.

| Key                                                | GoaTTY action                                        | kitty's default on that key |
| -------------------------------------------------- | ---------------------------------------------------- | --------------------------- |
| Ctrl+Shift+C, Ctrl+Shift+V                         | copy, paste (§3.9)                                   | the same                    |
| Ctrl+Shift+Up/Down, PageUp/PageDown, Home/End      | scroll the scrollback                                | the same                    |
| Ctrl+Shift+= / Ctrl+Shift+- / Ctrl+Shift+Backspace | bigger, smaller, reset font size (per session, §3.4) | the same                    |
| Ctrl+Shift+Enter                                   | open a helper pane (§3.6)                            | new window (a split)        |
| Ctrl+Shift+W                                       | close the helper pane                                | close window                |
| Ctrl+Shift+] / Ctrl+Shift+[                        | focus the next / previous pane                       | next / previous window      |
| Ctrl+Shift+S                                       | session picker: switch session in this window        | paste from selection        |
| Ctrl+Shift+O                                       | make this agent an orchestrator (§3.5)               | pass selection to a program |
| Ctrl+Shift+F1                                      | help                                                 | show kitty's docs           |

```toml
[keys]
goatty_mod     = "ctrl+shift"     # like kitty_mod
session_picker = "goatty_mod+s"   # every shortcut can be rebound, or "" to turn it off
```

The name of every shortcut is in
[DOCUMENTATION.md §12](DOCUMENTATION.md#12-configuration).

---

## 4. Design rules

1. **The server owns all state; clients only render and send input.** Inside
   the server, one goroutine (an event loop) changes sessions and panes; PTY
   readers, socket handlers and MCP handlers send it requests with a reply
   channel, and never touch sessions directly.
2. **The terminal emulator sits behind our own interface** (`Write`, `Resize`,
   `Render`, `SendKey`, `Paste`, `Snapshot`), so swapping `tuios.dev/vt` for
   `charmbracelet/x/vt` is one adapter file.
3. **Every terminal gets `GOATTY_SESSION`, `GOATTY_PANE_ID` and
   `GOATTY_MCP_URL`** in its environment, so agents know where they are and
   where to call.
4. **A window is a native GUI client; GoaTTY's own screens are Bubble Tea
   programs** drawn into an emulator grid like any other program. The server
   has no screen.
5. **Compact first.** Every UI element must justify its rows; the default
   view is content + one status line.
6. **Sessions start as terminals; one agent per session or sub-session; each
   orchestrator manages only its own specialists.**
7. **Skills are scoped per sub-session** and limited to the specialist's
   subtag. GoaTTY's metadata never goes into `SKILL.md`.
8. **Secrets never reach a log.** Helper-pane input is never written anywhere,
   and everything else is redacted before it reaches a file or an agent
   (§3.7).
9. **Never take a program's keys.** Like kitty, GoaTTY has no prefix key and
   binds only `goatty_mod` (Ctrl+Shift) combinations; Ctrl+C, Ctrl+V and
   everything else go to the program.
10. **Frames carry cells, and only the ones that changed.** The socket
    protocol sends the emulator's state (cells, cursor, modes): a full snapshot
    on attach, then diffs of the changed cells, which the window draws. Nothing
    between server and window is pre-rendered ANSI text. *(Diffs decided
    2026-11-21.)*

---

## 5. Tech stack

| Need                                            | Library                                                                      |
| ----------------------------------------------- | ---------------------------------------------------------------------------- |
| Window, drawing, input, clipboard               | Gio (`gioui.org`; cgo, build with `-tags novulkan` without `vulkan-headers`) |
| Fonts                                           | `github.com/go-text/typesetting`, `golang.org/x/image`                       |
| GoaTTY's screens (picker, prompts, status line) | `charm.land/bubbletea/v2`                                                    |
| Styling, layout                                 | `charm.land/lipgloss/v2`                                                     |
| Widgets (picker, viewport)                      | `charm.land/bubbles/v2`                                                      |
| Real shells                                     | `github.com/creack/pty`                                                      |
| Terminal emulator                               | `tuios.dev/vt` (fallback `github.com/charmbracelet/x/vt`)                    |
| Client/server transport                         | `net` Unix socket, newline-delimited JSON                                    |
| MCP server                                      | `github.com/modelcontextprotocol/go-sdk/mcp`                                 |
| Markdown (skills viewer)                        | `charm.land/glamour/v2`                                                      |
| Skills hot reload                               | `github.com/fsnotify/fsnotify`                                               |
| Skill frontmatter                               | `go.yaml.in/yaml/v3`                                                         |
| Config                                          | `github.com/BurntSushi/toml`                                                 |
| Hyprland IPC                                    | `hyprctl -j` (or the Hyprland socket directly)                               |

API notes for the Charm libraries: [CHARM_API_GUIDE.md](CHARM_API_GUIDE.md).

### Target layout

```
cmd/goatty/main.go     # opens a window (picker or --auto); new, attach, ls, log, kill, server
internal/server        # daemon: event loop, sessions, socket listener
internal/protocol      # client⇄server messages (JSON)
internal/session       # sessions, sub-sessions, last_touched, persistence
internal/pane          # PTY + emulator adapter, helper panes
internal/window        # native window: renderer, fonts, input, selection, clipboard
internal/ui            # GoaTTY's screens as Bubble Tea programs: picker, prompts, viewer, status line
internal/transcript    # <entry>/<prompt>/<result> writer, reader, search
internal/agents        # per-agent commands, state detection, integrations
internal/hypr          # Hyprland IPC: find workspaces, open windows silently
internal/mcpserver     # MCP tools and the bridge to the event loop
internal/skills        # skills, specialist profiles, tags/subtags, sources
internal/config        # config.toml
```

---

## 6. Milestones and versions

Each version is shippable on its own and ends with a **gate**: a concrete test
that has to pass before the next version starts.

| Version | Codename       | Theme                                        | Gate                                                                                               |
| ------- | -------------- | -------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| v0.1    | **Kid**        | a native terminal window, single process     | `vim`, `htop`, `claude` run correctly in a GoaTTY window; copy/paste work                          |
| v0.2    | **Herd**       | server + windows, detach/attach              | close the window, reopen, the same `htop` is still running                                         |
| v0.3    | **Homecoming** | session resume, picker, auto mode, Hyprland  | three `SUPER+Enter` windows come back as the same three sessions                                   |
| v0.4    | **Bleat**      | MCP server                                   | an agent reads another session's screen and sends it a command                                     |
| v0.5    | **Pasture**    | helper panes for interactive input           | an agent runs `sudo`, you type the password, the agent gets exit 0, the password is logged nowhere |
| v0.6    | **Scribe**     | transcripts and agent state detection        | `goatty log` shows correct entries; states are right during a real Claude Code turn                |
| v0.7    | **Shepherd**   | orchestrators + specialists, skills, subtags | the orchestrator runs two specialists in their own windows on its workspace; both report back      |
| v0.8    | **Hibernate**  | cold resume across reboots                   | reboot; shells come back with scrollback, agents and editors relaunch, nothing else restarts       |
| v1.0    | **GOAT**       | fonts, images, config, packaging             | AUR package installs and passes the full run-through twice                                         |

Milestones (for GitHub): **M1 Usable terminal** = v0.1 · **M2 Never lose a
session** = v0.2 + v0.3 · **M3 Agents drive** = v0.4 to v0.7 · **M4 Survives
reboots** = v0.8 · **M5 Release** = v1.0.

---

## 7. Tasks

Checkboxes are the work; each has a **done when**. Task IDs follow the
version (`1.4` belongs to v0.1, `R.2` to v1.0).

### v0.0: Foundations ✅

- [x] **0.1** Go module, Bubble Tea v2 + Lip Gloss v2, builds clean.
- [x] **0.2** Under-construction page (`View() tea.View`, quit key).
- [x] **0.3** README, CONTRIBUTING, Charm API guide, learning resources, vision.
- [x] **0.4** Move to the target layout (`cmd/goatty`, `internal/…`).
  *Done when:* `go build ./...` and `go vet ./...` pass and `go run ./cmd/goatty` shows the page.

### v0.1 Kid: a native terminal window

- [x] **1.1** Pick the GUI toolkit: build the same spike in Gio and in
  Ebitengine (a Wayland window that draws a grid of monospace cells from a font
  and receives key presses) and compare Wayland support, text quality, input
  methods, clipboard and frame time. *Done when:* the choice and the reasons
  are written into §3.1.
- [x] **1.2** `pane.New(cmd, cols, rows)` spawns `$SHELL` with
  `pty.StartWithSize` and the `GOATTY_*` env vars. *Done when:* code can write
  `ls\n` and read the output.
- [x] **1.3** Emulator interface + `tuios.dev/vt` adapter; emulator replies
  (cursor position, device attributes) go back to the PTY. *Done when:* a test
  feeds `printf` output and reads the right cells.
- [x] **1.4** Window and renderer: draw the emulator's cells (colours,
  bold/italic, wide characters, cursor shapes) with the configured font; window
  class `goatty` and a title. *Done when:* bash's prompt and `ls --color` look
  right.
- [x] **1.5** Redraw only when something changed, at most ~60 fps. *Done
  when:* `yes` doesn't freeze the window.
- [x] **1.6** Keys: encode key presses for the program (legacy encoding, plus
  the kitty keyboard protocol through `vt.EncodePaneKey`); GoaTTY's own
  shortcuts are Ctrl+Shift combinations, as in kitty (§3.10). *Done when:*
  arrows, `ctrl+a`, `ctrl+c` and `tab` work in bash and vim.
- [x] **1.7** Resize: window pixels → columns and rows (cell size from the
  font), then the PTY and the emulator together. *Done when:* `tput cols`
  matches after Hyprland re-tiles the window.
- [x] **1.8** Shell exit closes the window cleanly. *Done when:* `exit` leaves
  no orphan processes.
- [x] **1.9** Mouse selection: drag (Shift+drag when the program enabled mouse
  reporting, `term.HasMouseMode()`), double-click word, triple-click line,
  highlight, selection into the scrollback; text taken from the cells with
  trailing spaces trimmed and soft wraps joined. *Done when:* selecting a long
  wrapped command gives one line.
- [ ] **1.10** Copy: copy on select (default on, `[clipboard] copy_on_select`)
  and `ctrl+shift+c`, to the Wayland clipboard and/or primary selection per
  `target` (primary selection is not in Gio: own `zwp_primary_selection`
  code or `wl-copy --primary`); `copied N chars` in the status line. *Done when:* `wl-paste`
  prints the selection, with copy on select both on and off.
- [x] **1.11** Paste: `ctrl+shift+v` goes through `vt.SanitizePaste` and
  bracketed paste; optional multi-line confirmation; `ctrl+c` and `ctrl+v`
  always reach the program. *Done when:* pasting text that contains
  `ESC[201~; echo injected` into bash runs nothing until you press Enter, and
  `ctrl+v` in bash still inserts the next character literally.
- [x] **1.12** GoaTTY screens: run a Bubble Tea program in-process, feed its
  output into an emulator grid and draw it in the window (the
  under-construction page is the first one). *Done when:* the page shows in a
  GoaTTY window and quits on its key.
- [ ] **1.13** 🚦 **Gate:** `vim`, `htop`, `less`, `claude`, `codex` all render
  and accept input in a GoaTTY window, and copy/paste work (a selection lands
  in the clipboard, Ctrl+Shift+V pastes safely, Ctrl+V reaches the program). If
  Claude Code's input line is wrong, switch to the x/vt adapter before going
  further.

### v0.2 Herd: server and windows

- [x] **2.1** `internal/protocol`: messages `hello`, `list_sessions`,
  `create_session`, `attach`, `detach`, `input`, `resize`, `frame`,
  `session_event`. Versioned (`proto: 1`). *Done when:* round-trip unit tests pass.
- [x] **2.2** `goatty server`: Unix socket at `$XDG_RUNTIME_DIR/goatty/goatty.sock`
  (mode `0600`), single event loop owning sessions. *Done when:* `goatty server`
  runs and accepts connections.
- [x] **2.3** Move terminals from the window into the server; the server sends
  cell frames (a full snapshot on attach, then diffs of the changed cells).
  *Done when:* a window draws a terminal it doesn't own, and typing one
  character sends a few cells, not a whole screen.
- [x] **2.4** A window starts the server if the socket is missing (`setsid`,
  logs to `$XDG_STATE_HOME/goatty/server.log`). *Done when:* the first
  `goatty` after a fresh boot just works.
- [x] **2.5** Detach on window close (closing the window never sends SIGHUP to
  the shell). *Done when:* closing the Hyprland window leaves `htop` running in `goatty ls`.
- [x] **2.6** Multiple windows per session: input from any; the grid fits
  the smallest attached window; font size is per session (§3.4). *Done
  when:* two windows mirror one session, the bigger one shows blank space
  instead of cutting text off, and closing the smaller one lets the grid
  grow.
- [ ] **2.7** 🚦 **Gate:** run `htop`, close the window, reopen with
  `goatty attach <name>`: same process (same PID), screen restored.

### v0.3 Homecoming: session resume and Hyprland

- [x] **3.1** Session metadata: `letter`, `name` (asked on create, default
  `<letter>1`; sub-sessions named `<letter>2`, `<letter>3`, … without asking),
  `kind`, `created_at`, `last_touched_at`, `attached_clients`.
  `last_touched_at` counts only human keystrokes, pastes and Enter.
  *Done when:* `goatty ls` sorts by last touched, Enter at the name prompt of
  a second session gives `B1`, and re-tiling Hyprland changes no
  `last_touched_at`.
- [x] **3.2** Session picker (Bubbles `list`): tree with `★` orchestrators and
  nested `◆` specialists (not selectable on their own), `● attached` marker,
  relative time, `+ new session`, filter by typing, `ctrl+x` to kill. Prompt:
  *"Which session do you want to resume?"* *Done when:* picking attaches;
  Enter on `+ new` asks for a name, then creates the session.
- [x] **3.3** `--auto` mode: most recently touched **unattached** session,
  else create a new one, named automatically; `--auto-with-naming` asks for
  the name instead. *Done when:* `goatty -a` in two windows gives two
  sessions without asking.
- [x] **3.4** CLI: `new`, `attach`, `ls`, `kill`; `config.toml` `[resume] mode = "auto"`.
  *Done when:* each command works from a script, and `goatty --help` prints
  the text in DOCUMENTATION.md §4.
- [x] **3.5** Compact status line: session · agent state · clients;
  Ctrl+Shift+F1 shows help; Ctrl+Shift+S opens the picker to **switch**
  session in the same window. *Done when:* switching keeps both sessions running.
- [ ] **3.6** Window titles (`goatty: <session>`, `goatty: <session> › <sub>`);
  document Hyprland binds and a window rule example in the README.
  *Done when:* `hyprctl clients` shows the names.
- [ ] **3.7** `internal/hypr`: find a window's workspace (`hyprctl clients -j`,
  by PID or title) and open a window on a given workspace without focusing it
  (`[workspace N silent]`). *Done when:* from a script, a window opens on
  workspace 1 while you stay on workspace 2.
- [ ] **3.8** 🚦 **Gate:** with `SUPER+Enter` bound to `goatty --auto`: open
  three windows (three sessions), close all, press `SUPER+Enter` three times,
  get the same three sessions back, most recent first.

### v0.4 Bleat: MCP server

- [x] **4.1** MCP server in the daemon (`127.0.0.1:7777`, port from config),
  Streamable HTTP. *Done when:* MCP Inspector connects.
- [x] **4.2** Bridge: handlers send `{action, args, reply chan}` to the event
  loop and `select` on reply / `ctx.Done()` / a 5 s timeout.
- [x] **4.3** Caller identity from a `caller` argument (filled from
  `$GOATTY_SESSION` / `$GOATTY_PANE_ID`).
- [x] **4.4** Tools: `list_sessions`, `new_session`, `read_pane` (last N lines,
  ANSI stripped), `send_text` (bracketed paste + optional submit).
- [x] **4.5** Optional token (`[mcp] token`, `token_file` or `token_env`; at
  most one), off by default; required when `listen` isn't localhost. *Done
  when:* with a token set, a request without it is refused and an agent
  started by GoaTTY still connects.
- [ ] **4.6** 🚦 **Gate:** Claude Code (added with `claude mcp add --transport
  http goatty …`) reads another session's screen and runs a command there.

### v0.5 Pasture: helper panes

- [x] **5.1** Helper panes inside a session or sub-session, as splits of the
  window (like tmux panes): the agent's terminal on top, helper panes stacked
  below. *Done when:* a session shows
  and closes a helper pane.
- [x] **5.2** MCP `open_input_pane(command, reason)`: open the pane, run the
  command, notify (normal urgency, hides by itself), wait for exit, return exit
  code + last lines, close the pane.
- [x] **5.3** Helper-pane input is never logged; transcripts get only the
  command, `by` and the exit code. *Done when:* a test types a fake password
  and `rg` over `~/.local/state/goatty` doesn't find it.
- [x] **5.4** Ctrl+Shift+Enter opens a helper pane by hand, Ctrl+Shift+W
  closes it, and Ctrl+Shift+] / Ctrl+Shift+[ move focus between panes.
- [ ] **5.5** 🚦 **Gate:** an agent runs `sudo true` through
  `open_input_pane`, you type your password, the agent receives exit code 0,
  and the password appears nowhere on disk.

### v0.6 Scribe: transcripts and agent state

- [x] **6.1** Transcript writer: `<entry>`/`<prompt>`/`<result>` format,
  escaping, truncation, one file per session and sub-session, capped at
  `[transcripts] max_size` (oldest entries dropped). *Done when:* golden-file
  tests pass and a transcript never grows past the cap.
- [x] **6.2** Shell integration (OSC 133) injected into zsh and bash started by
  GoaTTY; marks become entries with cwd and exit code. *Done when:* `ls -la`
  produces the example entry from §3.7.
- [x] **6.3** Agent turns: `<prompt>` = submitted text, `<result>` = the
  answer once the state settles, from the agent's log when it has one
  (Claude Code's JSONL), else from the screen; entries carry
  `agent_session`. *Done when:* one Claude Code turn appears as one entry
  with the full answer, even one longer than the screen.
- [x] **6.4** `goatty log <session> [--sub NAME] [--tail N] [--grep PATTERN]`
  and MCP `read_transcript(session, sub?, tail?, grep?)`.
- [x] **6.5** Agent state detection for Claude Code: hooks calling `goatty
  report-state` (which also report Claude's `session_id`), screen patterns,
  foreground process; states `working` /
  `idle` / `blocked` / `done` / `unknown`. *Done when:* the status line follows
  a real turn and an approval prompt shows `blocked`.
- [ ] **6.6** Add AGY (hook reporting `conversationId`) and Pi (extension);
  research and add Codex and OpenCode: integration, resume command, session
  id, screen patterns. Recognise agents by integration, then process name,
  then (fallback) an interpreter's command line (§3.8). *Done when:* each has
  a row filled in §3.8, and `pi` is recognised although it runs under node.
- [x] **6.7** Notifications: `notify-send` (normal urgency, hides by itself)
  when an agent becomes `blocked` or `done`, skipped when its window is
  focused; `[notify] on` setting. *Done when:* a Claude Code turn finishing in
  a background window shows exactly one notification.
- [x] **6.8** Block agents in helper panes: an agent detected as a helper
  pane's foreground process is killed with `agents can't run in helper
  panes`; `open_input_pane` refuses agent commands. *Done when:* typing
  `claude` in a helper pane ends it with that message.
- [x] **6.9** Redaction (§3.7): known values from secret-named env vars
  and the MCP token, gitleaks default rules, GoaTTY's command-shape rules,
  `[transcripts.redact]`; applied to transcripts, snapshots, `session.json`,
  the server log, `read_transcript` and `read_pane`; commands starting with
  a space are skipped; state files `0600` in a `0700` folder. *Done when:*
  after `export GITHUB_TOKEN=ghp_…; echo $GITHUB_TOKEN`, curl with a Bearer
  header and `git clone https://user:pass@…`, `rg` over
  `~/.local/state/goatty` finds none of the secrets.
- [ ] **6.10** 🚦 **Gate:** a shell session and a Claude Code session run for
  ten minutes; `goatty log --tail 5` shows the right entries and the states
  were correct throughout.

### v0.7 Shepherd: orchestrator and specialists

- [x] **7.1** Orchestrator role: on every agent launch, ask whether to make
  it an orchestrator (default no: a free agent); Ctrl+Shift+O promotes a free
  agent later, with the warning when it lacks orchestration skills;
  specialists can't be promoted; several orchestrators, each managing only its
  own specialists. *Done when:* two orchestrators each run their own
  specialist, and Ctrl+Shift+O in a sub-session is refused.
- [x] **7.2** Skills loader: plain `SKILL.md` folders from `[skills] sources`;
  `tags.yaml` (built-in defaults + user additions, two levels, unique
  subtags) and `skills.yaml` (skill → subtags); hot reload with fsnotify.
  *Done when:* an untagged skill shows as untagged, and a nested subtag in
  `tags.yaml` is rejected with a clear error.
- [x] **7.3** Specialist profiles (`specialists/<name>/SPECIALIST.md`) and MCP
  `list_specialists`. *Done when:* a profile whose default skills are outside
  its subtag fails validation.
- [x] **7.4** Subtag enforcement, `list_skills(subtag)` and
  `search_skills(tag | subtag | text)`; skills outside the specialist's subtag
  are rejected with the list of valid ones.
- [x] **7.5** `skills_chooser = "orchestrator" | "user"` and the multi-select
  picker. *Done when:* both modes start a specialist with the expected skills.
- [x] **7.6** `spawn_agent(specialist, task, skills?)`: only from an
  orchestrator (specialists get an error); creates a sub-session (a terminal)
  in the caller's session, opens its window on that orchestrator's
  workspace silently, starts the agent, sends the first prompt; returns the
  sub-session id and transcript path.
- [x] **7.7** Per-sub-session skill scoping for `list_skills`, `read_skill`
  and `skill://{name}`. *Done when:* two specialists see different skills.
- [x] **7.8** `report_result`, `send_task` (a follow-up task) and
  `close_subsession` (allowed, discouraged).
- [x] **7.9** `list_subsessions` with state, last report and transcript path.
- [x] **7.10** Resuming the orchestrator session reopens every sub-session
  window on its workspace. *Done when:* closing all windows and running
  `goatty --auto` brings back the orchestrator and both specialists.
- [x] **7.11** Research per-agent skill isolation, so `[skills] sources` also
  holds for agents that load skill folders natively.
- [x] **7.12** Ship an `orchestration` skill (when to delegate, choosing a
  specialist and skills, catching up: report → transcript → screen, not
  closing specialists) and two example specialists.
- [x] **7.13** `[orchestration] max_orchestrators` and `max_specialists` (0 =
  no limit); at a limit, refuse with `max orchestrators reached (N)` or
  `max specialists reached for this orchestrator (N)`. *Done when:* with
  `max_specialists = 1`, a second `spawn_agent` from one orchestrator is
  refused while another orchestrator can still spawn.
- [x] **7.14** When an orchestrator's agent exits, end its specialists and
  close their sub-sessions and windows; the session becomes a free session
  with a shell. *Done when:* quitting the orchestrator's `claude` closes both
  specialist windows and leaves a shell.
- [ ] **7.15** 🚦 **Gate:** while you watch something on workspace 2, the
  orchestrator on workspace 1 spawns two specialists with different subtags
  (one with skills chosen by the orchestrator, one by you in the picker); their
  windows open on workspace 1 without stealing focus; each sees only its own
  skills; a specialist's attempt to spawn is rejected; both report back and the
  orchestrator summarises their work.

### v0.8 Hibernate: cold resume across reboots

- [x] **8.1** Persist the session tree to `session.json` files (§3.7): names,
  kinds, cwd, commands, agents, timestamps, Hyprland workspace; written on
  change, debounced.
- [x] **8.2** Scrollback snapshots (`scrollback.snap`) on shutdown and every N
  minutes, compressed and size-capped.
- [x] **8.3** On server start, saved sessions show as **sleeping** (`◌`) in the
  picker; attaching starts a fresh shell in its cwd and shows the old
  scrollback above a `── resumed <date> ──` divider.
- [x] **8.4** Per-session shell history (`HISTFILE` per session), so ↑ in a
  resumed shell shows that session's commands. *Done when:* two resumed
  sessions have different histories.
- [x] **8.5** Relaunch policy: record each terminal's foreground command line
  (`/proc/<pid>/cmdline`) and cwd in `session.json`; on resume relaunch
  **agents** with their resume command and saved id (§3.8) and **editors** from
  `[resume] relaunch_editors` with the same command line; anything else gets
  the "not restarted" note. *Done when:* a session that ran `htop` comes back
  as a shell with the note, and one that ran `nvim main.go` reopens `main.go`.
- [x] **8.6** An orchestrator session comes back with its specialists in their
  windows, each agent resumed with its own resume command.
- [x] **8.7** Optional systemd user unit (`goatty.service`) or Hyprland
  `exec-once = goatty server`.
- [x] **8.8** Restore each window to its saved Hyprland workspace.
- [ ] **8.9** 🚦 **Gate:** reboot; `goatty --auto` brings back the last
  session tree: shells with their scrollback and history, Claude Code
  conversations resumed, `nvim` reopened, and `htop` **not** restarted.

### v1.0 GOAT: release

- [x] **R.1** Config file complete with defaults: `goatty_mod` and key bindings, shell, resume
  mode, skills chooser and sources, orchestration limits, MCP listen address
  and token, transcript size, agent commands, clipboard, `[font]`,
  `[window]`, `[colors]`, notifications; exactly the options documented in
  DOCUMENTATION.md §12.
- [x] **R.2** Clean shutdown: SIGHUP every process group, close PTYs,
  `http.Server.Shutdown`, restore the terminal; no orphans.
- [ ] **R.3** CI on GitHub Actions: `go vet`, `gofmt`, `go test -race`.
- [ ] **R.4** Releases with GoReleaser; AUR package `goatty-bin`.
- [x] **R.5** Docs: README with Hyprland setup, a GIF, and a man page;
  DOCUMENTATION.md matches what shipped.
- [ ] **R.6** Fonts: ligatures and colour emoji (shaping with
  `go-text/typesetting`, fallback to an emoji font). *Done when:* `->` and
  `!=` join in a ligature font and 🐐 draws in colour.
- [x] **R.7** Images: draw kitty graphics protocol images (and sixel) from the
  emulator's image state. *Done when:* `kitten icat` shows a picture in a
  GoaTTY window and it scrolls with the text.
- [ ] **R.8** 🚦 **Gate:** fresh Arch install → `yay -S goatty-bin` → the full
  run-through passes twice.

### Later (unscheduled)

- Git worktree per specialist (`spawn_agent --worktree`).
- Remote sessions over SSH (Wish v2): attach to a server on another machine.
- Search across every transcript (`goatty log --all --grep`).
- Splits and tabs inside a GoaTTY window, for desktops without tiling.
- A text-mode client (Bubble Tea, cells drawn as ANSI) to attach over SSH or
  from a plain TTY: not before v1.1 *(decided 2026-11-21)*.

---

## 8. Open questions

None right now; new questions go here. Research that is still left lives in
the tasks: 1.1 (GUI toolkit), 4.5 (how each agent sends an MCP header), 6.6
(Codex and OpenCode) and 7.11 (per-agent skill isolation).

**Decided (2026-11-21, second round):**

- Agent answers come from the agent's own log when it has one, otherwise from
  the screen (§3.7).
- GoaTTY's own screens are Bubble Tea programs (§3.1).
- No prefix key: GoaTTY's shortcuts are Ctrl+Shift combinations like kitty's,
  on kitty's key wherever the action matches (§3.10).
- When an orchestrator's agent exits, its specialists exit too and the session
  goes back to a shell (§3.5).
- Agents are blocked in helper panes: GoaTTY kills one that starts there
  (§3.6).
- Resume ids come from each agent's integration and are saved in
  `session.json` and the transcript; with no id, the agent's continue flag
  (§3.8).
- No extra UI: the window is the session plus one status line (§3.2).
- `goatty --auto` names new sessions automatically; `--auto-with-naming` asks
  (§2).
- Agents are recognised by their integration, then the process name, then,
  as a fallback, an interpreter's command line (§3.8).
- The GUI toolkit is Gio: native Wayland, clipboard and input methods, the
  same text library, on-demand redraws (§3.1, task 1.1).
- Secrets are redacted before anything reaches disk or an agent: known values
  of secret-named env vars, gitleaks' rules, and GoaTTY's command-shape rules
  (§3.7).
- Every config option, with its default, is documented in DOCUMENTATION.md
  §12, including the new `[font]`, `[window]` and `[colors]` sections and a
  name for each shortcut in `[keys]`; copy and paste keys default to
  `goatty_mod+c` and `goatty_mod+v`.

**Decided (2026-11-21):**

- Frames send a full snapshot on attach, then only the cells that changed
  (§4, rule 10).
- With several windows on one session, the grid fits the smallest window (at
  first the most recently used window decided, but that cut the text off in
  the others); font size belongs to the session (§3.4).
- GoaTTY asks for a session's name with a default (`A1`, `B1`, …);
  sub-sessions are named automatically (`A2`, `A3`, …) (§2).
- Any number of orchestrators, each managing only its own specialists; none is
  frozen when another starts; optional limits per user and per orchestrator;
  specialists can't be promoted (§3.5).
- Every agent launch asks whether to make it an orchestrator (default no);
  agents that are neither orchestrator nor specialist are free agents, in free
  sessions (§2, §3.5).
- Helper panes are splits of the window, like tmux panes (§3.6).
- Transcripts are capped at 1 MB by default, configurable; the oldest entries
  are dropped (§3.7).
- Ligatures, colour emoji and kitty-protocol images by v1.0 (§3.1).
- A text-mode client comes no earlier than v1.1 (§7, Later).
- MCP listens on localhost with no token by default; a token can come from the
  config, a file or an environment variable (§3.4).

**Decided (2026-11-20):**

- Auto mode creates a new session when every session is attached (§3.4).
- `last_touched_at` counts only human keystrokes, pastes and Enter (§3.3).
- Sessions start as terminals; one agent per session or sub-session; panes are
  only for interactive input (§2, §3.6).
- Specialists live in sub-sessions of the orchestrator session, open in their
  own windows on the orchestrator's workspace, and resume with it (§3.2, §3.3).
- Ctrl+Shift+O promotes an agent to orchestrator, with a warning (§3.5). (The
  first-agent and one-orchestrator rules were replaced on 2026-11-21.)
- Only orchestrators can spawn specialists; one level deep (§3.5).
- The orchestrator chooses a specialist's skills by default; the user can be
  the chooser instead (§3.5).
- A session becomes an agent session when you launch an agent in it (§2).
- Agents notify you when they become `blocked` or `done` (§3.5).
- Two-level taxonomy, tags → subtags, with built-in defaults you can extend;
  specialists use subtags, tags are only for search; a specialist loads any
  number of skills with its subtag (§3.5).
- GoaTTY's skill metadata lives in YAML (`tags.yaml`, `skills.yaml`);
  `SKILL.md` stays in plain Claude Code format (§3.5).
- Specialist profiles are Markdown folders in Claude Code skill format (§3.5).
- Skill sources (GoaTTY, Claude global, Claude project) are a setting (§3.5).
- A specialist stays open after reporting; closing it is the orchestrator's
  call and discouraged; catching up goes report → transcript → screen (§3.5).
- Transcripts use `<entry>`/`<prompt>`/`<result>` tags (§3.7).
- GoaTTY is its own terminal emulator: a native Wayland window, with no other
  terminal in between (§3.1).
- Copy on select is on by default and can be turned off; Ctrl+Shift+C copies
  and Ctrl+Shift+V pastes (sanitized, bracketed); Ctrl+C and Ctrl+V always go
  to the program (§3.9).
- Supported agents: Claude Code, Codex, AGY, Pi and OpenCode (§3.8).
- Cold resume restores shells (scrollback + history); it relaunches only
  agents (with their own resume command, task not re-sent) and editors;
  nothing else is restarted (§3.3).

---

## 9. References

- Original plan: *Go Agent TUI: 3-Day Build Roadmap* (2026-11-17). This
  document reorders it around the server, resume, Hyprland, orchestration and
  transcript pillars.
- Reference projects: [TUIOS](https://github.com/Gaurav-Gosain/tuios) (Go +
  Bubble Tea v2 + VT + PTY), tmux and zellij (session/attach model).
- [Hyprland wiki: binds, window rules, IPC](https://wiki.hypr.land/)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) ·
  [creack/pty](https://pkg.go.dev/github.com/creack/pty) ·
  [tuios.dev/vt](https://pkg.go.dev/tuios.dev/vt)
