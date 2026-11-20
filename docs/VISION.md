# GoATUI Vision

> One Go binary: a **session server** that keeps terminals and coding agents
> alive, and a **compact client** that attaches to them, built to live inside
> a Hyprland tile rather than to replace one.

Status: pre-alpha (`v0.0`). Last updated: 2026-11-20.

---

## 1. What GoATUI is

GoATUI is a terminal workspace for running and managing coding agents
(Claude Code, Codex, aider…). It has three jobs:

1. **Keep sessions alive.** A background server owns the shells and agents, so
   closing a window never kills an agent mid-task.
2. **Resume anywhere.** Opening a terminal asks the server what's running and
   lets you pick up any session, the way `claude --resume` picks up a
   conversation.
3. **Orchestrate specialists.** An orchestrator agent delegates tasks to
   specialist agents, each in its own session with its own skills, through an
   MCP server (open sessions, send text, read output, report results).

### What makes it different

Most multiplexers (tmux, zellij) assume they **are** the window manager: they
split one big terminal into panes. On Arch + Hyprland the compositor already
tiles windows, and does it better. GoATUI flips this around:

| Multiplexer way                    | GoATUI way (Hyprland mode)                          |
| ---------------------------------- | --------------------------------------------------- |
| One terminal window, many panes    | Many Hyprland windows, **one session each**         |
| Split with a prefix key            | Split with Hyprland (`SUPER+Enter`, dwindle/master) |
| Chrome: tab bar, sidebar, borders  | **Compact**: content plus one status line           |
| Detach is an advanced feature      | Detach is the default: closing a window detaches    |

Built-in splits and tabs still exist (for a plain TTY, SSH, or other desktops),
but they are optional, not the core.

---

## 2. The four pillars

### 2.1 Compact and Hyprland-native

**Goal:** a GoATUI window should feel like a plain terminal that happens to
never lose its state.

- **Compact mode is the default:** no borders, no tab bar, no sidebar. The
  session fills the window, plus **one status line** (session name, agent
  state, attached clients). Toggle extra UI with a key.
- **One client per window, one session per client.** Hyprland tiles the
  windows; GoATUI never splits inside one unless asked.
- **Window title = session name** (`tea.View.WindowTitle`, e.g.
  `goatui: api-refactor`), so Hyprland window rules and `hyprctl clients` can
  identify sessions.
- **Hyprland keybinds** (documented, not required):
  ```ini
  bind = SUPER, Return,       exec, kitty -e goatui --auto   # resume last session
  bind = SUPER SHIFT, Return, exec, kitty -e goatui          # pick a session
  bind = SUPER ALT, Return,   exec, kitty -e goatui new      # always a new session
  ```
- **Optional Hyprland IPC (later):** read `$HYPRLAND_INSTANCE_SIGNATURE` and the
  Hyprland socket to restore *which workspace* each session lived on, so a
  session can reopen on its workspace after a reboot.

### 2.2 Terminal session resume

**Goal:** `claude --resume`, but for terminals.

What "resume" means, in two levels:

| Level                          | When                                          | What comes back                                     |
| ------------------------------ | --------------------------------------------- | --------------------------------------------------- |
| **Live resume** (v0.3)         | server still running (window closed, crash of the client, Hyprland restart) | everything: the same processes, screen, scrollback and agent mid-task |
| **Cold resume** (v0.7)         | after a reboot or server restart              | name, cwd, command, layout, saved scrollback; the shell/agent is **restarted** in the same place (and `claude --resume` / `--continue` is used for Claude Code panes) |

Each session records: `id`, `name`, `cwd`, `command`, `created_at`,
**`last_touched_at`** (last keystroke or resize from a client), agent state,
and the number of attached clients.

### 2.3 Client/server architecture

**Goal:** the server owns state; clients are thin and disposable.

```
 Hyprland window 1        Hyprland window 2        Claude Code in a pane
 ┌────────────────┐       ┌────────────────┐       ┌──────────────────┐
 │ goatui client  │       │ goatui client  │       │  MCP tool calls  │
 └───────┬────────┘       └───────┬────────┘       └────────┬─────────┘
         │ Unix socket (JSON)     │                         │ HTTP (MCP)
         ▼                        ▼                         ▼
 ┌──────────────────────────────────────────────────────────────────────┐
 │ goatui server (daemon)                                                │
 │  sessions ─► panes ─► PTY + terminal emulator (scrollback, snapshot)  │
 │  MCP server · skills loader · agent state detection · persistence    │
 └──────────────────────────────────────────────────────────────────────┘
```

