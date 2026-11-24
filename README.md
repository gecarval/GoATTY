# GoaTTY

A terminal emulator for running and managing coding agents, written in Go:
a native Wayland window (Gio), a server that keeps every session alive, and
an MCP server agents use to drive it. Its own screens (picker, prompts) are
built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea).

- **Sessions that never die:** closing a window detaches; `goatty --auto`
  brings the last session back, and after a reboot sessions return with their
  scrollback, history, agents (resumed) and editors.
- **Agents drive terminals:** `read_pane`, `send_text`, `open_input_pane`
  (you type the sudo password, the agent never sees it), transcripts with
  secrets censored.
- **Orchestrators and specialists:** an orchestrator agent starts specialists
  in their own windows on its workspace, each with skills from its subtag.
- **A real terminal:** colours, wide characters, ligatures, kitty graphics and
  sixel images, mouse, safe paste, the kitty keyboard protocol.

The [user guide](docs/DOCUMENTATION.md) covers everything; `man goatty` the
essentials.

## Requirements

- Go 1.27+ with cgo, and the Wayland, EGL and xkbcommon development files
  (present on Arch)
- `vulkan-headers` for the Vulkan build (`sudo pacman -S vulkan-headers`)

## Build and run

GoaTTY draws with the GPU through Gio, and each build uses one graphics
backend:

```sh
make vulkan   # Vulkan only        → bin/vulkan/goatty
make opengl   # OpenGL (EGL) only  → bin/opengl/goatty
make          # both
make check    # the pre-PR gates from CONTRIBUTING.md
```

Run it with `bin/vulkan/goatty` or `bin/opengl/goatty` (or `go run
./cmd/goatty`): the first one starts the server and opens a new session.
Install it with `make install` (the OpenGL build, into `~/.local/bin`, with
the man page), or `make install RENDERER=vulkan` / `make install-vulkan` for
the Vulkan build; `PREFIX=/usr/local` installs system-wide (with sudo), and
`make uninstall` removes it. `packaging/goatty.service` is an optional
systemd user unit.

Every setting, with its default and what it does, is in
[`docs/config.example.toml`](docs/config.example.toml); copy it to
`~/.config/goatty/config.toml` and change what you need.

Releases are built with GoReleaser (`.goreleaser.yaml`), and
`packaging/aur/PKGBUILD` is the `goatty-bin` AUR package.

## Hyprland

Windows have the class `goatty` and titles like `goatty: api-work` (a
specialist's: `goatty: api-work › A3 · go-tester`), so binds and rules can
find them. In `hyprland.conf`:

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

The first `goatty` starts the server in the background (log:
`~/.local/state/goatty/server.log`). Closing a window only detaches: the
session keeps running, and `goatty ls` lists it.

## Keys

| Key                      | Action             |
| ------------------------ | ------------------ |
| `ctrl+shift+c`           | Copy the selection |
| `ctrl+shift+v`           | Paste              |
| `ctrl+shift+up` / `down` | Scroll             |
| `ctrl+shift+=` / `-`     | Font size          |

The full list is in the [user guide](docs/DOCUMENTATION.md#keys).

## Project layout

```
.
├── Makefile        # vulkan, opengl and check targets
├── cmd/goatty/        # program entry point
├── internal/config/  # config.toml
├── internal/grid/    # screen model and frames (what a window draws)
├── internal/input/   # key, mouse and paste events
├── internal/emu/     # terminal emulator adapter (tuios.dev/vt)
├── internal/pane/    # a program on a PTY; GoaTTY's own screens in-process
├── internal/window/  # the Gio window: drawing, input, selection, clipboard
├── internal/ui/      # GoaTTY's screens as Bubble Tea programs
├── internal/protocol/ # client⇄server messages
├── internal/server/  # the daemon: sessions, helper panes, transcripts, resume
├── internal/client/  # the window's side of the server
├── internal/mcpserver/ # MCP tools for agents
├── internal/session/ # names, letters, auto-mode choice
├── internal/transcript/ # <entry> transcripts
├── internal/redact/  # secret censoring
├── internal/shellinteg/ # OSC 133 marks for zsh and bash
├── internal/agents/  # agent detection and logs
├── internal/skills/  # skills, tags, specialists
├── internal/hypr/    # Hyprland
├── internal/notify/  # desktop notifications
├── packaging/        # systemd unit, AUR PKGBUILD
├── CONTRIBUTING.md # how to contribute
└── docs/
    ├── CHARM_API_GUIDE.md # the Charm APIs GoaTTY uses, with recipes
    ├── SERVER_API_GUIDE.md # PTY, emulator, MCP, socket, config, Hyprland APIs
    ├── VISION.md          # vision, milestones and tasks
    └── LEARNING.md        # Bubble Tea, Bubbles and Lip Gloss resources
```

## Docs

- [User guide](docs/DOCUMENTATION.md): how to use GoaTTY: windows, keys, the CLI, agents, orchestrators, MCP tools and configuration
- [Vision and roadmap](docs/VISION.md): where GoaTTY is going, versions, milestones and tasks
- [Charm API guide](docs/CHARM_API_GUIDE.md): the Bubble Tea, Bubbles, Lip Gloss and Glamour APIs GoaTTY uses (client)
- [Server API guide](docs/SERVER_API_GUIDE.md): PTY, terminal emulator, MCP, socket, config, skills, Hyprland and notifications (server)
- [Learning resources](docs/LEARNING.md)

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md) for the workflow, commit format and the pre-PR checklist.
