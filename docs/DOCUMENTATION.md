# GoATTY user guide

Everything you need to use GoATTY: windows and keys, sessions, agents and
specialists, helper panes, transcripts, resume, the MCP tools, and every
configuration option. The design behind it is in [VISION.md](VISION.md).

## Contents

1. [What GoATTY is](#1-what-goatty-is)
2. [Getting started](#2-getting-started)
3. [Using a window](#3-using-a-window)
4. [The command line](#4-the-command-line)
5. [Agents](#5-agents)
6. [Orchestrators and specialists](#6-orchestrators-and-specialists)
7. [Skills](#7-skills)
8. [Helper panes](#8-helper-panes)
9. [Transcripts](#9-transcripts)
10. [Resume](#10-resume)
11. [MCP: tools for agents](#11-mcp-tools-for-agents)
12. [Configuration](#12-configuration)
13. [Files and environment variables](#13-files-and-environment-variables)
14. [Troubleshooting](#14-troubleshooting)
15. [Versions](#15-versions)

---

## 1. What GoATTY is

GoATTY is a terminal emulator, like kitty or ghostty, built for running coding
agents: Claude Code, Codex, AGY, Pi and OpenCode. It runs natively on Wayland
and is made to live in Hyprland's tiles. Three things set it apart from a
normal terminal:

- **Nothing dies when you close a window.** A background server owns every
  shell and agent. Closing a window only detaches; open another window and
  you're back where you were.
- **Agents can work together.** An orchestrator agent hands tasks to
  specialist agents, each in its own terminal with its own skills, shown as
  tabs in the orchestrator's window.
- **Everything is written down.** Every terminal keeps a transcript of what
  was typed and what came back, and agents can read it.

### Words you'll see

| Word             | What it means                                                                                                     |
| ---------------- | ----------------------------------------------------------------------------------------------------------------- |
| **Server**       | `goatty server`, the background process that owns everything. It starts by itself the first time you open GoATTY. |
| **Window**       | A GoATTY window on your desktop. It shows one session. Closing it detaches.                                       |
| **Session**      | A terminal you can come back to. It starts as a shell, and it can run anything, including one agent.              |
| **Sub-session**  | A specialist's terminal, inside an orchestrator's session. It opens, resumes and closes with its parent.          |
| **Helper pane**  | A small split inside a window, for typing a password or answering a prompt.                                       |
| **Free agent**   | An agent that is neither an orchestrator nor a specialist: just you and an agent.                                 |
| **Orchestrator** | An agent that can start specialists and give them tasks. Marked `★`.                                              |
| **Specialist**   | An agent started by an orchestrator for one kind of work, with its own skills. Marked `◆`.                        |
| **Transcript**   | A session's log: each command or agent turn, with what came back.                                                 |

### Session names

Each new session gets a letter, and GoATTY asks for a name with a default
filled in: the first session is `A1`, the next `B1`, then `C1`, and so on.
Press Enter to keep the default, or type your own name (`api-work`).

Sub-sessions are never asked. An orchestrator in session `A` gets specialists
named `A2`, `A3`, …, shown with their profile: `A2 · ui-builder`. Renaming a
session keeps its letter. After `Z` come `AA`, `AB`, and so on.

---

## 2. Getting started

### Build and install

```sh
git clone git@github.com:gecarval/GoATTY.git
cd GoATTY
make install   # the OpenGL build, into ~/.local/bin
```

| Command                                              | What it does                                                                                                                             |
| ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `make install`                                       | builds the OpenGL build and installs it with the man page, desktop entry, icon and missing fonts, and adds the MCP server to Claude Code |
| `make install RENDERER=vulkan` (or `install-vulkan`) | the same with the Vulkan build (needs `vulkan-headers`)                                                                                  |
| `make install-opengl`                                | the OpenGL build, by name                                                                                                                |
| `make mcp`                                           | only adds GoATTY's MCP server to Claude Code ([§11](#11-mcp-tools-for-agents))                                                           |
| `make fonts`                                         | only installs the default fonts that are missing                                                                                         |
| `make deps`                                          | only installs the missing packages the build and GoATTY need                                                                             |
| `make config`                                        | only writes `~/.config/goatty/config.toml` if you have none, and the current defaults beside it                                          |
| `make uninstall`                                     | removes what `make install` put there                                                                                                    |
| `make` (or `make opengl`) / `make vulkan`            | only build, into `bin/opengl/` (the default) or `bin/vulkan/`                                                                            |

The build needs Go 1.27+ with cgo and the development files that
`pkg-config` knows as `wayland-client`, `wayland-cursor`, `wayland-egl`,
`egl` and `xkbcommon` (the Vulkan build: `vulkan-headers`, and no EGL).
GoATTY also uses `wl-copy`/`wl-paste` (wl-clipboard), `notify-send`
(libnotify), `fc-match` (fontconfig), and `curl`, `tar` and `xz` to fetch
fonts. `make` and `make install` check all of these first and install the
missing packages with pacman, apt, dnf or zypper, through `sudo` (the
package manager asks before changing anything). When nothing is missing
they install nothing and never ask for a password. `make install NODEPS=1`
skips this, `make deps` runs only this step, and a package build
(`DESTDIR`) skips it. The build itself needs no X11 files and no root. `~/.local/bin` must be on your `PATH`. For a system-wide install, run
`sudo make install PREFIX=/usr/local` (and uninstall with the same `PREFIX`).

`make install` gives you a config to edit: when `~/.config/goatty/config.toml`
(`$XDG_CONFIG_HOME/goatty`) doesn't exist, it writes the default one there
(the example in [§12](#12-configuration)). A config you already have is never
touched; instead, `config.example.toml` beside it is refreshed with the
current defaults, so you can copy over options added since. `make uninstall`
removes only that `config.example.toml`.

`make install` also installs the fonts the default config uses when
fontconfig can't find them: **FiraCode Nerd Font Mono** (the terminal font)
and **Noto Color Emoji**. They are downloaded into
`~/.local/share/fonts/goatty` (`$(PREFIX)/share/fonts/goatty`); fonts you
already have, from your distribution or elsewhere, are left alone. Without a
network the install still succeeds and GoATTY uses another monospace font.
Skip this step with `make install NOFONTS=1`; `make uninstall` removes only
that `goatty` font folder.

### Your first session

1. Run `goatty`. There are no sessions yet, so GoATTY starts the server, asks
   for a name (Enter keeps `A1`) and opens a shell. Use it like any terminal.
2. Start something long, like `htop`, and **close the window**. `htop` keeps
   running in the server.
3. Run `goatty` again. The session menu opens over the window:

```
╭─ Which session do you want to resume? ─────────╮
│ ▸ A1              htop     idle      1 min ago  │
│   + new session                                 │
╰─────────────────────────────────────────────────╯
```

4. Press Enter. `A1` comes back, with `htop` still running.

**In the menu:** move with the arrow keys or the mouse, type to filter,
press Enter to open, Ctrl+X to end the selected session, Esc to close.
`+ new session` creates one. The rows stay live while the menu is open.

| Mark | Meaning                                                                                         |
| ---- | ----------------------------------------------------------------------------------------------- |
| `★`  | an orchestrator's session                                                                       |
| `◆`  | one of its specialists (listed for information; they open with their orchestrator, never alone) |
| `●`  | already open in another window                                                                  |
| `◌`  | sleeping: saved before a reboot, ready to resume (§10)                                          |

### Manual mode and auto mode

| Command                     | What happens                                                                                                                                                                                           |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `goatty`                    | **Manual mode:** the session menu.                                                                                                                                                                           |
| `goatty --auto`             | **Auto mode:** opens the most recently touched session that no window is showing. If every session is already open somewhere, it creates a new one and names it automatically. It never asks anything. |
| `goatty --auto-with-naming` | Auto mode, but it asks for a name when it creates a session.                                                                                                                                           |
| `goatty new`                | Always a new session.                                                                                                                                                                                  |

"Touched" means **you** typed, pasted or pressed Enter in it. Resizing, agent
output and prompts sent by an orchestrator don't count.

Auto mode never shows one session in two windows. With `A1` as your only
session:

1. Open a window with `goatty --auto`: it resumes `A1`.
2. Open a second one: `A1` is already open, so it creates `B1`.
3. Close the first window, then open another: `A1` is free again and was
   touched most recently, so it comes back.

To show one session in two windows on purpose, use the session menu and choose the
session marked `●`. Both windows then show the same terminal (see
[Several windows on one session](#several-windows-on-one-session)).

To make plain `goatty` behave like `--auto`, set `[resume] mode = "auto"` in
the config (§12).

### Hyprland

GoATTY windows have the class `goatty` and titles like `goatty: api-work` or
`goatty: api-work › A3 · go-tester`, so binds and window rules can find them:

```ini
bind = SUPER, Return,       exec, goatty --auto   # resume the last session
bind = SUPER SHIFT, Return, exec, goatty          # pick a session
bind = SUPER ALT, Return,   exec, goatty new      # always a new session

windowrule {
    name = goatty
    match:class = ^(goatty)$
    opacity = 0.95
}
```

A specialist's window opens on **its orchestrator's workspace**, without
taking focus. You can watch a video on workspace 2 while specialists open
quietly on workspace 1.

---

## 3. Using a window

A window shows the session and **one status line**: the session name, the
agent's state, how many windows show this session, and short messages such as
`copied 42 chars`. Two things appear only when they exist: a row of tabs when
an orchestrator shows its specialists as tabs (§6), and a helper pane while
one is open (§8). GoATTY's menus, dialogs and prompts open as boxes over the
middle of the window; the terminal stays visible around them.

### Keys

GoATTY works like kitty: **there is no prefix key.** Every GoATTY shortcut is
Ctrl+Shift plus one key, and every other key goes to the program. Where kitty
has the same action, GoATTY uses kitty's key.

| Key                          | What it does                                            |
| ---------------------------- | ------------------------------------------------------- |
| Ctrl+Shift+C                 | copy the selection                                      |
| Ctrl+Shift+V                 | paste, safely (below)                                   |
| Ctrl+Shift+Up / Down         | scroll one line                                         |
| Ctrl+Shift+PageUp / PageDown | scroll one page                                         |
| Ctrl+Shift+Home / End        | jump to the top / bottom of the scrollback              |
| Ctrl+Shift+= / Ctrl+Shift+-  | bigger / smaller font (for this session)                |
| Ctrl+Shift+Backspace         | reset the font size                                     |
| Ctrl+Shift+Enter             | open a helper pane (§8)                                 |
| Ctrl+Shift+W                 | close the helper pane                                   |
| Ctrl+Shift+] / Ctrl+Shift+[  | focus the next / previous pane                          |
| Ctrl+Shift+S                 | session menu: switch this window to another session   |
| Ctrl+Shift+Left / Right      | previous / next tab, when specialists show as tabs (§6) |
| Ctrl+Shift+O                 | make this window's agent an orchestrator (§6)           |
| Ctrl+Shift+F1                | help                                                    |

**Ctrl+C and Ctrl+V always belong to the program.** Ctrl+C interrupts, and
Ctrl+V does whatever the program uses it for: it inserts the next key
literally in a shell, starts a block selection in vim and pastes an image in
Claude Code. Use Ctrl+Shift+V to paste text.

To use another modifier than Ctrl+Shift, set `[keys] goatty_mod`. Every
shortcut can also be changed or turned off one by one in `[keys]` (§12).

### Select, copy and paste

- **Select** by dragging with the mouse. Double-click selects a word,
  triple-click a line. When the program uses the mouse itself (vim, htop),
  hold **Shift** while you drag.
- **Copy on select** is on by default: releasing the mouse copies the
  selection, and the status line says `copied 42 chars`. Turn it off with
  `copy_on_select = false`; then Ctrl+Shift+C copies.
- **Copies come out clean:** trailing spaces are trimmed, and a long command
  that wrapped over several rows copies as one line.
- **Paste** with Ctrl+Shift+V. Pasted text can hide escape sequences that a
  program would run as keystrokes, so before anything reaches the program
  GoATTY:
  - removes control characters (tabs and newlines stay);
  - wraps the text in bracketed paste when the program asked for it, so shells
    and agents treat it as one paste instead of typed commands;
  - can ask before pasting several lines into a program that didn't ask for
    bracketed paste (`confirm_multiline_paste = true`).
- **Middle-click paste:** set `target = "primary"` or `"both"` to also copy
  to the primary selection.
- **Right-click menu:** a right click opens a small menu at the pointer, as
  in Ghostty: Copy, Paste, switch session, open a helper pane, make this
  agent an orchestrator, and help, each with its shortcut. Click a row, or
  hold the right button, move onto a row and let go; the arrows and Enter
  work too, and Esc or a click outside closes it. In programs that use the
  mouse (vim, htop) the right click is theirs; hold Shift to get the menu.

### Several windows on one session

When two windows show the same session (you picked a `●` session in the
session menu), typing in either reaches the same terminal.

- **The session fits the smallest window.** Its columns and rows fit the
  smallest window that shows it, so no window ever cuts the text off. Bigger
  windows show the same text with blank space around it. When the smallest
  window closes, the session grows to fit the next one.
- **Font size belongs to the session.** Ctrl+Shift+= in one window makes the
  text bigger in every window that shows that session. Each session keeps its
  own font size.

### Switching and closing

- **Ctrl+Shift+S** opens the session switcher, a menu over the current
  session: type to filter, ↑/↓ and Enter (or a click) to open, Ctrl+X to
  kill, Esc to close. Its rows stay live while it's open. The session you
  leave keeps running.
- **Switching to a session another window shows swaps them:** that window
  takes the session you left, so each window still shows one session
  (`[window] swap_on_switch`, on by default; off, both windows show it).
- **Ctrl+Shift+F1** lists every shortcut in the same kind of menu.
- **Closing the window** detaches. Everything inside keeps running.
- **Ending a session:** type `exit` in its shell, press Ctrl+X on it in the
  session menu, or run `goatty kill <name>`.

### Fonts and images

GoATTY draws ligatures (`->`, `!=`), colour emoji 🐐, and images. Programs
show images with the kitty graphics protocol or sixel, for example
`kitten icat picture.png`. Choose the font, its size and the colours in
`[font]` and `[colors]` (§12).

---

## 4. The command line

### `goatty --help`

```
GoATTY: a terminal emulator for running and managing coding agents.

Usage:
  goatty [options]
  goatty <command> [arguments]

Options:
  -a, --auto              open the most recently touched session that no
                          window shows; if every session is open, create one
                          and name it automatically
      --auto-with-naming  like --auto, but ask for a name when creating one
  -h, --help              show this help; goatty <command> --help for one command

Commands:
  new [name]              create a session (a shell) and open it
  attach <name>           open a session by name or id
  ls                      list sessions as a tree
  log <name>              print a session's transcript
      --sub <name>          a sub-session's transcript instead
      --tail <N>            only the last N entries
      --grep <pattern>      only the entries that match
  kill <name>             end a session and its sub-sessions
  server                  run the server in the foreground (for debugging)
  report-state <state>    for agent hooks: working, idle, blocked or done

With no options, goatty opens the session picker.
Set [resume] mode = "auto" in ~/.config/goatty/config.toml to make it act
like --auto.
```

### Commands

**`goatty new [name]`** creates a session running your shell and opens it in
this window. Without a name, GoATTY asks, with the next default (`C1`) filled
in.

```sh
goatty new             # asks; Enter keeps the default
goatty new api-work    # named right away
```

**`goatty attach <name>`** opens a session by name or id. Attaching to an
orchestrator's session also reopens every specialist's window on that
orchestrator's workspace.

```sh
goatty attach api-work
```

**`goatty ls`** prints every session as a tree. It's handy in scripts and
Hyprland binds.

```
$ goatty ls
★ api-work              claude   working   2 min ago
  ◆ A2 · ui-builder     codex    idle
  ◆ A3 · go-tester      claude   working
★ B1                    codex    idle      20 min ago
● notes                 nvim     idle      1 h ago
  D1                    claude   blocked   3 h ago
```

**`goatty log <name>`** prints a session's transcript (§9).

```sh
goatty log api-work                  # the whole transcript
goatty log api-work --tail 5         # the last five entries
goatty log api-work --grep 'go test' # only entries that mention go test
goatty log api-work --sub A3         # specialist A3's transcript
```

**`goatty kill <name>`** ends a session, everything running in it, and its
sub-sessions.

**`goatty server`** runs the server in the foreground, printing what it does.
You don't need it normally: the first `goatty` starts the server in the
background, logging to `~/.local/state/goatty/server.log`.

**`goatty report-state <state>`** is for agent integrations, not for you. An
agent's hook calls it to tell GoATTY the agent is `working`, `idle`, `blocked`
or `done` (§5).

---

## 5. Agents

### Starting an agent

Type the agent's command in any session: `claude`, `codex`, `agy`, `pi` or
`opencode`. GoATTY notices and asks in a dialog over the middle of the window:

```
╭─ Orchestrator ─────────────────────╮
│ claude started in D1.               │
│ Make it an orchestrator?            │
│          [  Yes  ]  [  No  ]        │
╰─ y yes · n no · ←→ enter ──────────╯
```

- Press **n** or **Esc**, or choose **No** (the default): it's a **free
  agent**, just you and the agent.
- Press **y**, or choose **Yes**: it becomes an **orchestrator** and can
  start specialists (§6). ←/→ move between the buttons, Enter or a click
  presses one.

The dialog takes that answer and then gives the keyboard back to the
agent. It isn't asked for agents GoATTY starts itself (specialists, and agents
brought back after a reboot), and when the orchestrator limit is reached the
status line shows `max orchestrators reached (N)` instead.

A session runs **one agent at a time**. When the agent quits, the session is
a plain shell again.

### Agent states

The status line, the tabs and the session menu show what each agent is doing:

| State     | Meaning                                                                        |
| --------- | ------------------------------------------------------------------------------ |
| `working` | busy with a turn                                                               |
| `idle`    | waiting for your next prompt                                                   |
| `blocked` | waiting for you: an approval or a question                                     |
| `done`    | finished its turn or its task; it becomes `idle` once you type in that session |
| `unknown` | GoATTY can't tell (it never guesses `done`)                                    |

GoATTY reads the state from the agent's integration (a hook or extension
inside the agent) and, only for an agent without one, from the bottom of its
screen: `blocked` needs a real question there (a `❯ 1.` choice or `[y/n]`),
and `working` the agent's "esc to interrupt" line. Words in the agent's
answers never change the state.

### Notifications

When an agent becomes `blocked` or `done`, GoATTY sends a desktop notification
such as *"api-work · claude is waiting for approval"*. It stays quiet when
that agent's window is already focused, and clicking the notification can
focus the window. Choose which states notify with `[notify] on`.

### How GoATTY recognises an agent

In order of trust:

1. **Its integration:** the agent's hook or extension tells GoATTY which agent
   it is.
2. **The program name:** `claude` and `agy` show up by name.
3. **As a last resort, the command line:** an agent that runs under `node` or
   `python3` (pi runs as `node …/pi`) is found by looking at its arguments.

### Supported agents

| Agent       | Command    | How it's resumed after a reboot                       |
| ----------- | ---------- | ----------------------------------------------------- |
| Claude Code | `claude`   | `claude --resume <id>`, else `claude --continue`      |
| AGY         | `agy`      | `agy --conversation <id>`, else `agy --continue`      |
| Pi          | `pi`       | `pi --session <id>`, else `pi --continue`             |
| Codex       | `codex`    | `codex resume <id>`, else `codex resume --last`       |
| OpenCode    | `opencode` | `opencode --session <id>`, else `opencode --continue` |

### Installing the Claude Code integration

GoATTY reads agent states off the screen on its own, but a hook is exact and
also gives GoATTY Claude's session id (for resume) and its conversation log
(for complete transcript answers). Add this to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "UserPromptSubmit": [{ "hooks": [{ "type": "command", "command": "goatty report-state working --agent claude" }] }],
    "PreToolUse":       [{ "matcher": "*", "hooks": [{ "type": "command", "command": "goatty report-state working --agent claude" }] }],
    "Notification":     [{ "hooks": [{ "type": "command", "command": "goatty report-state blocked --agent claude" }] }],
    "Stop":             [{ "hooks": [{ "type": "command", "command": "goatty report-state done --agent claude" }] }]
  }
}
```

`goatty report-state` reads the hook's JSON from its input, and does nothing
outside GoATTY, so the hooks are safe in every terminal. Codex has hooks of
the same shape (`session_id` in their input), AGY's report `conversationId`,
and Pi and OpenCode take an extension or plugin that runs the same command;
those four haven't been tried with GoATTY yet.

The commands can be changed in `[agents.<name>]` (§12).

---

## 6. Orchestrators and specialists

An **orchestrator** splits work into tasks and hands each one to a
**specialist**: an agent started for one kind of work (UI, tests, docs…),
with only the skills it needs. Each specialist runs in its own sub-session,
shown as a tab in the orchestrator's window, or in a window of its own
(see [Where specialists appear](#where-specialists-appear)).

```
 ★ orchestrator session "api-work"                  skills: orchestration
   │  spawn_agent(specialist="go-tester", task="add tests for pane.Resize")
   ├──────────────► ◆ sub-session A3 · go-tester     skills: go-testing, go-race
   │  spawn_agent(specialist="ui-builder", task="build the session menu")
   └──────────────► ◆ sub-session A2 · ui-builder    skills: bubbletea, lipgloss-layout
            ▲                    │
            └── report_result ───┘
```

### Making an orchestrator

- Answer **y** when GoATTY asks as the agent starts (§5), or
- focus a free agent's window later and press **Ctrl+Shift+O**. If that agent
  wasn't started with the orchestration skills, GoATTY warns you first:

```
Make "D1 · claude" an orchestrator?
It was not started with the orchestration skills, so it may not know how to
delegate. [y/N]
```

**Specialists can't become orchestrators.** Ctrl+Shift+O in a specialist's
window is refused with `specialists can't become orchestrators`.

### Several orchestrators

You can run as many orchestrators as you like, each with its own specialists.
An orchestrator only sees and manages **its own** specialists, and starting a
new orchestrator never pauses the others. To cap them:

```toml
[orchestration]
max_orchestrators = 3   # per user; 0 = no limit (the default)
max_specialists   = 4   # per orchestrator; 0 = no limit (the default)
```

At a limit, GoATTY refuses with `max orchestrators reached (3)` or
`max specialists reached for this orchestrator (4)`.

### What happens during a delegation

1. The orchestrator calls `spawn_agent(specialist, task, skills?)` (§11).
2. GoATTY creates a sub-session (`A2`), adds its tab (or opens its window
   on the orchestrator's workspace, without taking focus), and starts the
   specialist's agent. If the agent asks whether to trust the folder, GoATTY
   answers yes.
3. Once the agent is ready, GoATTY sends the first prompt, built from the specialist's profile: its
   role, the task, and *"Your skills: bubbletea, lipgloss-layout. Read them
   with `read_skill` before starting."*
4. The specialist works. You can watch its window or type into it any time.
5. When it's done, it calls `report_result(summary, status)`. Its state
   becomes `done` and the orchestrator gets the report.

**Specialists stay open after reporting.** The orchestrator can give one a
follow-up task with `send_task`, and the specialist still has its context.
The orchestrator can close one with `close_subsession`, but the orchestration
skill tells it not to. You can always close a specialist yourself.

**Only orchestrators delegate, one level deep.** A specialist that calls
`spawn_agent` gets `specialists cannot spawn agents`.

**How an orchestrator catches up** on a specialist, cheapest first: its
report, then the end of its transcript (`read_transcript`), then its live
screen (`read_pane`).

### Where specialists appear

`[specialists] show` (§12) decides:

- `"tabs"` (the default): the orchestrator's window shows tabs, like a
  browser's: the orchestrator and each specialist. Click one or use
  Ctrl+Shift+Left/Right. A tab's title is green when its agent is `done`,
  red when it is `blocked` or `unknown`, and the normal colour otherwise.
- `"window"`: each specialist gets its own window on the orchestrator's
  workspace, opened without taking your focus.
- `"hidden"`: no window at all, until the specialist needs you (a question
  or an approval); then its window opens.

When a specialist's agent asks whether to trust the folder, GoATTY answers
yes for you (`trust = "auto"`), since its orchestrator already works there;
set `trust = "ask"` to answer it yourself in the specialist's window.

### When the orchestrator quits

If the orchestrator's agent exits, **its specialists exit with it**: GoATTY
ends their agents and closes their tabs or windows, and the session goes back
to a plain shell. A reboot doesn't count as quitting: after a reboot the
orchestrator comes back with its specialists (§10).

### Writing a specialist profile

A specialist is a folder with a `SPECIALIST.md` file in
`~/.config/goatty/specialists/`:

```
~/.config/goatty/specialists/ui-builder/SPECIALIST.md
```

```markdown
---
name: ui-builder
description: Builds Bubble Tea views and Lip Gloss layouts.
subtag: ui                            # the team this specialist belongs to
agent: codex                          # claude | codex | agy | pi | opencode
skills: [bubbletea, lipgloss-layout]  # used when nobody chooses
---
You are the UI specialist. Keep views compact; one status line max.
Report back with report_result when done.
```

The text under the frontmatter is the role prompt. `skills` must all carry the
specialist's subtag (§7), or the profile is rejected.

---

## 7. Skills

A **skill** is a folder with a `SKILL.md` file, in exactly the format Claude
Code uses, so one skill folder works in both tools. GoATTY never writes into
`SKILL.md`; it keeps its own information in two YAML files.

### Tags and subtags

Skills are sorted in two levels: **tags** (like `frontend`) group **subtags**
(like `ui` and `ux`). There are only two levels.

- **A specialist belongs to one subtag** and can load any number of skills,
  but only skills with its subtag. A `ui` specialist can't load a `unit`
  (testing) skill.
- **Tags are only for searching.** Searching `frontend` finds every skill
  under `ui`, `ux`, and so on. Tags never allow or block anything.

`~/.config/goatty/tags.yaml` holds the taxonomy. GoATTY ships these defaults,
and you can add your own:

```yaml
frontend: [ui, ux, accessibility, web, tui]
backend:  [api, database, auth, performance]
testing:  [unit, integration, e2e]
devops:   [ci, containers, packaging, infra]
docs:     [writing, reference]
security: [audit, secrets]
data:     [ml, analytics]
meta:     [orchestration]
```

`~/.config/goatty/skills.yaml` gives each skill its subtags. A skill can have
several:

```yaml
bubbletea:       [ui]
lipgloss-layout: [ui, ux]
go-testing:      [unit]
orchestration:   [orchestration]
```

A skill with no entry is **untagged**: you can see it, but no specialist can
load it until you give it a subtag.

### Where skills come from

Choose which folders agents may load skills from:

```toml
[skills]
sources = ["goatty"]   # add "claude-global" and/or "claude-project"
```

| Source           | Folder                     |
| ---------------- | -------------------------- |
| `goatty`         | `~/.config/goatty/skills`  |
| `claude-global`  | `~/.claude/skills`         |
| `claude-project` | `<project>/.claude/skills` |

### Who picks a specialist's skills

| `skills_chooser`           | Who picks                                                                                                                                                                               |
| -------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `"orchestrator"` (default) | The orchestrator passes `skills` to `spawn_agent`. If it passes none, the profile's `skills` apply.                                                                                     |
| `"user"`                   | You do: the specialist's window opens with a checklist, *"Which skills should this agent load?"*, already ticked with the orchestrator's choice and limited to the specialist's subtag. |

---

## 8. Helper panes

Agents can't type passwords. When an agent needs `sudo`, an SSH password or
any other prompt answered:

1. The agent calls `open_input_pane(command, reason)`.
2. GoATTY splits the agent's window, runs the command in the new pane and
   sends you a notification.
3. You type your password in the pane.
4. When the command finishes, GoATTY closes the pane and gives the agent the
   exit code and the last lines of output.

**What you type in a helper pane is never written anywhere.** The transcript
records only the command, who asked for it and the exit code.

You can open a helper pane yourself with **Ctrl+Shift+Enter**, move between
it and the agent with **Ctrl+Shift+]** and **Ctrl+Shift+[**, and close it with
**Ctrl+Shift+W**.

A helper pane opens under the terminal, after a blank line and a thin rule,
or beside it past a thin rule column in a wide window (`[window]
helper_split`: `"auto"`, `"down"` or `"right"`). A helper an agent opened
shows what it runs, and why, inside its rule. A session has one helper pane at a time by default
(`[window] max_helpers`; `0` means no limit, and more stack in the helper
area): Ctrl+Shift+Enter then focuses the open one, and an agent's
`open_input_pane` is refused until it closes.

**Agents can't run in helper panes.** If you start one there, GoATTY stops it
and prints `agents can't run in helper panes`.

---

## 9. Transcripts

Every session and sub-session writes a transcript: one entry per shell
command or agent turn.

```
<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoATTY" exit="0">
<prompt>ls -la</prompt>
<result>
drwxr-xr-x  4 kazekura kazekura    4096 Nov 20 21:52 .
drwxr-xr-x  9 kazekura kazekura    4096 Nov 18 17:28 ..
</result>
</entry>
```

- **`by`** says who sent the prompt: `user`, `orchestrator` or `agent`.
- **Shell commands** are cut out exactly, with their exit code, using marks
  that GoATTY's shell integration adds to zsh and bash.
- **Agent turns:** the prompt is what was submitted, and the result is the
  agent's answer, taken from the agent's own conversation log when it keeps
  one (Claude Code does), otherwise from the screen. Agent entries also record
  the agent's session id, which resume uses (§10).
- Colours are stripped. Very long results keep their first and last 100 lines
  around a `<truncated lines="1234"/>` marker.
- **Helper-pane input never appears**, only the command and its exit code.

### Reading transcripts

```sh
goatty log api-work --tail 5
goatty log api-work --grep 'go test'
rg -A8 '<prompt>.*go test' ~/.local/state/goatty/sessions/api-work/transcript.log
```

Agents read them with the `read_transcript` tool (§11).

### Size

A transcript never grows past **1 MB** by default. When a new entry would go
over, the oldest entries are dropped. Change the limit with:

```toml
[transcripts]
max_size = "1MB"   # e.g. "512KB" or "5MB"
```

### Secrets are censored

Commands and their output can carry secrets: `export GITHUB_TOKEN=…`,
`echo $API_KEY`, a password in a URL. GoATTY censors them **before** anything
is saved or shown to an agent, so the real value never reaches a file:

```
<prompt>export GITHUB_TOKEN=«redacted:github-pat»</prompt>
```

It recognises:

- **values of secret-looking environment variables** (names containing
  `TOKEN`, `SECRET`, `KEY`, `PASSWORD`, …), wherever they appear later, so
  `echo $GITHUB_TOKEN` is censored in its output too;
- **well-known key formats** (GitHub, AWS, Slack, OpenAI and Anthropic keys,
  private keys, JWTs, and many more), even with no telling name;
- **passwords in commands:** `--password=…`, `Authorization: Bearer …`
  headers, and `user:password@` in URLs.

This covers transcripts, saved scrollback, the server log, and what agents
read with `read_transcript` and `read_pane`. Your window still shows the real
text.

**To keep a command out of the transcript entirely, start it with a space.**
And GoATTY can't spot a secret with no telling name and no known format (a
password typed as a plain argument), so prefer environment variables or a
helper pane for those. The same goes for text typed ahead while a command is
still running: the terminal echoes it in pieces that no rule can recognise. Tune it in `[transcripts.redact]` (§12).

---

## 10. Resume

### While the server runs

As long as the server is running, nothing is lost: close windows, let a window
crash, restart Hyprland. Open GoATTY again and every session is exactly as you
left it, with the same programs, screen, scrollback, and agents mid-task.

### After a reboot

The server saves the session tree, so after a reboot your sessions show up in
the session menu as **sleeping** (`◌`). Opening one brings back:

| What was running | What GoATTY does                                                                                                                                       |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| a shell          | a fresh shell in the same folder, with the old scrollback (in its colours) above a `── resumed <date> ──` line, and that session's command history (↑) |
| a coding agent   | relaunches it with the agent's own resume command (`claude --resume <id>`), so the conversation continues; the task is not sent again                  |
| an editor        | relaunches it with the same command line (`nvim main.go` reopens `main.go`)                                                                            |
| anything else    | **not restarted**; the shell shows `── "htop" was running before the reboot; not restarted ──`                                                         |

Programs other than agents and editors aren't restarted because one of them
may be why you rebooted. The list of editors is a setting:
`[resume] relaunch_editors`.

**Where the agent's id comes from:** while an agent runs, its integration
tells GoATTY its session id, and GoATTY saves it with the session and in the
transcript. If no id was saved, GoATTY uses the agent's "continue the latest
conversation" flag in the same folder.

**An orchestrator comes back whole:** opening its session brings back every
specialist (as tabs, or in their windows on its workspace), each agent
resumed.

**Folders stay trusted:** an agent that asks whether to trust its folder when
it comes back (Claude Code does) gets yes from GoATTY, since it ran there
before (`[resume] trust_folders`, on by default).

To have the server ready at login, add `exec-once = goatty server` to your
Hyprland config, or use the systemd user unit in `packaging/goatty.service`:

```sh
cp packaging/goatty.service ~/.config/systemd/user/
systemctl --user enable --now goatty.service
```

Your shell history is kept per session too, so ↑ in a resumed session shows
that session's commands. Commands that look like they carry a secret
(`export GITHUB_TOKEN=…`, an `Authorization:` header, `user:password@` in a
URL) are left out of that history file.

---

## 11. MCP: tools for agents

GoATTY runs an MCP server so agents can see and drive your sessions: read a
screen, run a command somewhere, ask you for a password, start specialists.

### Connecting an agent

The server listens on `http://127.0.0.1:7777/mcp` (Streamable HTTP). Every
terminal GoATTY starts has that address in `$GOATTY_MCP_URL`.

`make install` adds GoATTY to Claude Code for you, for every project (a
`goatty` server Claude Code already has is left as it is; `make install
NOMCP=1` skips this, and `make uninstall` removes it). To do it on its own,
run `make mcp`, or by hand:

```sh
claude mcp add --scope user --transport http goatty http://127.0.0.1:7777/mcp
```

When `[mcp]` requires a token, pass its file so the header is added too:
`make install MCP_TOKEN_FILE=~/.config/goatty/mcp.key`.

For other agents, add the same URL as a Streamable HTTP server in their MCP
settings.

To try the tools by hand, run `npx @modelcontextprotocol/inspector` and
connect to the same URL.

### Who's calling

GoATTY knows which session a call comes from. Every terminal has
`GOATTY_SESSION` and `GOATTY_PANE_ID` in its environment, and every tool takes
an optional `caller` argument filled from them. That's how a specialist only
sees its own skills, and how a specialist is refused when it tries to spawn.

### Tools

`?` marks an optional argument.

#### Sessions and terminals (any agent)

| Tool            | Arguments                            | What it does                                                                                                   |
| --------------- | ------------------------------------ | -------------------------------------------------------------------------------------------------------------- |
| `list_sessions` | none                                 | Returns the session tree: names, orchestrator or free, agent, state, last touched, open windows, sub-sessions. |
| `new_session`   | `name?`                              | Creates a session running a shell. Without a name it gets the next default (`C1`). Returns the name.           |
| `read_pane`     | `session`, `sub?`, `lines?`          | Returns the last lines of a terminal's screen as plain text, without colours.                                  |
| `send_text`     | `session`, `sub?`, `text`, `submit?` | Types `text` into a terminal as one paste; `submit: true` also presses Enter.                                  |

Example: an agent checks a test run in another session, then starts it again:

```
read_pane(session="infra", lines=20)
send_text(session="infra", text="go test ./...", submit=true)
```

#### Helper panes (any agent)

| Tool              | Arguments           | What it does                                                                                                                                                                                                 |
| ----------------- | ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `open_input_pane` | `command`, `reason` | Opens a helper pane in the caller's window, runs `command` there and notifies you. Waits until it finishes, closes the pane, and returns the exit code and the last lines of output. Refuses agent commands. |

```
open_input_pane(command="sudo pacman -S go", reason="install the Go toolchain")
→ exit code 0, plus the last lines of pacman's output
```

#### Transcripts (any agent)

| Tool              | Arguments                           | What it does                                                                     |
| ----------------- | ----------------------------------- | -------------------------------------------------------------------------------- |
| `read_transcript` | `session`, `sub?`, `tail?`, `grep?` | Returns transcript entries: the last `tail` ones, or only those matching `grep`. |

```
read_transcript(session="api-work", sub="A3", tail=3)
```

#### Skills (scoped to the caller)

| Tool            | Arguments                  | What it does                                                                              |
| --------------- | -------------------------- | ----------------------------------------------------------------------------------------- |
| `list_skills`   | `subtag?`                  | A specialist gets the skills it loaded. An orchestrator gets the skills with that subtag. |
| `read_skill`    | `name`                     | Returns a skill's `SKILL.md`, if the caller may load it.                                  |
| `search_skills` | `tag?`, `subtag?`, `text?` | For orchestrators: finds skills by tag, subtag or text.                                   |

Each skill is also readable as an MCP resource: `skill://{name}`.

#### Orchestration (orchestrators only)

| Tool               | Arguments                       | What it does                                                                                                                                                                                                           |
| ------------------ | ------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `list_specialists` | none                            | Returns the specialist profiles: name, description, subtag, agent, default skills.                                                                                                                                     |
| `spawn_agent`      | `specialist`, `task`, `skills?` | Starts a specialist in a new sub-session of the caller's session, shows it (`[specialists] show`), sends the first prompt. Returns the sub-session's name (`A2`) and transcript path. Every skill must carry the specialist's subtag. |
| `send_task`        | `sub`, `task`                   | Gives one of the caller's specialists a follow-up task.                                                                                                                                                                |
| `list_subsessions` | none                            | Lists the caller's specialists: state, last report, transcript path.                                                                                                                                                   |
| `close_subsession` | `sub`                           | Closes one of the caller's specialists. Allowed, but discouraged: an open specialist keeps its context.                                                                                                                |

```
spawn_agent(specialist="go-tester", task="add tests for pane.Resize",
            skills=["go-testing", "go-race"])
→ sub-session "A3", transcript ~/.local/state/goatty/sessions/api-work/subs/A3/transcript.log
```

#### Reporting (specialists)

| Tool            | Arguments           | What it does                                                                                                                                           |
| --------------- | ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `report_result` | `summary`, `status` | Marks the specialist `done` and delivers `summary` to its orchestrator. `status` says how it went, e.g. `done` or `failed`. The specialist stays open. |

### Errors you may see

| Message                                             | Why                                                                              |
| --------------------------------------------------- | -------------------------------------------------------------------------------- |
| `specialists cannot spawn agents`                   | a specialist called `spawn_agent`                                                |
| `specialists can't become orchestrators`            | Ctrl+Shift+O in a specialist's window                                            |
| `max orchestrators reached (N)`                     | `max_orchestrators` is reached                                                   |
| `max specialists reached for this orchestrator (N)` | `max_specialists` is reached                                                     |
| `agents can't run in helper panes`                  | an agent was started in a helper pane, or `open_input_pane` got an agent command |
| a skill outside the subtag                          | the error lists the skills that are allowed                                      |

### Security

By default the MCP server only listens on your own machine (`127.0.0.1`) and
needs no token, and the server's socket is readable only by you. To require a
token, set **one** of these:

```toml
[mcp]
listen     = "127.0.0.1:7777"
token      = "…"                         # the token itself, or
token_file = "~/.config/goatty/mcp.key"  # a file that holds it, or
token_env  = "GOATTY_MCP_TOKEN"          # an environment variable that holds it
```

With a token set, GoATTY refuses calls without it, and agents send it as a
header. Every terminal GoATTY starts has the token in `$GOATTY_MCP_TOKEN`, so
an agent's MCP settings can refer to it instead of holding a copy. For Claude
Code:

```sh
claude mcp add --scope user --transport http goatty http://127.0.0.1:7777/mcp \
  -H "Authorization: Bearer $(cat ~/.config/goatty/mcp.key)"
```

Listening on anything other than localhost (for agents on another machine)
requires a token.

---

## 12. Configuration

Everything lives in `~/.config/goatty/config.toml`. The file is optional:
every option has a default, so leave out anything you don't change.

The complete file, with every option at its default and a comment on what it
does, ships as [`docs/config.example.toml`](config.example.toml). Copy it to
start from every option, then change what you need:

```sh
mkdir -p ~/.config/goatty
cp docs/config.example.toml ~/.config/goatty/config.toml
```

Here it is:

```toml
# ~/.config/goatty/config.toml

shell          = ""               # what a new session runs; "" = your $SHELL
skills_chooser = "orchestrator"   # who picks a specialist's skills (§7):
                                  # "orchestrator" | "user"

[font]
family    = "FiraCode Nerd Font Mono"  # any installed font; a Nerd Font draws
                                       # the icons lsd and prompt themes use
size      = 11.0                  # in points; goatty_mod+= / - change it per session
ligatures = true                  # false: draw -> and != as separate characters
emoji     = "Noto Color Emoji"    # colour emoji font, used when the main font
                                  # has no glyph

[window]
padding          = 4              # pixels between the window edge and the text
scrollback_lines = 10000          # lines kept above the screen, per session
cursor_shape     = "block"        # "block" | "beam" | "underline"
                                  # (programs can change it while they run)
cursor_blink     = true
helper_split     = "auto"         # where a helper pane opens: "down", "right", or
                                  # "auto" (right in a wide window, else down)
max_helpers      = 1              # helper panes open at once per session; 0 = no
                                  # limit (more stack in the helper area)
swap_on_switch   = true           # switching to a session another window shows
                                  # swaps the two windows' sessions; false: both
                                  # windows show that session

[colors]
foreground = "#c5c8c6"
background = "#1d1f21"
cursor     = "#c5c8c6"
selection  = "#373b41"            # background of selected text
palette    = [                    # the 16 terminal colours, 0 to 15
  "#1d1f21", "#cc6666", "#b5bd68", "#f0c674", "#81a2be", "#b294bb", "#8abeb7", "#c5c8c6",
  "#666666", "#d54e53", "#b9ca4a", "#e7c547", "#7aa6da", "#c397d8", "#70c0b1", "#eaeaea",
]

[keys]
goatty_mod        = "ctrl+shift"  # the modifier in every default below, like kitty_mod
# A shortcut is "goatty_mod+<key>" or any combination such as "ctrl+alt+p";
# "" turns it off. Copy and paste are under [clipboard].
scroll_line_up    = "goatty_mod+up"
scroll_line_down  = "goatty_mod+down"
scroll_page_up    = "goatty_mod+page_up"
scroll_page_down  = "goatty_mod+page_down"
scroll_top        = "goatty_mod+home"
scroll_bottom     = "goatty_mod+end"
font_bigger       = "goatty_mod+equal"
font_smaller      = "goatty_mod+minus"
font_reset        = "goatty_mod+backspace"
open_helper_pane  = "goatty_mod+enter"
close_helper_pane = "goatty_mod+w"
next_pane         = "goatty_mod+]"
previous_pane     = "goatty_mod+["
session_picker    = "goatty_mod+s"
make_orchestrator = "goatty_mod+o"
help              = "goatty_mod+f1"
next_tab          = "goatty_mod+right" # specialists shown as tabs ([specialists] show)
previous_tab      = "goatty_mod+left"

[clipboard]
copy_on_select          = true            # copy when you release the mouse;
                                          # false: copy only with copy_key
copy_key                = "goatty_mod+c"
paste_key               = "goatty_mod+v"  # safe paste (§3); ctrl+v always goes
                                          # to the program
target                  = "clipboard"     # where copies go:
                                          # "clipboard" | "primary" | "both"
confirm_multiline_paste = false           # ask before pasting several lines into
                                          # a program without bracketed paste

[resume]
mode             = "manual"       # what plain `goatty` does:
                                  # "manual" (the picker) | "auto" (like --auto)
relaunch_editors = ["nvim", "vim", "hx", "nano"]   # relaunched after a reboot,
                                                   # besides agents (§10)
trust_folders    = true           # an agent brought back after a reboot ran in that
                                  # folder before: answer its "trust this folder?"

[notify]
on = ["blocked", "done"]          # agent states that send a desktop
                                  # notification; [] = none

[orchestration]
max_orchestrators = 0             # orchestrators at once, per user; 0 = no limit
max_specialists   = 0             # specialists per orchestrator; 0 = no limit

[specialists]
show  = "tabs"                    # how a specialist appears: "tabs" (tabs in the
                                  # orchestrator's window), "window" (its own, on the
                                  # orchestrator's workspace) or "hidden" (no window
                                  # until it needs you: then its window opens)
trust = "auto"                    # "auto": answer the agent's "trust this folder?"
                                  # for specialists; "ask": leave it to you

[skills]
sources = ["goatty"]              # skill folders agents may load from:
                                  # "goatty", "claude-global", "claude-project"

[transcripts]
max_size = "1MB"                  # per transcript file; past it, the oldest
                                  # entries are dropped

[transcripts.redact]
enabled   = true            # false: write everything as it is (not recommended)
env_names = ["*TOKEN*", "*SECRET*", "*KEY*", "*PASSWORD*", "*PASSWD*",
             "*CREDENTIAL*", "*AUTH*", "*COOKIE*"]   # env names whose values are secret
patterns  = []              # extra regular expressions to redact
allow     = []              # values never redacted (false positives)

[mcp]
listen = "127.0.0.1:7777"         # the MCP server's address; anything beyond
                                  # localhost requires a token
# No token by default. To require one, set exactly one of these:
# token      = "a-long-random-string"
# token_file = "~/.config/goatty/mcp.key"
# token_env  = "GOATTY_MCP_TOKEN"

# One table per agent. {id} is the agent's own session id.
[agents.claude]
command  = "claude"               # how the agent starts and is recognised
resume   = "claude --resume {id}" # relaunch after a reboot, when the id is known
continue = "claude --continue"    # relaunch when no id was saved

[agents.agy]
command  = "agy"
resume   = "agy --conversation {id}"
continue = "agy --continue"

[agents.pi]
command  = "pi"
resume   = "pi --session {id}"
continue = "pi --continue"

[agents.codex]
command  = "codex"
resume   = "codex resume {id}"
continue = "codex resume --last"

[agents.opencode]
command  = "opencode"
resume   = "opencode --session {id}"
continue = "opencode --continue"
```

Besides `config.toml`, the config folder holds:

```
~/.config/goatty/
├── config.toml
├── tags.yaml          # tags → subtags (§7)
├── skills.yaml        # skill → subtags (§7)
├── skills/            # your skills, one folder each, with SKILL.md
└── specialists/       # specialist profiles, one folder each, with SPECIALIST.md
```

---

## 13. Files and environment variables

| Path                                                       | What's there                                                                       |
| ---------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `~/.config/goatty/`                                        | configuration, skills and specialists (§12)                                        |
| `~/.local/state/goatty/sessions/<session>/session.json`    | a session's saved details: name, kind, folder, agent and its session id, workspace |
| `~/.local/state/goatty/sessions/<session>/transcript.log`  | the transcript (§9)                                                                |
| `~/.local/state/goatty/sessions/<session>/scrollback.snap` | the saved screen and scrollback, for resume after a reboot                         |
| `~/.local/state/goatty/sessions/<session>/subs/<sub>/`     | the same three files for each sub-session                                          |
| `~/.local/state/goatty/server.log`                         | the server's log                                                                   |
| `~/.local/state/goatty/window.log`                         | windows' log: why one closed, GPU errors it survived, crash traces                 |
| (permissions)                                              | the state folder is `0700` and its files `0600`: only you can read them            |
| `$XDG_RUNTIME_DIR/goatty/goatty.sock`                      | the socket windows use to talk to the server (only you can open it)                |

Every terminal GoATTY starts has these variables:

| Variable              | Value                                                    |
| --------------------- | -------------------------------------------------------- |
| `GOATTY_SESSION`      | the session (or sub-session) this terminal belongs to    |
| `GOATTY_PANE_ID`      | this terminal's pane                                     |
| `GOATTY_MCP_URL`      | the MCP server's address, `http://127.0.0.1:7777/mcp`    |
| `GOATTY_MCP_TOKEN`    | the MCP token, only when one is set (§11)                |
| `GOATTY_SESSION_NAME` | the session's name, for prompts and scripts              |
| `GOATTY_SOCKET`       | the server's socket, so `goatty report-state` reaches it |

---

## 14. Troubleshooting

**Ctrl+V doesn't paste.** That's on purpose: Ctrl+V belongs to the program.
Paste with Ctrl+Shift+V.

**Selecting text in vim or htop doesn't work.** Those programs use the mouse
themselves. Hold Shift while you drag.

**A new window opened a new session instead of my old one.** In auto mode,
sessions that are already open in another window are skipped. Run `goatty`
(the session menu) and choose the session marked `●` to show it in two windows.

**There's blank space around the text in one window.** A smaller window shows
the same session, and a session fits the smallest window that shows it. Close
that window, or switch it to another session with Ctrl+Shift+S, and the text
fills this one again.

**My agent was killed in a helper pane.** Helper panes are only for typing
input; start agents in a session.

**`max orchestrators reached` or `max specialists reached`.** You hit a limit
in `[orchestration]`. Raise it or set it to `0` for no limit.

**An agent's state stays `unknown`.** GoATTY couldn't read it: the agent may
not have its integration installed, or it runs under an interpreter GoATTY
didn't recognise.

**A window vanished, or reopened by itself.** Read
`~/.local/state/goatty/window.log`. With the Vulkan build, some drivers lose
the GPU device while a tiling window manager resizes windows very fast
(`vkQueueSubmit: error -4`); GoATTY then opens a new window on the same
session. If it happens often, use the OpenGL build (`make opengl`), which
doesn't go through Vulkan.

**The server misbehaves.** Read `~/.local/state/goatty/server.log`, or stop
it and run `goatty server` in a terminal to watch what it does.

---

## 15. Versions

| Version | Codename   | What you get                                                                                                    |
| ------- | ---------- | --------------------------------------------------------------------------------------------------------------- |
| v0.1    | Kid        | the GoATTY window: drawing, keys, resizing, selection, copy and paste                                           |
| v0.2    | Herd       | the server: closing a window detaches, `goatty attach`, several windows on one session                          |
| v0.3    | Homecoming | session names, the session menu, auto mode, `goatty new`/`ls`/`kill`, the status line, Hyprland titles and workspaces |
| v0.4    | Bleat      | the MCP server: sessions and terminals tools, the optional token                                                |
| v0.5    | Pasture    | helper panes and `open_input_pane`                                                                              |
| v0.6    | Scribe     | transcripts, `goatty log`, `read_transcript`, agent states, notifications                                       |
| v0.7    | Shepherd   | orchestrators, specialists (as tabs, windows or hidden), skills, tags and subtags, limits                      |
| v0.8    | Hibernate  | resume after a reboot                                                                                           |
| v1.0    | GOAT       | ligatures, colour emoji, images, windows that survive GPU errors, the full config, the man page                |

The details of every version, with its tasks, are in
[VISION.md](VISION.md#6-milestones-and-versions).
