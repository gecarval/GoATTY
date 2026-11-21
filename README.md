# GoaTTY

A terminal emulator for running and managing coding agents, written in Go. Its own screens are built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea).

> 🚧 Early stage: right now it only shows an "under construction" page.

## Requirements

- Go 1.27+

## Build and run

```sh
go build -o goatty ./cmd/goatty
./goatty
```

Or run it directly:

```sh
go run ./cmd/goatty
```

## Keys

| Key      | Action       |
| -------- | ------------ |
| `ctrl+c` | Quit         |
| `ctrl+l` | Clear screen |

## Project layout

```
.
├── cmd/goatty/
│   └── main.go     # program entry point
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