**Startup flow:**

```
$ goatui
  ├─ connect to $XDG_RUNTIME_DIR/goatui/goatui.sock
  │    └─ not running? → start `goatui server` in the background, retry
  ├─ request: list_sessions
  ├─ no sessions        → create one, attach
  ├─ --auto             → attach to the most recently touched session
  │                       that has NO client attached; none? → create one
  └─ manual (default)   → picker: "Which session do you want to resume?"
                            ▸ api-refactor   claude   working   2 min ago
                              notes          zsh      idle      1 h ago
                              + new session
```

> **Why "no client attached" in auto mode:** in Hyprland you open a *second*
> window to work on something *else*. If auto mode picked a session that's
> already open, both windows would mirror the same session. Auto mode skips
> attached sessions; the manual picker shows them (marked `● attached`) in
> case you *want* to mirror.

**Worked example** (one existing session, `S1`, with no window open):

| Step | Action                       | Auto mode (`goatui --auto`)                       | Manual mode (`goatui`)                                   |
| ---- | ---------------------------- | ------------------------------------------------- | -------------------------------------------------------- |
| 1    | Open terminal **A**          | A resumes `S1` (last touched, unattached)         | Picker: `S1`, `+ new session` → pick `S1`; A shows `S1`   |
| 2    | Open terminal **B**          | `S1` is attached to A → B **creates `S2`**        | Picker: `S1 ● attached`, `+ new session`                 |
| 2a   | (manual) pick `S1`           | n/a                                               | A and B are **linked**: both show `S1`, typing in either reaches the same shell |
| 2b   | (manual) pick `+ new session`| n/a                                               | B gets a new `S2`, independent of A                      |
| 3    | Close A, then open **C**     | `S1` is unattached again and was touched last → C resumes `S1` | Picker lists `S1` and `S2` (`S2` marked attached if B is still open) |

Rule of thumb: **auto mode never links two windows to one session; manual
mode lets you choose to link or to create a new session.**

**CLI shape:**

```
goatui                 # picker (manual mode)
goatui --auto, -a      # resume last touched, unattached session
goatui new [name]      # new session, attach
goatui attach <name>   # attach by name or id
goatui ls              # list sessions (for scripts and Hyprland binds)
goatui kill <name>     # end a session
goatui server          # run the daemon in the foreground (debugging)
```

Config: `~/.config/goatui/config.toml` with `resume = "manual" | "auto"`, so
`goatui` alone can default to auto mode.

### 2.4 Orchestrator and specialists (skills per session)

**Goal:** one **orchestrator** agent delegates work to **specialist** agents.
Each specialist runs in its own session, with its own skills loaded from the
start.

```
 orchestrator session (S1)                          skills: orchestration
   │  spawn_agent(specialist="go-tester", task="add tests for pane.Resize")
   ├──────────────► specialist session (S2)          skills: go-testing, bubbletea
   │  spawn_agent(specialist="docs-writer", task="document the protocol")
   └──────────────► specialist session (S3)          skills: docs-style
            ▲                    │
            └── report_result ───┘   (or wait_for_idle + read_pane)
```

**Only the orchestrator delegates.** Delegation is exactly one level deep:
the orchestrator spawns specialists; a specialist calling `spawn_agent` gets an
error (`specialists cannot spawn agents`). *(Decided 2026-11-20.)*

**Specialist profiles are Markdown, in the same format as Claude Code skills**
*(decided 2026-11-20)*: one folder per specialist with a `SPECIALIST.md`
(YAML frontmatter + body), and extra files allowed, mirroring
`skills/<name>/SKILL.md`:

```
~/.config/goatui/
├── skills/
│   ├── go-testing/SKILL.md        # category: testing
│   ├── bubbletea/SKILL.md         # category: ui
│   └── lipgloss-layout/SKILL.md   # category: ui
└── specialists/
    ├── go-tester/SPECIALIST.md    # category: testing
    └── ui-builder/SPECIALIST.md   # category: ui
```

```markdown
---
name: ui-builder
description: Builds Bubble Tea views and Lip Gloss layouts.
category: ui                        # the team this specialist belongs to
agent: claude                       # which agent command to run (from config)
skills: [bubbletea, lipgloss-layout]  # defaults when nobody chooses
---
You are the UI specialist. Keep views compact; one status line max.
Report back with report_result when done.
```

