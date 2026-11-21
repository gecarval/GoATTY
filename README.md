# GoaTTY

A terminal emulator for running and managing coding agents, written in Go. Its own screens are built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea).

> 🚧 Early stage: right now it only shows an "under construction" page.

## Requirements

- Go 1.27+ with cgo, and the Wayland, EGL and xkbcommon development files
  (present on Arch)
- `vulkan-headers` for the Vulkan build (`sudo pacman -S vulkan-headers`)

## Build and run

GoaTTY draws with the GPU through Gio, and each build uses one graphics
backend:

```sh
make vulkan   # Vulkan only        → bin/vulkan/goatty, bin/vulkan/gio-spike
make opengl   # OpenGL (EGL) only  → bin/opengl/goatty, bin/opengl/gio-spike
make          # both
make check    # the pre-PR gates from CONTRIBUTING.md
```

`gio-spike` is the window test from task 1.1: a grid of cells that logs your
key presses, with the renderer in its title. Try both:

```sh
bin/vulkan/gio-spike
bin/opengl/gio-spike
```

Or run GoaTTY directly: `go run ./cmd/goatty`.

## Keys

| Key      | Action       |
| -------- | ------------ |
| `ctrl+c` | Quit         |
| `ctrl+l` | Clear screen |

## Project layout

```
.
├── Makefile        # vulkan, opengl and check targets
├── cmd/goatty/
│   └── main.go     # program entry point
├── cmd/gio-spike/  # Gio window spike (task 1.1), one renderer per build
├── internal/ui/
│   └── simplepage.go # under-construction page (tea.Model)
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
