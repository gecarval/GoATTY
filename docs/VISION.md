# GoATUI Vision

> One Go binary: a **session server** that keeps terminals and coding agents
> alive, and a **compact client** that attaches to them, built to live inside
> a Hyprland tile rather than to replace one. One **orchestrator** agent
> delegates work to **specialist** agents, each with its own skills, and every
> terminal keeps a searchable transcript.

Status: pre-alpha (`v0.0`). Last updated: 2026-11-20.

---

## 1. What GoATUI is

GoATUI is a terminal workspace for running and managing coding agents (Claude
Code, Codex, AGY, Pi, OpenCode). It has four jobs:

1. **Keep sessions alive.** A background server owns the shells and agents, so
   closing a window never kills an agent mid-task.
2. **Resume anywhere.** Opening a terminal asks the server what's running and
   lets you pick up any session, the way `claude --resume` picks up a
   conversation.
3. **Orchestrate specialists.** One orchestrator agent delegates tasks to
   specialist agents, each in its own sub-session with its own skills.
4. **Remember everything.** Every session writes a transcript of
   `<prompt>`/`<result>` entries, so agents can catch up on what happened and
   sessions can come back after a reboot.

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
| Panes for everything               | Panes only for **interactive input** (passwords)    |

---

## 2. Concepts

```
goatui server
├── ★ session "api-work"              orchestrator · agent: claude   (Hyprland WS 1)
│   ├── ◆ sub-session "ui-builder"     specialist · agent: codex      (own window, WS 1)
│   │   └── ▫ pane: sudo pacman -S go  helper input pane
│   └── ◆ sub-session "go-tester"      specialist · agent: claude     (own window, WS 1)
├── session "notes"                    plain · nvim
└── session "infra"                    plain · zsh
```

| Term            | Meaning |
| --------------- | ------- |
| **Server**      | The `goatui server` daemon. Owns every terminal, agent, transcript and the MCP server. One per user. |
| **Session**     | A top-level unit you can attach to. It **starts as a terminal** (`$SHELL`), not an agent, and holds **at most one agent**. Two kinds: the **orchestrator session** (its agent is the orchestrator, and it owns sub-sessions) and **plain sessions** (nvim, tmux, a shell, or an agent that isn't orchestrating). |
| **Sub-session** | A specialist's terminal, a child of the orchestrator session. Runs exactly one specialist agent. **Not attachable on its own**: it opens, resumes and closes with its parent. In Hyprland mode it gets its own window. |
| **Pane**        | A helper terminal inside a session or sub-session, **only for interactive input**: `sudo` passwords, SSH passwords, y/n prompts. Panes never host agents. |
| **Agent**       | A coding agent process: Claude Code, Codex, AGY, Pi or OpenCode. |
| **Orchestrator**| The single agent allowed to spawn specialists. Zero or one per server. |
| **Specialist**  | An agent in a sub-session, started from a specialist profile, with skills from its subtag. Cannot spawn agents. |
| **Skill**       | A `SKILL.md` folder in plain Claude Code format; GoATUI gives it subtags in `skills.yaml`. |
| **Transcript**  | The `<prompt>`/`<result>` log each session and sub-session writes. |

**Rules:**

- Sessions open terminals, not agents: `goatui new` gives you a shell. A
  session becomes an **agent session** when you type `claude`, `codex`, `agy`,
  `pi` or `opencode` in it (GoATUI detects the agent from the terminal's
  foreground process), and goes back to a plain shell when the agent exits.
  Only sub-sessions start with an agent directly, launched by the orchestrator.
- One agent per session or sub-session.
- One orchestrator per server.

---

## 3. The pillars

### 3.1 Compact and Hyprland-native

**Goal:** a GoATUI window should feel like a plain terminal that happens to
never lose its state.

- **Compact mode is the default:** no borders, no tab bar, no sidebar. The
  session fills the window, plus **one status line** (session name, agent
  state, attached clients). Toggle extra UI with a key.
- **One client per window, one session (or sub-session) per window.**
  Hyprland tiles the windows; GoATUI only splits a window for a helper pane.
- **Window titles** name what's inside, so Hyprland window rules and
  `hyprctl clients` can identify it: `goatui: api-work` and
  `goatui: api-work › go-tester`.
- **Sub-sessions open on the orchestrator's workspace, not the focused one.**
  If you're watching a video on workspace 2 while the orchestrator works on
  workspace 1, a new specialist window opens on **workspace 1**, silently (no
  focus change). GoATUI finds the orchestrator window's workspace through
  Hyprland IPC (`hyprctl clients -j`, matched by PID or title) and launches with
  an exec rule:
  ```sh
  hyprctl dispatch exec "[workspace 1 silent] kitty -e goatui attach api-work --sub go-tester"
  ```
- **Hyprland keybinds** (documented, not required; hyprlang syntax, adapt for
  a Lua config):
  ```ini
  bind = SUPER, Return,       exec, kitty -e goatui --auto   # resume last session
  bind = SUPER SHIFT, Return, exec, kitty -e goatui          # pick a session
  bind = SUPER ALT, Return,   exec, kitty -e goatui new      # always a new session
  ```

### 3.2 Terminal session resume

**Goal:** `claude --resume`, but for terminals.

What "resume" means, in two levels:

| Level                          | When                                          | What comes back                                     |
| ------------------------------ | --------------------------------------------- | --------------------------------------------------- |
| **Live resume** (v0.3)         | server still running (window closed, client crashed, Hyprland restarted) | everything: the same processes, screen, scrollback and agents mid-task |
| **Cold resume** (v0.8)         | after a reboot or a server restart            | the session tree, names, cwd, Hyprland workspace, transcripts and **the shell's scrollback**; only agents and editors are relaunched (see the policy below) |

Each session records: `id`, `name`, `kind` (`orchestrator` | `plain`), `cwd`,
`command`, `agent`, `created_at`, **`last_touched_at`**, agent state, attached
clients, and its sub-sessions.

**"Last touched" means the last human activity** *(decided 2026-11-20)*.
`last_touched_at` updates only on **keystrokes, pastes and Enter from a human**
that reach the session. Resizes don't count (Hyprland re-tiles every window
whenever one opens or closes), and neither do agent output or prompts sent by
the orchestrator.