**Skills belong to a category (team).** Every skill declares a `category` in
its frontmatter (`ui`, `ux`, `testing`, `docs`…). A specialist can load **as
many skills as it wants, but only from its own category**: a `ui` specialist
can't load a `testing` skill. GoATUI enforces this on every path (orchestrator
choice, user choice, defaults) and rejects out-of-category skills with an error
that lists the valid ones. *(Decided 2026-11-20.)*

**Who chooses a specialist's skills?** *(decided 2026-11-20)*

| Mode (`skills_chooser`) | Who picks                                   | Picker shown? |
| ----------------------- | ------------------------------------------- | ------------- |
| `"orchestrator"` (default) | the orchestrator passes `skills` in `spawn_agent` (it can browse them with `list_skills(category)`); if it passes none, the profile defaults apply | no |
| `"user"`                | the human, in a multi-select picker (*"Which skills should this agent load?"*), pre-checked with the orchestrator's choice or the defaults and limited to the specialist's category | yes, before the agent starts |

In `"user"` mode under Hyprland, the specialist's new window shows the picker
first and the agent starts once you confirm.

**How skills reach the agent** (agent-agnostic, works for Claude Code, Codex…):

- Each session stores its `skills` list. The MCP tools `list_skills` and
  `read_skill` are **scoped to the calling session** (identified via
  `GOATUI_SESSION`/`GOATUI_PANE_ID`), so a specialist only sees *its* skills.
- The first prompt GoATUI sends is built from the profile: role prompt + task +
  *"Your skills: go-testing, bubbletea. Read them with `read_skill` before
  starting."*
