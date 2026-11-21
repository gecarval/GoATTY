# GoaTTY

A terminal emulator for running and managing coding agents, written in Go. Its own screens are built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea).

> 🚧 Early stage: see the [roadmap](docs/VISION.md#7-tasks) for what works.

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
./cmd/goatty`). It opens a window running your shell.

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