**Cold resume brings back shells, not programs** *(decided 2026-11-20)*.
GoATUI does not try to restore a program's live state. After a reboot:

| What was running        | What GoATUI does                                                        |
| ----------------------- | ----------------------------------------------------------------------- |
| a plain shell           | starts a fresh shell in the same cwd, with the old **scrollback** above a `── resumed <date> ──` divider, so you can scroll up through every `ls` and its output, plus the session's command **history** |
| a coding agent          | relaunches it with **the agent's own resume command** (e.g. `claude --resume <id>`), so the conversation continues; the task is not re-sent |
| an editor (vim, nvim…)  | relaunches it with the same command line and cwd (the same files open)  |
| anything else           | **not restarted.** The shell shows its scrollback and a note: `── "htop" was running before the reboot; not restarted ──` |

Why not restart everything: the program running before the reboot may be the
reason you rebooted (it crashed or froze the system). Agents and editors are
safe to relaunch; for everything else you decide. The editors list is a
setting:

```toml
[resume]
relaunch_editors = ["nvim", "vim", "hx", "nano"]
```

**An orchestrator session resumes as a whole.** Attaching to it (manually or
in auto mode) reopens every specialist sub-session in its own window on the
orchestrator's workspace. Sub-sessions are never picked on their own.

### 3.3 Client/server architecture

**Goal:** the server owns state; clients are thin and disposable.

```
 Hyprland window 1        Hyprland window 2        an agent in any session
 ┌────────────────┐       ┌────────────────┐       ┌──────────────────┐
 │ goatui client  │       │ goatui client  │       │  MCP tool calls  │
 └───────┬────────┘       └───────┬────────┘       └────────┬─────────┘
         │ Unix socket (JSON)     │                         │ HTTP (MCP)
         ▼                        ▼                         ▼
 ┌──────────────────────────────────────────────────────────────────────┐
 │ goatui server (daemon)                                                │
 │  sessions ─► sub-sessions ─► panes ─► PTY + terminal emulator         │
 │  MCP server · skills · agent state detection · transcripts · resume  │
 └──────────────────────────────────────────────────────────────────────┘
```

**Startup flow:**

```
$ goatui
  ├─ connect to $XDG_RUNTIME_DIR/goatui/goatui.sock
  │    └─ not running? → start `goatui server` in the background, retry
  ├─ request: list_sessions
  ├─ no sessions        → create one (a shell), attach
  ├─ --auto             → attach to the most recently touched session
  │                       that has NO client attached; none? → create one
  └─ manual (default)   → picker
```

```
Which session do you want to resume?
▸ ★ api-work        claude   working   2 min ago
      ├ ◆ ui-builder   codex    idle
      └ ◆ go-tester    claude   working
  ● notes           nvim     idle      1 h ago    attached
    infra           zsh      idle      3 h ago
  + new session
```

`★` is the orchestrator session, `◆` its specialists (listed for information;
they come with their parent) and `●` a session already open in another window.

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
mode lets you choose to link or to create a new session.** If `S1` were the
orchestrator session, steps 1 and 3 would also reopen its specialists' windows.

**CLI shape:**

```
goatui                 # picker (manual mode)
goatui --auto, -a      # resume last touched, unattached session
goatui new [name]      # new session (a shell), attach
goatui attach <name>   # attach by name or id
goatui ls              # list sessions as a tree (for scripts and Hyprland binds)
goatui log <name>      # print a transcript (--sub, --tail N, --grep PATTERN)
goatui kill <name>     # end a session (and its sub-sessions)
goatui server          # run the daemon in the foreground (debugging)
```

`goatui attach <session> --sub <name>` exists only for GoATUI itself, to open
a specialist's window; the picker never offers it.