- Optional Claude-native adapter (later): start Claude Code in a per-session
  config so the skills are also loaded natively (to be researched; don't write
  into the project's own `.claude/skills/`, since other agents share it).

**Session metadata gains:** `role` (`orchestrator` | `specialist` | `plain`),
`specialist`, `skills`, `parent` (session id), `task`. The picker shows sessions
as a **tree**: orchestrators with their specialists nested underneath, each
with its state.

**Reporting back.** Specialists call `report_result(summary, status)`, which
marks them `done` and sends a message to the parent session. This is more
reliable than scraping the screen; `wait_for_idle` + `read_pane` remain as a
fallback for agents that don't call it.

---

## 3. Design rules

These replace the three rules of the original 3-day roadmap, updated for the
client/server split:

1. **The server owns all state; clients only render and send input.** Inside
   the server, one goroutine (an event loop) changes sessions and panes; PTY
   readers, socket handlers and MCP handlers send it requests with a reply
   channel, and never touch panes directly.
2. **The terminal emulator sits behind our own interface** (`Write`, `Resize`,
   `Render`, `SendKey`, `Paste`, `Snapshot`), so swapping `tuios.dev/vt` for
   `charmbracelet/x/vt` is one adapter file.
3. **Every pane gets `GOATUI_SESSION`, `GOATUI_PANE_ID` and `GOATUI_MCP_URL`**
   in its environment, so agents know where they are and where to call.
4. **The client is a Bubble Tea v2 program.** The server isn't one: it has no
   screen. That keeps `tea.Program` out of the daemon.
5. **Compact first.** Every UI element must justify its rows; the default
   view is content + one status line.
6. **Skills are scoped per session.** An agent sees only the skills its
   session was given; orchestrators decide, the human can always review.

---

## 4. Tech stack

| Need                         | Library                                   |
| ---------------------------- | ----------------------------------------- |
| Client TUI loop              | `charm.land/bubbletea/v2`                 |
| Styling, layout              | `charm.land/lipgloss/v2`                  |
| Widgets (picker, viewport)   | `charm.land/bubbles/v2`                   |
| Real shells                  | `github.com/creack/pty`                   |
| Terminal emulator per pane   | `tuios.dev/vt` (fallback `github.com/charmbracelet/x/vt`) |
| Client/server transport      | `net` Unix socket, newline-delimited JSON |
| MCP server                   | `github.com/modelcontextprotocol/go-sdk/mcp` |
| Markdown (skills viewer)     | `charm.land/glamour/v2`                   |
| Skills hot reload            | `github.com/fsnotify/fsnotify`            |
| Skill frontmatter            | `go.yaml.in/yaml/v3`                      |
| Config                       | `github.com/BurntSushi/toml`              |

API notes for the Charm libraries: [CHARM_API_GUIDE.md](CHARM_API_GUIDE.md).

### Target layout

```
cmd/goatui/main.go     # CLI: picker, --auto, new, attach, ls, kill, server
internal/server        # daemon: event loop, sessions, socket listener
internal/protocol      # client⇄server messages (JSON)
internal/session       # session model, last_touched, persistence
internal/pane          # PTY + emulator adapter
internal/client        # Bubble Tea client: compact view, picker
internal/layout        # optional split tree (non-Hyprland mode)
internal/mcpserver     # MCP tools and the bridge to the event loop
internal/skills        # skills loader and hot reload
internal/config        # config.toml
```

---

## 5. Milestones and versions

Each version is shippable on its own and ends with a **gate**: a concrete test
that has to pass before the next version starts.

| Version | Codename      | Theme                                   | Gate                                               |
| ------- | ------------- | --------------------------------------- | -------------------------------------------------- |
| v0.1    | **Kid**       | one real terminal, single process       | `vim`, `htop`, `claude` run correctly in GoATUI    |
| v0.2    | **Herd**      | server + client, detach/attach          | close the window, reopen, the same `htop` is still running |
| v0.3    | **Homecoming**| session resume: picker + auto mode, Hyprland | `SUPER+Enter` twice gives two different sessions; closing and reopening resumes the right one |
| v0.4    | **Pasture**   | optional splits and tabs (non-Hyprland) | a 4-pane layout by keyboard in a plain TTY         |
| v0.5    | **Bleat**     | MCP server and agent bridge             | Claude Code in a pane opens a new session and runs a command in it |
| v0.6    | **Shepherd**  | orchestrator + specialists, per-session skills | orchestrator spawns two specialists with different skills; both report back |
| v0.7    | **Hibernate** | cold resume across reboots              | reboot; `goatui --auto` brings back cwd, scrollback and the Claude conversation |
| v1.0    | **GOAT**      | polish, config, packaging               | AUR package installs and passes the full run-through twice |

Milestones (for GitHub): **M1 Usable terminal** = v0.1 · **M2 Never lose a
session** = v0.2 + v0.3 · **M3 Agents drive** = v0.5 + v0.6 · **M4 Survives
reboots** = v0.7 · **M5 Release** = v1.0.

---

## 6. Tasks

Checkboxes are the work; each has a **done when**. Task IDs follow the
version (`1.4` belongs to v0.1).

### v0.0: Foundations ✅

- [x] **0.1** Go module, Bubble Tea v2 + Lip Gloss v2, builds clean.
- [x] **0.2** Under-construction page (`View() tea.View`, quit key).
- [x] **0.3** README, CONTRIBUTING, Charm API guide, learning resources.
- [ ] **0.4** Move to the target layout (`cmd/goatui`, `internal/…`).
  *Done when:* `go build ./...` and `go vet ./...` pass and `go run ./cmd/goatui` shows the page.

### v0.1 Kid: one real terminal

- [ ] **1.1** Compact client skeleton: alt screen, `WindowSizeMsg`, one status
  line, window title. *Done when:* empty full-screen app opens and quits.
- [ ] **1.2** `pane.New(cmd, cols, rows)` spawns `$SHELL` with
  `pty.StartWithSize` and the `GOATUI_*` env vars. *Done when:* code can write
  `ls\n` and read output.
- [ ] **1.3** Emulator interface + `tuios.dev/vt` adapter; emulator replies
  (cursor position, device attributes) go back to the PTY. *Done when:* a test
  feeds `printf` output and reads the right cells.
- [ ] **1.4** Throttled redraw: the reader marks the pane dirty; a ~60 fps tick
  redraws only if dirty. *Done when:* `yes` doesn't freeze the UI.
- [ ] **1.5** Render the emulator screen; place the real cursor via
  `tea.View.Cursor`. *Done when:* prompt and colours look right.
- [ ] **1.6** Forward keys and bracketed paste; a prefix key (`ctrl+a`) is
  reserved for GoATUI. *Done when:* arrows, `ctrl+c`, `tab`, paste work in bash.
- [ ] **1.7** Resize PTY and emulator together. *Done when:* `tput cols`
  matches after resizing the Hyprland window.
- [ ] **1.8** Pane exit closes the app cleanly. *Done when:* `exit` quits with
  no orphan processes.
- [ ] **1.9** 🚦 **Gate:** `vim`, `htop`, `less`, `claude`, `codex` all render
  and accept input. If Claude Code's input line is wrong, switch to the x/vt
  adapter before going further.

### v0.2 Herd: server and client

- [ ] **2.1** `internal/protocol`: messages `hello`, `list_sessions`,
  `create_session`, `attach`, `detach`, `input`, `resize`, `frame`,
  `session_event`. Versioned (`proto: 1`). *Done when:* round-trip unit tests pass.
- [ ] **2.2** `goatui server`: Unix socket at `$XDG_RUNTIME_DIR/goatui/goatui.sock`
  (mode `0600`), single event loop owning sessions. *Done when:* `goatui server`
  runs and accepts connections.
- [ ] **2.3** Move panes from the client into the server; the server sends
  frames (full snapshot on attach, then diffs or throttled full frames).
  *Done when:* the client renders a pane it doesn't own.
- [ ] **2.4** Client auto-starts the server if the socket is missing
  (double-fork / `setsid`, logs to `$XDG_STATE_HOME/goatui/server.log`).
  *Done when:* first `goatui` on a fresh boot just works.
- [ ] **2.5** Detach on window close (SIGHUP to the client ≠ SIGHUP to panes).
  *Done when:* closing the Hyprland window leaves `htop` running in `goatui ls`.
- [ ] **2.6** Multiple clients per session: input from any, resize policy =
  smallest attached client. *Done when:* two windows mirror one session.
- [ ] **2.7** 🚦 **Gate:** run `htop`, close the window, reopen with
  `goatui attach <name>`, same process (same PID), screen restored.

### v0.3 Homecoming: session resume and Hyprland

- [ ] **3.1** Session metadata: `name` (auto: cwd basename + command, e.g.
  `api·claude`), `created_at`, `last_touched_at` (updated on input/resize),
  `attached_clients`. *Done when:* `goatui ls` prints them, sorted by last touched.
- [ ] **3.2** Session picker (Bubbles `list`): name, command, agent state,
  relative time, `● attached` marker, `+ new session`, filter by typing,
  `ctrl+x` to kill. Prompt: *"Which session do you want to resume?"*
  *Done when:* picking attaches; Enter on `+ new` creates one.
- [ ] **3.3** `--auto` mode: most recently touched **unattached** session, else
  create new. *Done when:* `goatui -a` twice in two windows gives two sessions.
- [ ] **3.4** CLI: `new`, `attach`, `ls`, `kill`; `config.toml` `resume = "auto"`.
  *Done when:* each command works from a script.
- [ ] **3.5** Compact mode polish: status line shows session · state · clients ·
  prefix hint; `prefix+?` toggles help; `prefix+s` opens the picker to
  **switch** session inside the same window. *Done when:* switching keeps both
  sessions running.
- [ ] **3.6** Window title `goatui: <session>`; document Hyprland binds and a
  window rule example in the README. *Done when:* `hyprctl clients` shows the
  session name.
- [ ] **3.7** 🚦 **Gate:** with `SUPER+Enter` bound to `goatui --auto`: open
  three windows (three sessions), close all, press `SUPER+Enter` three times,
  get the same three sessions back, most recent first.

### v0.4 Pasture: optional splits and tabs

For a plain TTY, SSH, or desktops without tiling. Off in Hyprland mode by default.

- [ ] **4.1** Split tree (`internal/layout`): `Split`, `Close`, `Rects`, unit-tested
  for 1, 2 and 4 panes.
- [ ] **4.2** Keybinds: `prefix+|`, `prefix+-`, `prefix+x`, `prefix+h/j/k/l`, mouse focus.
- [ ] **4.3** Tabs per session: new, next/prev, jump 1–9, rename.
- [ ] **4.4** "Full" UI mode: tab bar + pane borders + sidebar, toggled by
  `prefix+m` or `ui = "full"` in config.
- [ ] **4.5** 🚦 **Gate:** build a 4-pane, 2-tab layout by keyboard in a TTY,
  detach, reattach, layout intact.

### v0.5 Bleat: MCP server

- [ ] **5.1** MCP server in the **daemon** (`127.0.0.1:7777`, port from config),
  Streamable HTTP. *Done when:* MCP Inspector connects.
- [ ] **5.2** Bridge: handlers send `{action, args, reply chan}` to the event
  loop; `select` on reply / `ctx.Done()` / 5 s timeout.
- [ ] **5.3** Caller identity from a `caller_pane` argument (filled from `$GOATUI_PANE_ID`).
- [ ] **5.4** Tools: `list_sessions`, `new_session`, `list_panes`, `split_pane`,
  `close_pane`, `focus_pane`.
- [ ] **5.5** `send_text` with bracketed paste and optional submit.
- [ ] **5.6** `read_pane`: last N lines + scrollback, ANSI stripped.
- [ ] **5.7** 🚦 **Gate:** Claude Code (added with `claude mcp add --transport http goatui …`)
  opens a new session and runs `htop` there, hands-free. In Hyprland mode, the
  new session can open as a **new Hyprland window** (`hyprctl dispatch exec
  "kitty -e goatui attach <id>"`).

### v0.6 Shepherd: skills and agents

- [ ] **6.1** Skills at `~/.config/goatui/skills/<name>/SKILL.md` (Claude Code
  format) with a required `category` in the frontmatter; hot reload with
  fsnotify. *Done when:* a skill without `category` is listed as invalid.
- [ ] **6.2** Per-session skills: `skills` in session metadata; MCP
  `list_skills`, `read_skill` and resource `skill://{name}` scoped to the
  caller's session. *Done when:* two sessions see different skill lists.
- [ ] **6.3** Skills viewer (Bubbles list + Glamour in a viewport), showing
  the current session's skills and all available ones.
- [ ] **6.4** Specialist profiles at `~/.config/goatui/specialists/<name>/SPECIALIST.md`
  (`name`, `description`, `category`, `agent`, `skills`, role prompt); MCP
  `list_specialists`. *Done when:* a profile whose default skills are outside
  its category fails validation.
- [ ] **6.5** Category enforcement: `list_skills(category)`; any skill outside
  the specialist's category is rejected with the list of valid ones.
- [ ] **6.6** `skills_chooser = "orchestrator" | "user"` (default
  `orchestrator`). In `user` mode, a multi-select picker limited to the
  category, pre-checked with the orchestrator's choice or the defaults.
  *Done when:* both modes start a specialist with the expected skills.
- [ ] **6.7** `spawn_agent(specialist, task, skills?, where?)`: only allowed
  from an orchestrator session (specialists get an error); new session (new
  Hyprland window in Hyprland mode), records `role`, `parent`, `task`, sends
  the first prompt (role + task + skill list). Returns the session id.
- [ ] **6.8** `report_result(summary, status)` from specialist to parent;
  `agent_status` and `wait_for_idle` as fallbacks.
- [ ] **6.9** Agent state detection: foreground process (`TIOCGPGRP` →
  `/proc/<pid>/comm`) + screen heuristics → `working` / `idle` / `blocked` / `done`.
- [ ] **6.10** State in the status line; session **tree** in the picker
  (orchestrator → specialists); `notify-send` when an agent becomes `blocked`.
- [ ] **6.11** Ship an `orchestration` skill (when to delegate, how to pick a
  specialist and skills, how to wait and collect results) and two example
  specialists.
- [ ] **6.12** 🚦 **Gate:** the orchestrator spawns two specialists with
  different categories and skills (one chosen by the orchestrator, one by the
  user in the picker), each sees only its own skills, a specialist's attempt to
  spawn is rejected, both `report_result`, and the orchestrator summarises
  their work.

### v0.7 Hibernate: cold resume across reboots

- [ ] **7.1** Persist sessions to `$XDG_STATE_HOME/goatui/sessions/*.json`:
  name, cwd, command, env allow-list, layout, timestamps (written on change, debounced).
- [ ] **7.2** Scrollback snapshot on server shutdown and every N minutes
  (emulator `Snapshot`), compressed, size-capped.
- [ ] **7.3** On server start, list saved sessions as **sleeping** (`◌` in the
  picker); attaching restarts the command in its cwd and shows the old
  scrollback above a `── resumed <date> ──` divider.
- [ ] **7.4** Agent-aware restart: for Claude Code panes, restart with
  `claude --continue` (or `--resume <id>` when known) instead of a fresh session.
- [ ] **7.5** Optional systemd user unit (`goatui.service`) and Hyprland
  `exec-once = goatui server`.
- [ ] **7.6** Optional: restore each session to its Hyprland workspace via IPC.
- [ ] **7.7** 🚦 **Gate:** reboot; `goatui --auto` brings back the last session's
  cwd, scrollback and Claude conversation.

### v1.0 GOAT: release

- [ ] **8.1** Config file complete with defaults: prefix key, shell, UI mode,
  resume mode, MCP port, agent commands, skills path.
- [ ] **8.2** Clean shutdown: SIGHUP pane process groups, close PTYs,
  `http.Server.Shutdown`, restore the terminal; no orphans.
- [ ] **8.3** Tests in CI (GitHub Actions): `go vet`, `gofmt`, `go test -race`.
- [ ] **8.4** Releases with GoReleaser; AUR package `goatui-bin`.
- [ ] **8.5** Docs: README with Hyprland setup, a GIF, and a man page.
- [ ] **8.6** 🚦 **Gate:** fresh Arch install → `yay -S goatui-bin` → full
  run-through passes twice.

### Later (unscheduled)

- Git worktree per subagent (`spawn_agent --worktree`).
- Remote sessions over SSH (Wish v2): attach to a server on another machine.
- Session groups / projects (all sessions for one repo).
- Search across all sessions' scrollback.

---

## 7. Open questions

- **Frame protocol:** send full emulator snapshots throttled at ~30 fps (simple),
  or cell diffs (efficient)? Start simple, measure with `yes` and `htop`.
- **Resize with several clients:** smallest client wins (tmux default) or the
  most recently active client wins?
- **Session naming:** auto names from cwd + command, or prompt on create?
- **"Last touched" and Hyprland resizes:** `last_touched_at` currently updates
  on keystrokes *and* resizes, but Hyprland re-tiles (resizes) every window
  when one opens or closes, so all sessions would look "touched". Proposal:
  count only keystrokes and pastes from a human.
- **Session vs pane:** a session can hold several panes (v0.4), but agent
  state, `role` and `skills` are defined per session. Is a session exactly one
  agent, or can an orchestrator session hold several panes?
- **Becoming an orchestrator:** is a session an orchestrator because it was
  started that way (`goatui new --orchestrator`), because it calls
  `spawn_agent` first, or because it loaded the `orchestration` skill? Can
  several orchestrators run at once, each with its own specialists?
- **Specialist lifecycle:** after `report_result`, does the specialist's
  session close, stay open (idle) for follow-up tasks, or go to sleep? Can the
  orchestrator send it a second task?
- **Auto mode and specialists:** should `goatui --auto` ever resume a
  specialist session, or only orchestrators and plain sessions?
- **Where specialist windows open:** same Hyprland workspace as the
  orchestrator, a dedicated workspace, or silently (no focus stealing)?
- **Categories:** who defines the list (free text, or a fixed set in config)?
  Can a skill belong to several categories (e.g. `ui` and `ux`)? Is the
  orchestration skill itself in a category?
- **Native skills leak:** Claude Code also loads `~/.claude/skills` and the
  project's `.claude/skills` on its own, so a specialist may see more than
  its GoATUI skills. Accept it, or start specialists with an isolated config?
- **Frontmatter compatibility:** check that Claude Code accepts the extra
  `category` field in SKILL.md, so the same folder works in both tools.
- **Supported agents for v1.0:** Claude Code only, or Codex too? Cold resume
  (`--continue`) and native skills are agent-specific.
- **Cold resume of specialists:** after a reboot, are unfinished specialists
  restored (and their task re-sent), or dropped?

**Decided (2026-11-20):**

- Auto mode creates a new session when every session is attached (§2.3).
- Only the orchestrator can spawn specialists; one level deep (§2.4).
- The orchestrator chooses a specialist's skills by default; the user can be
  the chooser instead (`skills_chooser = "user"`) (§2.4).
- A specialist loads any number of skills, all from its own category (§2.4).
- Specialist profiles are Markdown folders, in the same format as Claude Code
  skills (§2.4).
- **Security:** the Unix socket is user-only (`0600`); the MCP port listens on
  localhost only. Is a token on the MCP endpoint needed?

---

## 8. References

- Original plan: *Go Agent TUI: 3-Day Build Roadmap* (2026-11-17). This
  document reorders it around the server, resume and Hyprland pillars.
- Reference projects: [TUIOS](https://github.com/Gaurav-Gosain/tuios) (Go +
  Bubble Tea v2 + VT + PTY), tmux and zellij (session/attach model).
- [Hyprland wiki: binds, window rules, IPC](https://wiki.hypr.land/)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) ·
  [creack/pty](https://pkg.go.dev/github.com/creack/pty) ·
  [tuios.dev/vt](https://pkg.go.dev/tuios.dev/vt)
