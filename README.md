<h1 align="center">GoATTY</h1>

<p align="center">
  <b>Go Agents TTY</b>
  <br />
  A native Wayland terminal emulator for coding agents, written in Go.
  <br />
  Sessions that never die · agents that work together · everything written down.
  <br /><br />
  <a href="#about">About</a>
  ·
  <a href="#install">Install</a>
  ·
  <a href="#getting-started">Getting started</a>
  ·
  <a href="docs/DOCUMENTATION.md">Documentation</a>
  ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

<p align="center">
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white">
  <img alt="Wayland" src="https://img.shields.io/badge/Wayland-native-FFBC00?logo=wayland&logoColor=black">
  <img alt="Hyprland" src="https://img.shields.io/badge/Hyprland-ready-58E1FF?logo=hyprland&logoColor=black">
  <img alt="MCP" src="https://img.shields.io/badge/MCP-server-8A2BE2">
  <a href="LICENSE"><img alt="MIT License" src="https://img.shields.io/badge/license-MIT-green"></a>
</p>

<p align="center">
  <img src="docs/images/terminal.png" width="100%" alt="A GoATTY window: an orchestrator and two specialists as tabs, goatty ls, ligatures, emoji and box drawing">
</p>

## About

GoATTY, short for **Go Agents TTY**, is a terminal emulator, like kitty or ghostty, built for running coding
agents: Claude Code, Codex, AGY, Pi and OpenCode. It draws its own window on
Wayland, is made to live in Hyprland's tiles, and keeps every terminal in a
background server, so a window is just a view.

- **Nothing dies when you close a window.** The server owns every shell and
  agent. Close the window, open another, and you're back mid-task. After a
  reboot, sessions return with their coloured scrollback and history, agents
  resume their conversations, and editors reopen their files.
- **Agents work together.** An orchestrator agent starts specialist agents,
  each in its own terminal with only the skills of its team, shown as tabs
  that turn green when done and red when they need you.
- **Agents drive terminals, safely.** Through MCP, an agent reads another
  session's screen, types into it, or opens a helper pane where *you* type the
  `sudo` password, which it never sees.
- **Everything is written down.** Every terminal keeps a transcript of what
  was run and what came back, with secrets censored before anything reaches
  the disk.
- **A real terminal.** Ligatures, colour emoji, Nerd Font icons, seamless box
  drawing, kitty graphics and sixel images, the kitty keyboard protocol, safe
  paste, and no prefix key: every shortcut is Ctrl+Shift, like kitty.

<table>
  <tr>
    <td><img src="docs/images/session-menu.png" alt="The session menu over a terminal"></td>
    <td><img src="docs/images/orchestrator-dialog.png" alt="The orchestrator dialog"></td>
  </tr>
  <tr>
    <td align="center">Ctrl+Shift+S: switch sessions, live</td>
    <td align="center">An agent starts: make it an orchestrator?</td>
  </tr>
</table>

## Install

`make` and `make install` install what they need first: Go with cgo, the
Wayland, EGL and xkbcommon development files (the Vulkan build:
`vulkan-headers`), and the clipboard, notification and font tools GoATTY
uses. They check before installing, so on a machine that has everything
they ask for nothing; otherwise they install the missing packages with
pacman, apt, dnf or zypper, through `sudo`. Builds leave X11 out, and
`make install` goes to `~/.local`.

```sh
git clone git@github.com:gecarval/GoATTY.git
cd GoATTY
make install            # the OpenGL build, into ~/.local/bin, with the man page, desktop entry, icon, default config, fonts and MCP
```

| Command                                              | What it does                                                                                        |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| `make install`                                       | build and install the OpenGL build, the default fonts if missing, and the MCP server in Claude Code |
| `make install RENDERER=vulkan` (or `install-vulkan`) | the Vulkan build instead                                                                            |
| `make install NOMCP=1`                               | without adding GoATTY's MCP server to Claude Code                                                   |
| `make install NOFONTS=1`                             | without downloading the default fonts                                                               |
| `make install NODEPS=1`                              | without installing missing packages                                                                 |
| `sudo make install PREFIX=/usr/local`                | system-wide                                                                                         |
| `make uninstall`                                     | remove it (with the same `PREFIX`)                                                                  |
| `make` (or `make opengl`) / `make vulkan`            | only build, into `bin/opengl/` (the default) or `bin/vulkan/`                                       |

> [!TIP]
> Not sure which build? Take OpenGL. Some Vulkan drivers lose the GPU while a
> tiling compositor resizes windows very fast; GoATTY survives it by reopening
> the window, but OpenGL avoids it altogether.

## Getting started

```sh
goatty            # the session menu: resume one, or start a new one
goatty --auto     # the last session no window shows, or a new one
goatty new api    # a new session called "api"
goatty ls         # every session, as a tree
goatty log api    # its transcript
```

Type `claude` (or `codex`, `agy`, `pi`, `opencode`) in any session and GoATTY
asks whether to make it an orchestrator. Connect your agent to GoATTY's MCP
server once:

```sh
claude mcp add --scope user --transport http goatty http://127.0.0.1:7777/mcp
```

