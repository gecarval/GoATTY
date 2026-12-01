# unit_test

Every GoATTY test lives here, one folder per package it tests, as an
external `<package>_test` package:

| Folder        | Tests                                                                  |
| ------------- | ---------------------------------------------------------------------- |
| `agents/`     | agent recognition, screen states and prompts                           |
| `cli/`        | the goatty commands, `--help`, and the window title's name cache       |
| `config/`     | config.toml and its defaults                                           |
| `emu/`        | the emulator adapter, kitty graphics and sixel                         |
| `grid/`       | the screen model and frame diffs                                       |
| `hypr/`       | hyprctl calls, including Lua-config dispatch                           |
| `mcpserver/`  | the MCP tools and who is calling                                       |
| `notify/`     | desktop notifications through notify-send                              |
| `packaging/`  | the install scripts behind `make install`, against fake tools          |
| `pane/`       | programs on a PTY, pictures, floods of output                          |
| `protocol/`   | client⇄server messages                                                 |
| `redact/`     | secret censoring                                                       |
| `server/`     | a real server on a temporary socket: windows, sessions, helpers, orchestration, transcripts, resume, helper-pane layout |
| `session/`    | session names and letters                                              |
| `shellinteg/` | zsh and bash really printing GoATTY's OSC 133 marks                    |
| `skills/`     | skills, tags and specialist profiles                                   |
| `transcript/` | transcripts                                                            |
| `ui/`         | the Bubble Tea screens                                                 |
| `window/`     | fonts, keys, selection, menus, dialogs, recovery, vsync, the desktop entry; `-tags headless` adds offscreen screenshots |

A test that needs something a package keeps unexported means that thing
gets exported. Everything is under `internal/`, so nothing outside the
module can import it.

```sh
make check                       # everything, as before a pull request
go test -tags nox11 ./unit_test/...  # just these
```