Config: `~/.config/goatui/config.toml` with `resume = "manual" | "auto"`, so
`goatui` alone can default to auto mode.

### 3.4 Orchestrator and specialists

**Goal:** one **orchestrator** agent delegates work to **specialist** agents.
Each specialist runs in its own sub-session, with its own skills loaded from
the start.

```
 ★ orchestrator session "api-work"                  skills: orchestration
   │  spawn_agent(specialist="go-tester", task="add tests for pane.Resize")
   ├──────────────► ◆ sub-session "go-tester"        skills: go-testing, go-race
   │  spawn_agent(specialist="ui-builder", task="build the session picker")
   └──────────────► ◆ sub-session "ui-builder"       skills: bubbletea, lipgloss-layout
            ▲                    │
            └── report_result ───┘
```

**Who is the orchestrator** *(decided 2026-11-20)*. The first agent you
launch in GoATUI (by typing `claude`, `codex`… in any session, while there is
no orchestrator) becomes the orchestrator, and its session becomes the
orchestrator session. To change it, focus another agent's
session and press `prefix+O`. When that agent wasn't started with the
orchestration skills, GoATUI warns first:

```
Make "infra · claude" the orchestrator?
It was not started with the orchestration skills, so it may not know how to
delegate. [y/N]
```

There is never more than one orchestrator.

**Only the orchestrator delegates.** Delegation is exactly one level deep: the
orchestrator spawns specialists, and a specialist calling `spawn_agent` gets an
error (`specialists cannot spawn agents`).

**Specialist profiles are Markdown**: one folder per specialist with a
`SPECIALIST.md` (YAML frontmatter + role prompt), mirroring the skills layout.
They are GoATUI's own files, so their frontmatter carries GoATUI fields:

```
~/.config/goatui/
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
- GoATUI ships a default list, and you can add your own tags and subtags:

```yaml
# ~/.config/goatui/tags.yaml  (built-in defaults; add your own)
frontend: [ui, ux, accessibility, web, tui]
backend:  [api, database, auth, performance]
testing:  [unit, integration, e2e]
devops:   [ci, containers, packaging, infra]
docs:     [writing, reference]
security: [audit, secrets]
data:     [ml, analytics]
meta:     [orchestration]
```

**GoATUI's skill metadata lives in YAML, never in `SKILL.md`** *(decided
2026-11-20)*. `SKILL.md` stays exactly in Claude Code's format, so one skill
folder works in both tools, and Claude Code never reads GoATUI's files.
Subtags are assigned in `skills.yaml`, which also covers skills in
`~/.claude/skills` or a project's `.claude/skills` without writing into those
folders:

```yaml
# ~/.config/goatui/skills.yaml
bubbletea:       [ui]
lipgloss-layout: [ui, ux]
go-testing:      [unit]
orchestration:   [orchestration]
```

A skill with no entry is **untagged**: the skills viewer shows it and offers to
tag it, but no specialist can load it until it has a subtag. GoATUI enforces
subtags on every path (orchestrator choice, user choice, profile defaults) and
rejects a skill outside the specialist's subtag with an error that lists the
valid ones. The orchestrator loads the `orchestration` subtag and can search
every skill, so it can choose skills for its specialists.

**Who chooses a specialist's skills?**

| Mode (`skills_chooser`)    | Who picks                                   | Picker shown? |
| -------------------------- | ------------------------------------------- | ------------- |
| `"orchestrator"` (default) | the orchestrator passes `skills` in `spawn_agent` (it can browse them with `list_skills(subtag)` and `search_skills`); if it passes none, the profile defaults apply | no |
| `"user"`                   | the human, in a multi-select picker (*"Which skills should this agent load?"*), pre-checked with the orchestrator's choice or the defaults and limited to the specialist's subtag | yes, in the specialist's new window, before the agent starts |

**Skill sources are a setting** *(decided 2026-11-20)*. You choose which skill
folders agents may load from:

```toml
[skills]
sources = ["goatui"]   # add "claude-global" and/or "claude-project" to opt in
```

| Source           | Folder                         |
| ---------------- | ------------------------------ |
| `goatui`         | `~/.config/goatui/skills`      |
| `claude-global`  | `~/.claude/skills`             |
| `claude-project` | `<project>/.claude/skills`     |

Some agents load their own skill folders natively (Claude Code reads
`~/.claude/skills` and the project's `.claude/skills` by itself). Making the
setting hold for every agent may need a per-agent isolated config; that's a
research task (task 7.11).

**How skills reach the agent** (works for every supported agent):

- Each sub-session stores its `skills` list. The MCP tools `list_skills` and
  `read_skill` are **scoped to the calling session** (identified via
  `GOATUI_SESSION`/`GOATUI_PANE_ID`), so a specialist only sees *its* skills.
- The first prompt GoATUI sends is built from the profile: role prompt + task +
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
GoATUI combines three signals, most trusted first:

1. **Agent integrations:** hooks installed into each agent that call
   `goatui report-state <state>` (e.g. Claude Code hooks on prompt submit,
   stop and notification).
2. **Screen detection:** per-agent patterns on the plain-text bottom of the
   screen (approval dialogs → `blocked`, spinners → `working`, an empty input
   box → `idle`).
3. **Foreground process** of the terminal (`TIOCGPGRP` → `/proc/<pid>/comm`),
   to know which agent is running at all.

When the signals disagree or are missing, the state is `unknown`, never a
guessed `done`.

**Agent states drive notifications** *(decided 2026-11-20)*. When an agent
becomes `blocked` or `done`, GoATUI sends a desktop notification (`notify-send`,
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

### 3.5 Helper panes for interactive input

**Goal:** agents can run commands that need a human to type something, without
ever seeing what was typed.

Agents can't type passwords. When one needs `sudo`, an SSH password or any
interactive prompt:

1. The agent calls `open_input_pane(command, reason)`.
2. GoATUI opens a helper pane in that agent's window, runs the command there
   and notifies you (`notify-send`, normal urgency, hides by itself).
3. You type the password into the pane.
4. GoATUI waits for the command to exit, returns the **exit code and the last
   lines of output** to the agent, and closes the pane.

**What you type in a helper pane is never logged.** Transcripts record only the
command, who asked for it and the exit code.

You can also open a helper pane yourself (`prefix+p`) and close it
(`prefix+x`).

### 3.6 Transcripts

**Goal:** every terminal leaves a cheap, searchable record that agents can
read.

Each session and sub-session appends to its own transcript:

```
~/.local/state/goatui/sessions/
├── api-work/
│   ├── session.json            # metadata (name, kind, cwd, agent, timestamps, workspace)
│   ├── transcript.log          # <prompt>/<result> entries
│   ├── scrollback.snap         # rendered screen + scrollback, for cold resume
│   └── subs/
│       └── go-tester/          # same three files per sub-session
└── notes/
```

**Format** *(decided 2026-11-20)*: tagged entries, one per command or agent
turn:

```
<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoATUI" exit="0">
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
- **Searchable:** `rg -A8 '<prompt>.*go test' transcript.log`, `goatui log
  api-work --grep 'go test'`, or the last N entries with `--tail N`.