Every option, with its default and what it does, is in
[`docs/config.example.toml`](docs/config.example.toml): copy it to
`~/.config/goatty/config.toml` and change what you need.

### Hyprland

Windows have the class `goatty` and titles like `goatty: api`, so binds and
rules can find them:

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

Specialists that open their own windows land on their orchestrator's
workspace without stealing your focus.

### Keys

| Key                         | Action                         |
| --------------------------- | ------------------------------ |
| Ctrl+Shift+C / V            | copy / paste (safely)          |
| Ctrl+Shift+S                | switch session                 |
| Ctrl+Shift+Enter / W        | open / close a helper pane     |
| Ctrl+Shift+Left / Right     | previous / next tab            |
| Ctrl+Shift+O                | make this agent an orchestrator |
| Ctrl+Shift+F1               | every shortcut                 |

Ctrl+C and Ctrl+V always belong to the program.

## Documentation

| Document                                          | What's in it                                                               |
| ------------------------------------------------- | -------------------------------------------------------------------------- |
| [User guide](docs/DOCUMENTATION.md)               | windows, keys, the CLI, agents, orchestrators, MCP tools, every option     |
| [Vision and roadmap](docs/VISION.md)              | the design, its rules, versions and tasks                                  |
| [Server API guide](docs/SERVER_API_GUIDE.md)      | PTY, emulator, MCP, socket, config, skills, Hyprland, notifications        |
| [Window API guide](docs/WINDOW_API_GUIDE.md)       | the Gio window: drawing, text, input, clipboard, overlays, GPU recovery    |
| [Building from zero](docs/LEARNING.md)            | what to learn, the build route step by step, testing, traps                |
| `man goatty`                                      | the essentials, offline                                                    |

## Roadmap and status

GoATTY is built in versions, each ending with a real-world gate:

|  Version   | Step                                                                  | Status |
| :--------: | --------------------------------------------------------------------- | :----: |
| v0.1 Kid        | a native terminal window: drawing, keys, selection, copy and paste    |   ✅   |
| v0.2 Herd       | the server: closing a window detaches, several windows per session    |   ✅   |
| v0.3 Homecoming | names, the session menu, auto mode, Hyprland workspaces               |   ✅   |
| v0.4 Bleat      | the MCP server                                                        |   ✅   |
| v0.5 Pasture    | helper panes for passwords and prompts                                |   ✅   |
| v0.6 Scribe     | transcripts, agent states, notifications                              |   ✅   |
| v0.7 Shepherd   | orchestrators, specialists, skills                                    |   ✅   |
| v0.8 Hibernate  | resume after a reboot                                                 |   ✅   |
| v1.0 GOAT       | fonts and images, the full config, CI                                 |   ✅   |

Details, tasks and gates are in [VISION.md](docs/VISION.md#6-milestones-and-versions).

## Contributing and developing

Ideas, bugs and pull requests are welcome: read
[CONTRIBUTING.md](CONTRIBUTING.md) for the workflow, the commit format and the
checklist. Before every commit:

```sh
make check   # build, vet both renderers, gofmt, go test -race, go mod tidy
```

<details>
<summary>Project layout</summary>

```
cmd/goatty/            main: calls internal/cli
internal/cli/          the CLI, and the controller wiring a window to the server
internal/server/       the daemon: sessions, helpers, orchestration, states, resume
internal/window/       the Gio window: drawing, fonts, input, overlays, tabs
internal/client/       the window's side of the socket
internal/protocol/     client⇄server messages
internal/grid/         the screen model and frame diffs
internal/emu/          the terminal emulator adapter (tuios.dev/vt)
internal/pane/         a program on a PTY
internal/mcpserver/    MCP tools for agents
internal/agents/       agent detection, screen states, prompts
internal/skills/       skills, tags, specialist profiles
internal/transcript/   transcripts
internal/redact/       secret censoring
internal/shellinteg/   OSC 133 marks for zsh and bash
internal/session/      names and letters
internal/hypr/         Hyprland
internal/notify/       desktop notifications
internal/config/       config.toml
internal/input/        key, mouse and paste events
internal/ui/           in-process Bubble Tea screens
packaging/             systemd user unit, install scripts
unit_test/             every test, one folder per package
docs/                  the guides, the example config, the man page
```

</details>

## Acknowledgments

GoATTY stands on [Gio](https://gioui.org) for its window,
[`tuios.dev/vt`](https://github.com/Gaurav-Gosain/tuios) for terminal
emulation, [creack/pty](https://github.com/creack/pty), the
[MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk),
[gitleaks](https://github.com/gitleaks/gitleaks) and
[Charm](https://charm.sh)'s libraries. Its keys and graphics follow
[kitty](https://sw.kovidgoyal.net/kitty/)'s protocols, its dialogs tip their
hat to [btop](https://github.com/aristocratic/btop), and its idea of a
terminal owes much to [ghostty](https://ghostty.org) and
[tmux](https://github.com/tmux/tmux).

## License

GoATTY is released under the [MIT License](LICENSE). Taking part in the project
means following the [Code of Conduct](CODE_OF_CONDUCT.md).

---

<p align="center">🐐 Made on Arch, for Hyprland.</p>