Rules: ANSI codes are stripped; a literal `</result>` inside output is written
as `&lt;/result>`; long results keep the first and last 100 lines around a
`<truncated lines="1234"/>` marker (the full output stays in the scrollback
snapshot). `by` is `user`, `orchestrator` or `agent`.

Where entries come from:

- **Shell commands:** shell integration marks (OSC 133 "semantic prompt"
  sequences, from zsh/bash scripts GoATUI injects into the shells it starts)
  tell GoATUI where each prompt, command and output starts and ends, and the
  exit code.
- **Agent turns:** `<prompt>` is the text submitted to the agent (by you or
  the orchestrator); `<result>` is the agent's answer once its state settles,
  read from the rendered screen (agents are full-screen apps, so the raw byte
  stream isn't readable text) or, where an agent keeps its own conversation
  log, from that log.
- **Helper panes:** only the command and exit code (§3.5).

Cold resume (v0.8) uses `session.json`, `scrollback.snap` and the transcripts
to rebuild the session tree after a reboot.

### 3.7 Supported agents

*(Decided 2026-11-20.)* Agent commands live in `config.toml`, so each can be
adjusted:

| Agent        | Command    | Resume command after a reboot     | State integration |
| ------------ | ---------- | --------------------------------- | ----------------- |
| Claude Code  | `claude`   | `claude --resume <id>` (fallback `claude --continue`) | hooks (to build) |
| Codex        | `codex`    | to research                       | to research       |
| AGY          | `agy`      | to research                       | to research       |
| Pi           | `pi`       | to research                       | to research       |
| OpenCode     | `opencode` | to research                       | to research       |

```toml
[agents.claude]
command = "claude"
resume  = "claude --resume {id}"   # {id} = the agent's own session id, if known
                                   # fallback when unknown: "claude --continue"
```

---

## 4. Design rules

1. **The server owns all state; clients only render and send input.** Inside
   the server, one goroutine (an event loop) changes sessions and panes; PTY
   readers, socket handlers and MCP handlers send it requests with a reply
   channel, and never touch sessions directly.
2. **The terminal emulator sits behind our own interface** (`Write`, `Resize`,
   `Render`, `SendKey`, `Paste`, `Snapshot`), so swapping `tuios.dev/vt` for
   `charmbracelet/x/vt` is one adapter file.
3. **Every terminal gets `GOATUI_SESSION`, `GOATUI_PANE_ID` and
   `GOATUI_MCP_URL`** in its environment, so agents know where they are and
   where to call.
4. **The client is a Bubble Tea v2 program.** The server isn't one: it has no
   screen.
5. **Compact first.** Every UI element must justify its rows; the default
   view is content + one status line.
6. **Sessions start as terminals; one agent per session or sub-session; one
   orchestrator per server.**
7. **Skills are scoped per sub-session** and limited to the specialist's
   subtag. GoATUI's metadata never goes into `SKILL.md`.
8. **Secrets never reach a log.** Helper-pane input is never written anywhere.

---

## 5. Tech stack

| Need                         | Library                                   |
| ---------------------------- | ----------------------------------------- |
| Client TUI loop              | `charm.land/bubbletea/v2`                 |
| Styling, layout              | `charm.land/lipgloss/v2`                  |
| Widgets (picker, viewport)   | `charm.land/bubbles/v2`                   |
| Real shells                  | `github.com/creack/pty`                   |
| Terminal emulator            | `tuios.dev/vt` (fallback `github.com/charmbracelet/x/vt`) |
| Client/server transport      | `net` Unix socket, newline-delimited JSON |
| MCP server                   | `github.com/modelcontextprotocol/go-sdk/mcp` |
| Markdown (skills viewer)     | `charm.land/glamour/v2`                   |
| Skills hot reload            | `github.com/fsnotify/fsnotify`            |
| Skill frontmatter            | `go.yaml.in/yaml/v3`                      |
| Config                       | `github.com/BurntSushi/toml`              |
| Hyprland IPC                 | `hyprctl -j` (or the Hyprland socket directly) |

API notes for the Charm libraries: [CHARM_API_GUIDE.md](CHARM_API_GUIDE.md).

### Target layout

```
cmd/goatui/main.go     # CLI: picker, --auto, new, attach, ls, log, kill, server
internal/server        # daemon: event loop, sessions, socket listener
internal/protocol      # client⇄server messages (JSON)
internal/session       # sessions, sub-sessions, last_touched, persistence
internal/pane          # PTY + emulator adapter, helper panes
internal/client        # Bubble Tea client: compact view, picker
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

| Version | Codename       | Theme                                        | Gate                                               |
| ------- | -------------- | -------------------------------------------- | -------------------------------------------------- |
| v0.1    | **Kid**        | one real terminal, single process            | `vim`, `htop`, `claude` run correctly in GoATUI    |
| v0.2    | **Herd**       | server + client, detach/attach               | close the window, reopen, the same `htop` is still running |
| v0.3    | **Homecoming** | session resume, picker, auto mode, Hyprland  | three `SUPER+Enter` windows come back as the same three sessions |
| v0.4    | **Bleat**      | MCP server                                   | an agent reads another session's screen and sends it a command |
| v0.5    | **Pasture**    | helper panes for interactive input           | an agent runs `sudo`, you type the password, the agent gets exit 0, the password is logged nowhere |
| v0.6    | **Scribe**     | transcripts and agent state detection        | `goatui log` shows correct entries; states are right during a real Claude Code turn |
| v0.7    | **Shepherd**   | orchestrator + specialists, skills, subtags    | the orchestrator runs two specialists in their own windows on its workspace; both report back |
| v0.8    | **Hibernate**  | cold resume across reboots                   | reboot; shells come back with scrollback, agents and editors relaunch, nothing else restarts |
| v1.0    | **GOAT**       | polish, config, packaging                    | AUR package installs and passes the full run-through twice |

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
- [ ] **0.4** Move to the target layout (`cmd/goatui`, `internal/…`).
  *Done when:* `go build ./...` and `go vet ./...` pass and `go run ./cmd/goatui` shows the page.

### v0.1 Kid: one real terminal

- [ ] **1.1** Compact client skeleton: alt screen, `WindowSizeMsg`, one status
  line, window title. *Done when:* an empty full-screen app opens and quits.
- [ ] **1.2** `pane.New(cmd, cols, rows)` spawns `$SHELL` with
  `pty.StartWithSize` and the `GOATUI_*` env vars. *Done when:* code can write
  `ls\n` and read the output.
- [ ] **1.3** Emulator interface + `tuios.dev/vt` adapter; emulator replies
  (cursor position, device attributes) go back to the PTY. *Done when:* a test
  feeds `printf` output and reads the right cells.
- [ ] **1.4** Throttled redraw: the reader marks the pane dirty; a ~60 fps tick
  redraws only if dirty. *Done when:* `yes` doesn't freeze the UI.
- [ ] **1.5** Render the emulator screen; place the real cursor via
  `tea.View.Cursor`. *Done when:* prompt and colours look right.
- [ ] **1.6** Forward keys and bracketed paste; a prefix key (`ctrl+a`) is
  reserved for GoATUI. *Done when:* arrows, `ctrl+c`, `tab` and paste work in bash.
- [ ] **1.7** Resize PTY and emulator together. *Done when:* `tput cols`
  matches after resizing the Hyprland window.
- [ ] **1.8** Shell exit ends the session cleanly. *Done when:* `exit` quits
  with no orphan processes.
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
- [ ] **2.3** Move terminals from the client into the server; the server sends
  frames (full snapshot on attach, then throttled full frames or diffs).
  *Done when:* the client renders a terminal it doesn't own.
- [ ] **2.4** The client starts the server if the socket is missing (`setsid`,
  logs to `$XDG_STATE_HOME/goatui/server.log`). *Done when:* the first
  `goatui` after a fresh boot just works.
- [ ] **2.5** Detach on window close (SIGHUP to the client ≠ SIGHUP to the
  shell). *Done when:* closing the Hyprland window leaves `htop` running in `goatui ls`.
- [ ] **2.6** Multiple clients per session: input from any, resize policy =
  smallest attached client. *Done when:* two windows mirror one session.
- [ ] **2.7** 🚦 **Gate:** run `htop`, close the window, reopen with
  `goatui attach <name>`: same process (same PID), screen restored.

### v0.3 Homecoming: session resume and Hyprland

- [ ] **3.1** Session metadata: `name` (auto: cwd basename + command, e.g.
  `api·claude`), `kind`, `created_at`, `last_touched_at`, `attached_clients`.
  `last_touched_at` counts only human keystrokes, pastes and Enter.
  *Done when:* `goatui ls` sorts by last touched, and re-tiling Hyprland
  changes no `last_touched_at`.
- [ ] **3.2** Session picker (Bubbles `list`): tree with `★` orchestrator and
  nested `◆` specialists (not selectable on their own), `● attached` marker,
  relative time, `+ new session`, filter by typing, `ctrl+x` to kill. Prompt:
  *"Which session do you want to resume?"* *Done when:* picking attaches;
  Enter on `+ new` creates a session.
- [ ] **3.3** `--auto` mode: most recently touched **unattached** session,
  else create a new one. *Done when:* `goatui -a` in two windows gives two sessions.
- [ ] **3.4** CLI: `new`, `attach`, `ls`, `kill`; `config.toml` `resume = "auto"`.
  *Done when:* each command works from a script.
- [ ] **3.5** Compact status line: session · agent state · clients · prefix
  hint; `prefix+?` toggles help; `prefix+s` opens the picker to **switch**
  session in the same window. *Done when:* switching keeps both sessions running.
- [ ] **3.6** Window titles (`goatui: <session>`, `goatui: <session> › <sub>`);
  document Hyprland binds and a window rule example in the README.
  *Done when:* `hyprctl clients` shows the names.
- [ ] **3.7** `internal/hypr`: find a window's workspace (`hyprctl clients -j`,
  by PID or title) and open a window on a given workspace without focusing it
  (`[workspace N silent]`). *Done when:* from a script, a window opens on
  workspace 1 while you stay on workspace 2.
- [ ] **3.8** 🚦 **Gate:** with `SUPER+Enter` bound to `goatui --auto`: open
  three windows (three sessions), close all, press `SUPER+Enter` three times,
  get the same three sessions back, most recent first.

### v0.4 Bleat: MCP server

- [ ] **4.1** MCP server in the daemon (`127.0.0.1:7777`, port from config),
  Streamable HTTP. *Done when:* MCP Inspector connects.
- [ ] **4.2** Bridge: handlers send `{action, args, reply chan}` to the event
  loop and `select` on reply / `ctx.Done()` / a 5 s timeout.
- [ ] **4.3** Caller identity from a `caller` argument (filled from
  `$GOATUI_SESSION` / `$GOATUI_PANE_ID`).
- [ ] **4.4** Tools: `list_sessions`, `new_session`, `read_pane` (last N lines,
  ANSI stripped), `send_text` (bracketed paste + optional submit).
- [ ] **4.5** 🚦 **Gate:** Claude Code (added with `claude mcp add --transport
  http goatui …`) reads another session's screen and runs a command there.

### v0.5 Pasture: helper panes

- [ ] **5.1** Helper panes inside a session or sub-session: the agent's
  terminal on top, helper panes stacked below. *Done when:* a session shows
  and closes a helper pane.
- [ ] **5.2** MCP `open_input_pane(command, reason)`: open the pane, run the
  command, notify (normal urgency, hides by itself), wait for exit, return exit
  code + last lines, close the pane.
- [ ] **5.3** Helper-pane input is never logged; transcripts get only the
  command, `by` and the exit code. *Done when:* a test types a fake password
  and `rg` over `~/.local/state/goatui` doesn't find it.
- [ ] **5.4** `prefix+p` opens a helper pane by hand; `prefix+x` closes it.
- [ ] **5.5** 🚦 **Gate:** an agent runs `sudo true` through
  `open_input_pane`, you type your password, the agent receives exit code 0,
  and the password appears nowhere on disk.

### v0.6 Scribe: transcripts and agent state

- [ ] **6.1** Transcript writer: `<entry>`/`<prompt>`/`<result>` format,
  escaping, truncation, one file per session and sub-session. *Done when:*
  golden-file tests pass.
- [ ] **6.2** Shell integration (OSC 133) injected into zsh and bash started by
  GoATUI; marks become entries with cwd and exit code. *Done when:* `ls -la`
  produces the example entry from §3.6.
- [ ] **6.3** Agent turns: `<prompt>` = submitted text, `<result>` = the
  answer once the state settles. *Done when:* one Claude Code turn appears as
  one entry.
- [ ] **6.4** `goatui log <session> [--sub NAME] [--tail N] [--grep PATTERN]`
  and MCP `read_transcript(session, sub?, tail?, grep?)`.
- [ ] **6.5** Agent state detection for Claude Code: hooks calling `goatui
  report-state`, screen patterns, foreground process; states `working` /
  `idle` / `blocked` / `done` / `unknown`. *Done when:* the status line follows
  a real turn and an approval prompt shows `blocked`.
- [ ] **6.6** Research and add Codex, AGY, Pi and OpenCode: hooks, resume
  command, screen patterns. *Done when:* each has a row filled in §3.7.
- [ ] **6.7** Notifications: `notify-send` (normal urgency, hides by itself)
  when an agent becomes `blocked` or `done`, skipped when its window is
  focused; `[notify] on` setting. *Done when:* a Claude Code turn finishing in
  a background window shows exactly one notification.
- [ ] **6.8** 🚦 **Gate:** a shell session and a Claude Code session run for
  ten minutes; `goatui log --tail 5` shows the right entries and the states
  were correct throughout.

### v0.7 Shepherd: orchestrator and specialists

- [ ] **7.1** Orchestrator role: the first agent started becomes the
  orchestrator; `prefix+O` promotes another agent, with the warning when it
  lacks orchestration skills; only one orchestrator. *Done when:* promoting
  shows the warning and the picker's `★` moves.
- [ ] **7.2** Skills loader: plain `SKILL.md` folders from `[skills] sources`;
  `tags.yaml` (built-in defaults + user additions, two levels, unique
  subtags) and `skills.yaml` (skill → subtags); hot reload with fsnotify.
  *Done when:* an untagged skill shows as untagged, and a nested subtag in
  `tags.yaml` is rejected with a clear error.
- [ ] **7.3** Specialist profiles (`specialists/<name>/SPECIALIST.md`) and MCP
  `list_specialists`. *Done when:* a profile whose default skills are outside
  its subtag fails validation.
- [ ] **7.4** Subtag enforcement, `list_skills(subtag)` and
  `search_skills(tag | subtag | text)`; skills outside the specialist's subtag
  are rejected with the list of valid ones.
- [ ] **7.5** `skills_chooser = "orchestrator" | "user"` and the multi-select
  picker. *Done when:* both modes start a specialist with the expected skills.
- [ ] **7.6** `spawn_agent(specialist, task, skills?)`: only from the
  orchestrator (specialists get an error); creates a sub-session (a terminal)
  in the orchestrator session, opens its window on the orchestrator's
  workspace silently, starts the agent, sends the first prompt; returns the
  sub-session id and transcript path.
- [ ] **7.7** Per-sub-session skill scoping for `list_skills`, `read_skill`
  and `skill://{name}`. *Done when:* two specialists see different skills.
- [ ] **7.8** `report_result`, `send_task` (a follow-up task) and
  `close_subsession` (allowed, discouraged).
- [ ] **7.9** `list_subsessions` with state, last report and transcript path.
- [ ] **7.10** Resuming the orchestrator session reopens every sub-session
  window on its workspace. *Done when:* closing all windows and running
  `goatui --auto` brings back the orchestrator and both specialists.
- [ ] **7.11** Research per-agent skill isolation, so `[skills] sources` also
  holds for agents that load skill folders natively.
- [ ] **7.12** Ship an `orchestration` skill (when to delegate, choosing a
  specialist and skills, catching up: report → transcript → screen, not
  closing specialists) and two example specialists.
- [ ] **7.13** 🚦 **Gate:** while you watch something on workspace 2, the
  orchestrator on workspace 1 spawns two specialists with different subtags
  (one with skills chosen by the orchestrator, one by you in the picker); their
  windows open on workspace 1 without stealing focus; each sees only its own
  skills; a specialist's attempt to spawn is rejected; both report back and the
  orchestrator summarises their work.

### v0.8 Hibernate: cold resume across reboots

- [ ] **8.1** Persist the session tree to `session.json` files (§3.6): names,
  kinds, cwd, commands, agents, timestamps, Hyprland workspace; written on
  change, debounced.
- [ ] **8.2** Scrollback snapshots (`scrollback.snap`) on shutdown and every N
  minutes, compressed and size-capped.
- [ ] **8.3** On server start, saved sessions show as **sleeping** (`◌`) in the
  picker; attaching starts a fresh shell in its cwd and shows the old
  scrollback above a `── resumed <date> ──` divider.
- [ ] **8.4** Per-session shell history (`HISTFILE` per session), so ↑ in a
  resumed shell shows that session's commands. *Done when:* two resumed
  sessions have different histories.
- [ ] **8.5** Relaunch policy: record each terminal's foreground command line
  (`/proc/<pid>/cmdline`) and cwd in `session.json`; on resume relaunch
  **agents** with their resume command (§3.7) and **editors** from
  `[resume] relaunch_editors` with the same command line; anything else gets
  the "not restarted" note. *Done when:* a session that ran `htop` comes back
  as a shell with the note, and one that ran `nvim main.go` reopens `main.go`.
- [ ] **8.6** An orchestrator session comes back with its specialists in their
  windows, each agent resumed with its own resume command.
- [ ] **8.7** Optional systemd user unit (`goatui.service`) or Hyprland
  `exec-once = goatui server`.
- [ ] **8.8** Restore each window to its saved Hyprland workspace.
- [ ] **8.9** 🚦 **Gate:** reboot; `goatui --auto` brings back the last
  session tree: shells with their scrollback and history, Claude Code
  conversations resumed, `nvim` reopened, and `htop` **not** restarted.

### v1.0 GOAT: release

- [ ] **R.1** Config file complete with defaults: prefix key, shell, resume
  mode, skills chooser and sources, MCP port, agent commands.
- [ ] **R.2** Clean shutdown: SIGHUP every process group, close PTYs,
  `http.Server.Shutdown`, restore the terminal; no orphans.
- [ ] **R.3** CI on GitHub Actions: `go vet`, `gofmt`, `go test -race`.
- [ ] **R.4** Releases with GoReleaser; AUR package `goatui-bin`.
- [ ] **R.5** Docs: README with Hyprland setup, a GIF, and a man page.
- [ ] **R.6** 🚦 **Gate:** fresh Arch install → `yay -S goatui-bin` → the full
  run-through passes twice.

### Later (unscheduled)

- Git worktree per specialist (`spawn_agent --worktree`).
- Remote sessions over SSH (Wish v2): attach to a server on another machine.
- Search across every transcript (`goatui log --all --grep`).
- A non-Hyprland "full" mode with splits and tabs, for plain TTYs and SSH.

---

## 8. Open questions

- **Frame protocol:** send full emulator snapshots throttled at ~30 fps
  (simple), or cell diffs (efficient)? Start simple, measure with `yes` and
  `htop`.
- **Resize with several clients:** the smallest client wins (tmux default), or
  the most recently active client?
- **Session naming:** auto names from cwd + command, or ask on create?
- **Promoting while an orchestrator exists:** what happens to the old
  orchestrator and its specialists? (a) it becomes a plain session and its
  specialists move to the new orchestrator; (b) it becomes plain and keeps its
  specialists, read-only; (c) promotion is refused while it has specialists.
- **"First agent becomes the orchestrator":** if you start Claude Code in a
  plain session just to ask a quick question, it becomes the orchestrator.
  Fine, or should the first promotion also ask?
- **Helper pane placement in Hyprland mode:** a split inside the agent's
  window (current plan), or a small floating Hyprland window?
- **Agent results in transcripts:** reading the answer from the screen is a
  heuristic for full-screen agents. Prefer the agent's own conversation log
  where one exists (Claude Code keeps per-session JSONL files)?
- **Transcript retention:** how long are transcripts kept, and how big can one
  get before rotating?
- **Security:** the Unix socket is user-only (`0600`) and the MCP port listens
  on localhost only. Is a token on the MCP endpoint needed?

**Decided (2026-11-20):**

- Auto mode creates a new session when every session is attached (§3.3).
- `last_touched_at` counts only human keystrokes, pastes and Enter (§3.2).
- Sessions start as terminals; one agent per session or sub-session; panes are
  only for interactive input (§2, §3.5).
- Specialists live in sub-sessions of the orchestrator session, open in their
  own windows on the orchestrator's workspace, and resume with it (§3.1, §3.2).
- The first agent started becomes the orchestrator; `prefix+O` promotes
  another, with a warning; only one orchestrator (§3.4).
- Only the orchestrator can spawn specialists; one level deep (§3.4).
- The orchestrator chooses a specialist's skills by default; the user can be
  the chooser instead (§3.4).
- A session becomes an agent session when you launch an agent in it (§2).
- Agents notify you when they become `blocked` or `done` (§3.4).
- Two-level taxonomy, tags → subtags, with built-in defaults you can extend;
  specialists use subtags, tags are only for search; a specialist loads any
  number of skills with its subtag (§3.4).
- GoATUI's skill metadata lives in YAML (`tags.yaml`, `skills.yaml`);
  `SKILL.md` stays in plain Claude Code format (§3.4).
- Specialist profiles are Markdown folders in Claude Code skill format (§3.4).
- Skill sources (GoATUI, Claude global, Claude project) are a setting (§3.4).
- A specialist stays open after reporting; closing it is the orchestrator's
  call and discouraged; catching up goes report → transcript → screen (§3.4).
- Transcripts use `<entry>`/`<prompt>`/`<result>` tags (§3.6).
- Supported agents: Claude Code, Codex, AGY, Pi and OpenCode (§3.7).
- Cold resume restores shells (scrollback + history); it relaunches only
  agents (with their own resume command, task not re-sent) and editors;
  nothing else is restarted (§3.2).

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
