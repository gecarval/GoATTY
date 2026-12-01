# GoaTTY: the server-side APIs

Everything behind the socket: real terminals, terminal emulation, the event
loop, the client/server protocol, MCP, config and skill files, persistence,
agent states, Hyprland, notifications and secret redaction. The window side
(Gio, drawing, input, overlays) is in [WINDOW_API_GUIDE.md](WINDOW_API_GUIDE.md);
the order to build things in is in [LEARNING.md](LEARNING.md); the design is
[VISION.md](VISION.md).

Each section names the package that owns the code and the VISION tasks it
serves. Snippets marked ✅ were compiled and run against these versions:

| Package                                  | Version | Used for                                               |
| ---------------------------------------- | ------- | ------------------------------------------------------ |
| `github.com/creack/pty`                  | v1.1.24 | real shells on a PTY                                   |
| `tuios.dev/vt`                           | v0.3.3  | the emulator: cells, scrollback, OSC 133, images, keys |
| `github.com/charmbracelet/ultraviolet`   | 2026-10 | the key and mouse types (`uv.Key`) windows send        |
| `golang.org/x/sys/unix`                  | v0.47.0 | the foreground process of a terminal                   |
| `net`, `encoding/json` (stdlib)          | Go 1.27 | the client⇄server socket                               |
| `github.com/modelcontextprotocol/go-sdk` | v1.8.0  | the MCP server                                         |
| `github.com/BurntSushi/toml`             | v1.6.0  | `config.toml`                                          |
| `go.yaml.in/yaml/v3`                     | v3.0.6  | `tags.yaml`, `skills.yaml`, frontmatter                |
| `github.com/fsnotify/fsnotify`           | v1.9.0  | skill hot reload                                       |
| `github.com/zricethezav/gitleaks/v8`     | v8.30.1 | secret detection                                       |
| `hyprctl` (Hyprland v0.57.2)             | CLI     | workspaces, silent windows                             |
| `notify-send` (libnotify v0.8.9)         | CLI     | desktop notifications                                  |

---

## 0. The shape of a terminal

Every session, sub-session and helper pane is the same machine
(`internal/pane`):

```
 program (zsh, claude, nvim…)
   ▲ keys, paste, mouse       │ output bytes
   │                          ▼
 ┌──────────── PTY (creack/pty) ─────────────┐
 │ ptmx *os.File: Write = input, Read = output│
 └────────────────────────────────────────────┘
   ▲ replies (cursor position, DA…)  │ output bytes
   │                                 ▼
 ┌──────── emulator (internal/emu over tuios.dev/vt) ───────┐
 │ cells, cursor, modes, scrollback, OSC 133, images         │
 └───────────────────────────────────────────────────────────┘
                              │ grid.Screen (GoaTTY's own model)
                              ▼
     server: frames to windows · transcripts · read_pane · snapshots
```

One goroutine reads the PTY into the emulator, another copies the emulator's
replies back into the PTY. Everything else reads the emulator under the same
mutex.

---

## 1. `creack/pty`: real terminals (tasks 1.2, 1.7)

| API                                    | What it does                                                        |
| -------------------------------------- | ------------------------------------------------------------------- |
| `pty.StartWithSize(cmd, &pty.Winsize{})` | starts `cmd` on a new PTY; returns the master side (`ptmx`)        |
| `pty.Setsize(ptmx, &pty.Winsize{})`    | resize; the program gets `SIGWINCH`                                 |
| `ptmx.Write` / `ptmx.Read`             | input / output                                                      |

`StartWithSize` makes the child a session leader with the PTY as its
controlling terminal, so Ctrl+C, job control and `TIOCGPGRP` (§4) work.

✅ A shell with GoaTTY's environment:

```go
cmd := exec.Command(shell)
cmd.Dir = cwd
cmd.Env = append(os.Environ(),
    "TERM=xterm-256color",
    "GOATTY_SESSION="+sessionID,
    "GOATTY_PANE_ID="+paneID,
    "GOATTY_MCP_URL=http://127.0.0.1:7777/mcp",
    "GOATTY_SOCKET="+socketPath,
)
ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
```

**Resize the PTY and the emulator together**, always with the terminal's own
size (not the window's):

```go
pty.Setsize(ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
term.Resize(cols, rows)
```

**Exit:** a goroutine waits for the process and posts to the event loop
(`go func() { err := cmd.Wait(); s.post(func() { s.paneExited(p, err) }) }()`).

**Stopping a process group** (helper panes, shutdown): `syscall.Kill(-pgid,
syscall.SIGHUP)`, then `SIGKILL` after a grace period.

---

## 2. `tuios.dev/vt`: the terminal emulator (tasks 1.3, 1.6, 6.2, R.7)

The emulator of TUIOS, pure Go. GoaTTY uses it only inside `internal/emu`
(§3), so nothing else imports it.

### 2.1 Creating and feeding it

| API                                    | What it does                                     |
| -------------------------------------- | ------------------------------------------------ |
| `vt.NewWithScrollback(w, h, maxLines)` | a new emulator                                   |
| `t.Write(p)`                           | feed it what the program printed                 |
| `t.Read(p)`                            | its replies to the program; blocks until one     |
| `t.Resize(w, h)`                       | new size (reflows the scrollback)                |
| `t.Close()`                            | stop; a blocked `Read` returns `io.EOF`          |

✅ The two goroutines:

```go
term := vt.NewWithScrollback(cols, rows, 10000)
go io.Copy(ptmx, term) // replies back to the program, or programs hang on start

go func() {
    buf := make([]byte, 32*1024)
    for {
        n, err := ptmx.Read(buf)
        if n > 0 {
            mu.Lock()
            term.Write(buf[:n])
            mu.Unlock()
            notify() // wake the frame writers; never redraw per write
        }
        if err != nil {
            return
        }
    }
}()
```

### 2.2 Reading the screen

| API                                                    | Returns                                                       |
| ------------------------------------------------------ | ------------------------------------------------------------- |
| `t.CellAt(x, y)`                                       | one cell: content, colours, attributes, width                 |
| `t.Width()`, `t.Height()`                              | the size                                                      |
| `t.CursorPosition()`, `t.IsCursorHidden()`, `t.CursorStyle()` | the cursor                                            |
| `t.ScrollbackLen()`, `t.ScrollbackLine(i)`             | the scrollback, line by line, styled                          |
| `t.RowSoftWrapped(y)`, `t.ScrollbackSoftWrapped(i)`    | does this row continue on the next (copy joins them)          |
| `t.IsAltScreen()`                                      | a full-screen program runs (its rows never enter scrollback)  |
| `t.HasMouseMode()`                                     | the program wants the mouse (selection needs Shift)           |
| `t.String()`, `t.TailText(n)`                          | plain text: tests, `read_pane`, state detection               |

`String()` trims trailing spaces, so a `$ ` prompt reads as `$`.

### 2.3 Keys, mouse and paste

| API                                                                     | What it does                                                                            |
| ----------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| `vt.EncodePaneKey(vt.KeyPressEvent(k), t.KittyKeyboardFlags(), t.ModifyOtherKeys())` | bytes for a key when the program enabled the kitty protocol or modifyOtherKeys; `""` otherwise |
| `t.ApplicationCursorKeys()`                                             | arrows as `ESC O A` instead of `ESC [ A`                                                 |
| `t.EncodeMouseEvent(m)`                                                 | bytes for a mouse event in the program's mouse mode                                      |
| `t.BracketedPasteEnabled()`                                             | wrap pastes in `ESC[200~ … ESC[201~`                                                     |
| `vt.SanitizePaste(text)`                                                | removes control characters (tabs and newlines stay)                                      |

✅ **The legacy encoder is yours to write.** `input.Key` is ultraviolet's
`uv.Key` (`Code`, `Text`, `Mod`), the same type `vt.KeyPressEvent` takes. Try
the modern encoder first:

```go
func encodeKey(t vt.Terminal, k input.Key) string {
    if s := vt.EncodePaneKey(vt.KeyPressEvent(k), t.KittyKeyboardFlags(), t.ModifyOtherKeys()); s != "" {
        return s
    }
    arrow := func(c byte) string {
        if t.ApplicationCursorKeys() {
            return "\x1bO" + string(c)
        }
        return "\x1b[" + string(c)
    }
    var s string
    switch k.Code {
    case uv.KeyEnter:
        s = "\r"
    case uv.KeyTab:
        s = "\t"
    case uv.KeyBackspace:
        s = "\x7f"
    case uv.KeyEscape:
        s = "\x1b"
    case uv.KeyUp:
        s = arrow('A')
    case uv.KeyDown:
        s = arrow('B')
    case uv.KeyRight:
        s = arrow('C')
    case uv.KeyLeft:
        s = arrow('D')
    default:
        if k.Mod.Contains(input.ModCtrl) && k.Code >= 'a' && k.Code <= 'z' {
            s = string(rune(k.Code - 'a' + 1)) // ctrl+a → 0x01
        } else {
            s = k.Text
        }
    }
    if k.Mod.Contains(input.ModAlt) && s != "" {
        s = "\x1b" + s
    }
    return s
}
```

Also needed: Home/End, PgUp/PgDn, Insert/Delete, F1–F12 (with modifiers as
`ESC [ 1 ; <mod> X`), and Shift+Tab (`ESC [ Z`).

**Safe paste** (Ctrl+Shift+V and MCP `send_text`):

```go
text = vt.SanitizePaste(text)
if t.BracketedPasteEnabled() {
    text = "\x1b[200~" + text + "\x1b[201~"
}
ptmx.Write([]byte(text))
if submit {
    time.Sleep(50 * time.Millisecond) // let the app take the paste first
    ptmx.Write([]byte("\r"))
}
```

### 2.4 Callbacks and OSC 133 marks

```go
t.SetCallbacks(vt.Callbacks{
    Title:            func(s string) { … }, // window title
    WorkingDirectory: func(dir string) { … }, // OSC 7: the session's cwd for resume
    Bell:             func() { … },
    AltScreen:        func(on bool) { … },
})
```

Callbacks run on the PTY reader goroutine, inside `Write`: only record or
post from them, never touch sessions.

Shells with semantic-prompt integration print OSC 133 marks: `A` prompt,
`B` command start, `C` output start, `D;<exit>` finished. The emulator
records them as `vt.SemanticMarker{Type, AbsLine, ExitCode, CapturedText}`.
✅ For `ls -la` (exit 0): `C` carries `"ls -la"`, `D` carries exit `0`. A
transcript entry is the `C` text as prompt, the lines from `C` to `D` as
result, and `D`'s exit code. GoaTTY makes its shells print the marks
(`internal/shellinteg`): a zsh `ZDOTDIR` or a bash `--rcfile` that sources the
user's own config, then adds the `precmd`/`preexec` hooks.

### 2.5 Images

`tuios.dev/vt` parses the kitty graphics protocol and sixel, and marks the
cells a picture covers. GoaTTY keeps the pixels itself:

- `t.SetKittyPassthroughFunc(fn)` hands GoaTTY each `vt.KittyCommand`
  (transmit, place, delete, query; chunked uploads; PNG, RGB, RGBA, zlib;
  `vt.KittyInTempDir` for file transfers). Answer queries with
  `vt.BuildKittyResponse` and `t.WriteResponse`.
- `t.SetSixelPassthroughFunc(fn)` hands over sixel data; `vt.DecodeSixel`
  turns it into an image; `vt.SixelCells` says how many cells it covers.
- `t.PlaceImageMarkers(...)` writes marker cells, `vt.IsSixelMarker` and
  `vt.ParseSixelMarker` read them back, `t.EraseImageMarkers` removes them.
  **Ids must stay at or below `vt.SixelMaxID`**, so GoaTTY maps the program's
  image ids to its own small ones.
- `t.SetCellSize(w, h)` tells it a cell's pixel size, which the window
  reports (`CellSizer`).

The window asks the server for a picture by id (`image` request) and draws it
under the cells that carry its marker, so it scrolls with the text.

---

## 3. GoaTTY's own model: `internal/emu` and `internal/grid` (design rule 2)

Nothing above `internal/emu` imports `tuios.dev/vt`:

```go
type Emulator interface {
    Write(p []byte) (int, error)
    Responses() io.Reader        // replies for the PTY
    Resize(cols, rows int)
    Size() (cols, rows int)
    Screen(scroll int) *grid.Screen // the picture, scrolled back `scroll` lines
    HistoryLen() int
    Text(a, b input.Pos) string  // selection copy: trims, joins soft wraps
    TailText(n int) []string
    String() string
    EncodeKey(k input.Key) string
    EncodeMouse(m input.Mouse) string
    Paste(text string) []byte
    Modes() grid.Modes
    SetCellSize(w, h int)
    Picture(id uint32) *Picture
    SetCallbacks(cb Callbacks)
    Close() error
}
```

`grid.Screen` is what windows draw: `Cols`, `Rows`, `Cells` (text, colours,
underline colour, attributes, `Wide`/`Cont` halves, image marker), `Wrapped`
rows, `Cursor`, `Modes` (mouse, alt screen, bracketed paste), `Title`,
`Scroll`. `grid.Diff(old, cur)` returns a `grid.Frame`: everything when the
size changed or there is no old screen, else spans of changed cells plus the
cursor and modes. The window applies frames to its own copy.

---

## 4. `golang.org/x/sys/unix`: the foreground process (tasks 6.5, 8.5)

✅ With `sleep 3` running in the shell this printed `sleep`:

```go
pgid, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPGRP)
comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pgid))
name := strings.TrimSpace(string(comm)) // "claude", "nvim", "zsh"…
args, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pgid)) // NUL-separated
cwd, _ := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pgid))
```

- `comm` is at most 15 characters; `cmdline` is what resume saves to relaunch
  an editor.
- The shell itself in the foreground means nothing runs.
- Agents under an interpreter (`node …/bin/pi`) are found in `cmdline`, only
  after the integration and `comm` (VISION §3.8).

---

## 5. The event loop (design rule 1; `internal/server`)

One goroutine owns every session. Everything else sends it functions:

```go
type Server struct {
    loop chan func()
    quit chan struct{}
    …
}

func (s *Server) run() {
    for {
        select {
        case fn := <-s.loop:
            fn()
        case <-tick.C: // 1 s: poll foreground processes and screen states
            s.poll()
        case <-snaps.C: // periodic scrollback snapshots
            s.snapshotAll()
        case <-s.quit:
            return
        }
    }
}

// post runs fn on the loop later (PTY readers, callbacks).
func (s *Server) post(fn func()) {
    select {
    case s.loop <- fn:
    case <-s.quit:
    }
}

// Call runs fn on the loop and waits, with the caller's deadline (MCP, socket).
func (s *Server) Call(ctx context.Context, fn func()) error {
    done := make(chan struct{})
    select {
    case s.loop <- func() { fn(); close(done) }:
    case <-s.quit:
        return errShuttingDown
    case <-ctx.Done():
        return ctx.Err()
    }
    select {
    case <-done:
        return nil
    case <-s.quit:
        return errShuttingDown
    case <-ctx.Done():
        return fmt.Errorf("the server is busy: %w", ctx.Err())
    }
}
```

✅ Ran under `go test -race` with MCP handlers and socket clients hammering it.
Code on the loop must never block on I/O; long work (waiting for an agent to
be ready, writing snapshots) runs in a goroutine that posts its result back.

---

## 6. The socket protocol (stdlib; `internal/protocol`, tasks 2.1–2.6)

Newline-delimited JSON over a Unix socket at
`$XDG_RUNTIME_DIR/goatty/goatty.sock` (directory `0700`, socket `0600`).

```go
type Msg struct {
    Type    string          `json:"type"`
    ID      int             `json:"id,omitempty"`      // matches a reply to its request
    Payload json.RawMessage `json:"payload,omitempty"`
}
```

| From window            | Meaning                                                    |
| ---------------------- | ---------------------------------------------------------- |
| `hello`                | first message, with `proto` (old clients fail clearly)     |
| `list_sessions`        | the session tree                                           |
| `create_session`       | a new shell, optionally named                              |
| `attach`, `detach`     | show a session (`swap: true` to trade with another window) |
| `input`                | keys, paste, mouse                                         |
| `resize`, `scroll`     | the window's size in cells; the scroll position            |
| `select_text`          | the text between two positions, for copying                |
| `font_size`            | the session's font size                                    |
| `kill_session`         | end a session                                              |
| `action`               | a shortcut the server handles (helpers, orchestrator, …)   |
| `image`                | a picture's pixels by id                                   |
| `report_state`         | from `goatty report-state` (agent hooks)                   |

| From server     | Meaning                                                                   |
| --------------- | ------------------------------------------------------------------------- |
| `reply`         | the answer to a request (`ID`), or an error                               |
| `frame`         | a `grid.Frame`, the session's font size and its `SessionInfo`            |
| `session_event` | `ended`, `message` (status line), `ask` (a dialog), `choose_skills`, …  |

Rules that matter:

- `json.Encoder.Encode` writes one value and `\n`; `Decoder.Decode` reads one,
  so the stream needs no framing. **One writer goroutine per connection.**
- **Frames are rate-limited** to 60 a second per window and diffed against
  what that window last got. A `kick` channel (capacity 1) wakes the writer.
- **Versioned info:** session info changes bump a counter; the writer clears
  its "dirty" flag only if the counter didn't move while the frame went out,
  so a change during a send is never lost.
- **The size a session gets** is the smallest of its windows' sizes.

✅ Server and client exchanging messages:

```go
os.Remove(path) // a stale socket blocks Listen; check no server answers first
ln, err := net.Listen("unix", path)
os.Chmod(path, 0o600)
for {
    c, err := ln.Accept()
    if err != nil {
        return err
    }
    go s.serveConn(c)
}
```

**Starting the server from a window** (task 2.4): when `Dial` fails, run
`goatty server` in its own session so closing the window can't SIGHUP it:

```go
cmd := exec.Command(os.Args[0], "server")
cmd.Stdout, cmd.Stderr = logf, logf // ~/.local/state/goatty/server.log
cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
cmd.Start()
cmd.Process.Release()
// then retry Dial for about 2 s
```

**Shutdown** (R.2): `signal.NotifyContext(ctx, syscall.SIGTERM,
syscall.SIGINT)`; then snapshot every session, SIGHUP every process group,
close the PTYs, `http.Server.Shutdown`, remove the socket.

---

## 7. MCP Go SDK (`internal/mcpserver`, tasks 4.x, 5.2, 7.x)

| API                                                                                   | What it does                                       |
| ------------------------------------------------------------------------------------- | -------------------------------------------------- |
| `mcp.NewServer(&mcp.Implementation{Name, Version}, &mcp.ServerOptions{Instructions})` | the server; `Instructions` reach every client      |
| `mcp.AddTool(srv, &mcp.Tool{Name, Description}, handler)`                             | a typed tool: the input schema comes from the struct |
| `mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)`   | the HTTP handler                                   |
| `srv.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: "skill://{name}"}, h)`    | skills as resources                                |

Returning a Go `error` from a handler gives the agent a tool error
(`IsError: true`) it can read and recover from, not a protocol failure. That
is how `specialists cannot spawn agents` reaches a specialist.

✅ A tool, served and called by a real client:

```go
type readPaneIn struct {
    Session string `json:"session" jsonschema:"session name or id"`
    Lines   int    `json:"lines,omitempty" jsonschema:"how many lines, default 50"`
    Caller  string `json:"caller,omitempty" jsonschema:"your $GOATTY_SESSION"`
}
type readPaneOut struct {
    Text string `json:"text"`
}

mcp.AddTool(srv, &mcp.Tool{Name: "read_pane", Description: "Last lines of a session's screen."},
    func(ctx context.Context, req *mcp.CallToolRequest, in readPaneIn) (*mcp.CallToolResult, readPaneOut, error) {
        caller := in.Caller
        if req.Extra != nil && req.Extra.Header.Get("X-GoaTTY-Session") != "" {
            caller = req.Extra.Header.Get("X-GoaTTY-Session")
        }
        var text string
        err := s.Call(ctx, func() { text, err = s.readPane(caller, in.Session, in.Lines) })
        return nil, readPaneOut{Text: text}, err
    })
```

**The token:** wrap the handler in middleware that compares
`Authorization: Bearer <token>` with `subtle.ConstantTimeCompare`.

**Long tools** (`open_input_pane` waits for a person): start the work through
`Call`, then wait on a channel outside the loop, with `ctx.Done()`.

**Testing:** `mcp.NewClient(…).Connect(ctx, &mcp.StreamableClientTransport{
Endpoint: url}, nil)`, then `session.CallTool`. Serve on `127.0.0.1:0` in
tests. By hand: `npx @modelcontextprotocol/inspector`.

---

## 8. `BurntSushi/toml`: `config.toml` (`internal/config`, R.1)

| API                                     | What it does                                    |
| --------------------------------------- | ----------------------------------------------- |
| `toml.Decode(text, &cfg)`               | parse into a struct that already holds defaults |
| `md.Undecoded()`                        | keys no field matched: report them as typos     |
| `toml.NewEncoder(w).Encode(v)`          | write a struct back (used by a test)            |

✅ Decode over defaults, reject unknown keys:

```go
cfg := Default() // every option has a default; the file only overrides
md, err := toml.Decode(string(data), cfg)
if err != nil {
    return err
}
if keys := md.Undecoded(); len(keys) > 0 {
    return fmt.Errorf("unknown options: %v", keys)
}
return cfg.Validate() // enums, colours, sizes, "set a token" beyond localhost
```

**Keep the docs honest with two tests** (design rule 12):

1. `docs/config.example.toml` must equal the TOML code block in
   DOCUMENTATION §12, byte for byte.
2. Encode `Default()` with the TOML encoder, decode it and the example into
   `map[string]any`, flatten both into dotted names, and fail for any option
   in the code that the example lacks. A new option can't ship undocumented.

`configDir` is `os.UserConfigDir()` + `/goatty`.

---

## 9. `yaml/v3` and `fsnotify`: skills (`internal/skills`, tasks 7.2–7.7)

`tags.yaml` and `skills.yaml` decode straight into `map[string][]string`,
which makes "two levels only" free: ✅ a nested subtag fails to decode.

```go
var tags map[string][]string
if err := yaml.Unmarshal(data, &tags); err != nil {
    return fmt.Errorf("tags.yaml: %w", err)
}
seen := map[string]string{}
for tag, subs := range tags {
    for _, sub := range subs {
        if other, dup := seen[sub]; dup {
            return fmt.Errorf("tags.yaml: subtag %q is under both %q and %q", sub, other, tag)
        }
        seen[sub] = tag
    }
}
```

**Frontmatter** (`SPECIALIST.md`, `SKILL.md`): split on the `---` fences, then
decode. Use `dec.KnownFields(true)` for `SPECIALIST.md` (GoaTTY's own format:
a typo is an error) but **not** for `SKILL.md` (Claude Code's format may carry
fields GoaTTY doesn't know).

```go
func splitFrontmatter(b []byte) (meta, body []byte, err error) {
    const fence = "---\n"
    if !bytes.HasPrefix(b, []byte(fence)) {
        return nil, b, errors.New("no frontmatter")
    }
    rest := b[len(fence):]
    end := bytes.Index(rest, []byte("\n"+fence))
    if end < 0 {
        return nil, b, errors.New("frontmatter not closed")
    }
    return rest[:end+1], rest[end+1+len(fence):], nil
}
```

**Built-in files** (the `orchestration` skill, two example specialists) are
embedded with `//go:embed builtin` and merged under the user's.

**Hot reload:** fsnotify isn't recursive, so watch the config folder,
`skills/`, `specialists/` and every skill folder, add new folders on
`Create`, and debounce bursts (editors write a temp file and rename it):

```go
var timer *time.Timer
for {
    select {
    case ev := <-w.Events:
        if ev.Has(fsnotify.Create) {
            if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
                w.Add(ev.Name)
            }
        }
        if timer != nil {
            timer.Stop()
        }
        timer = time.AfterFunc(200*time.Millisecond, func() { s.post(s.reloadSkills) })
    case err := <-w.Errors:
        log.Printf("skills watcher: %v", err)
    case <-ctx.Done():
        return
    }
}
```

---

## 10. Persistence and cold resume (tasks 8.1–8.10)

| File              | What                                              | Written                         |
| ----------------- | ------------------------------------------------- | ------------------------------- |
| `session.json`    | metadata, foreground command line, agent and id   | on change, debounced            |
| `scrollback.snap` | the screen and scrollback as lines, gzipped       | periodically and on shutdown    |
| `transcript.log`  | entries (§11)                                     | appended                        |
| `history`         | the session's shell `HISTFILE`                    | by the shell                    |

**The snapshot keeps colours.** Each line is saved as styled text (SGR
sequences): `Lines()` returns plain, styled and wrapped rows. Redaction works
on plain text, so the rows of one logical line (joined at soft wraps, so a
secret split over two rows is still found) are redacted together; a line that
held a secret is saved redacted and plain, every other line styled. The
newest lines are kept within a size cap.

**Resuming:** the server starts with every saved session **sleeping**
(`◌`). Attaching one starts a fresh shell in its folder, writes the old lines
into the emulator, then the `── resumed <date> ──` divider, then:

- an agent: its resume command with the saved id (else its continue flag);
  when `[resume] trust_folders` is on, its "trust this folder?" prompt is
  answered (§12);
- an editor from `relaunch_editors`: the saved command line;
- anything else: the "not restarted" note.

Clear the saved agent and state when waking a session, so the relaunched
agent isn't mistaken for one that exited.

---

## 11. Transcripts and redaction (`internal/transcript`, `internal/redact`)

The writer appends `<entry>` blocks (VISION §3.7) and, when the file would
pass `max_size`, rewrites it without the oldest entries. The reader parses
entries for `--tail` and `--grep`.

### gitleaks

| API                                       | What it does                                      |
| ----------------------------------------- | ------------------------------------------------- |
| `detect.NewDetectorDefaultConfig()`       | gitleaks' default rules; slow to build, build once |
| `d.DetectString(s) []report.Finding`      | every secret in `s`: `RuleID`, `Secret`           |

✅ This printed `export GITHUB_TOKEN=«redacted:github-pat»`:

```go
out := line
for _, f := range d.DetectString(line) {
    out = strings.ReplaceAll(out, f.Secret, "«redacted:"+f.RuleID+"»")
}
```

gitleaks wants real-looking tokens (`Bearer x` passes), so GoaTTY's own rules
run alongside it: known values of secret-named variables (from
`/proc/<pid>/environ` at start and from `export` commands), auth headers,
`--password=`, `user:pass@`, and `[transcripts.redact] patterns`. Redact
**before** writing, never after.

In tests, build fake tokens from pieces (`"ghp_" + strings.Repeat("a", 36)`)
so the repository itself never holds a string a secret scanner flags.

---

## 12. Agent states and prompts (`internal/agents`, `scribe.go`)

**Hooks.** `goatty report-state <state> --agent claude` reads the hook's JSON
on stdin (`session_id`, the notification text, …), finds its session through
`$GOATTY_SOCKET` and `$GOATTY_PANE_ID`, and sends `report_state`. Outside
GoaTTY it does nothing, so hooks are safe in every terminal.

**One state machine owns the rules.** `agents.Tracker` holds an agent's state
and changes it only through four events, each returning a `Transition`
(`From`, `To`, `Finished()` when a turn just ended); the server only carries
out the side effects (notify, redraw, write the finished turn):

| Event                                | Transition                                                                                  |
| ------------------------------------ | ------------------------------------------------------------------------------------------- |
| `Hook(reported, message)`            | → reported; a "waiting for your input" notice (`IdleNotice`) is idle. The hook owns the state from now on. |
| `Screen(read)`                       | → read, unless a hook owns the state; idle right after working is `done`                    |
| `Report()`                           | → `done` (a specialist's `report_result`)                                                   |
| `Input()`                            | `done` → `idle` (the person has seen it)                                                    |

**The screen** (for agents without hooks), read once a second from the
**bottom 14 rows** only:

- `blocked` only with a real choice: a numbered menu (`❯ 1.`), a cursor line
  plus a hint like "Enter to confirm", or `[y/n]`;
- `working` from the agent's own busy line ("esc to interrupt");
- otherwise idle.

**Startup prompts.** `StartupPrompt(lines)` recognises a folder-trust dialog
("Accessing workspace", "Do you trust the files in this folder?", "one you
trust"). `TrustAnswer(lines)` returns the keys that choose *yes*: arrows from
the cursor's row to the *Yes* row, then Enter. Claude Code's dialog starts on
*No*, so a bare Enter would refuse.

**Sending the first prompt** to a new specialist: wait until the agent has
drawn below its launch line and is idle (and answer the trust prompt on the
way), then paste the prompt and press Enter. Typing earlier loses keys. This
is a state machine of state functions (`startup.go`), where each state does
its part and returns the next:

```go
type startStep func(*startup) startStep

func (st *startup) run() {
    for step := startStep((*startup).launchAgent); step != nil; {
        step = step(st)
    }
}
// launchAgent → waitAgent → watch → sendTask, and fail from any of them
```

**Agent answers** for transcripts: Claude Code writes one JSONL file per
conversation under `~/.claude/projects/`; the last user and assistant entries
are the turn (`ClaudeLastTurn`).

---

## 13. Hyprland (`internal/hypr`, tasks 3.8, 8.9)

GoaTTY runs `hyprctl` and decodes `-j` output. ✅ On Hyprland v0.57.2:

```go
type Client struct {
    Address   string `json:"address"`
    PID       int    `json:"pid"`
    Title     string `json:"title"`
    Class     string `json:"class"`
    Workspace struct {
        ID   int    `json:"id"`
        Name string `json:"name"`
    } `json:"workspace"`
}
out, err := exec.Command("hyprctl", "clients", "-j").Output()
```

Special workspaces (scratchpads) have no `id`; skip them. Without
`$HYPRLAND_INSTANCE_SIGNATURE`, return `ErrNoHyprland` and carry on without
workspaces.

**A window on another workspace, without focus:**

```go
line := fmt.Sprintf("exec [workspace %d silent] goatty attach %s --sub %s", ws, quote(session), quote(sub))
dispatch(line)
```

**Lua configs.** A Hyprland config written in Lua rejects classic dispatch
lines (`hyprctl dispatch exec …` exits with status 7, saying dispatch is a
shorthand for `hl.dispatch`). Retry once as
`hyprctl dispatch 'hl.dsp.exec_raw("<the same line>")'`, quoting the line as
a Lua string, and remember the mode for later calls.

**Focus a window:** `dispatch("focuswindow address:" + addr)`.
**Is it focused?** `hyprctl activewindow -j`.

---

## 14. Notifications (`internal/notify`, task 6.7)

```go
exec.Command("notify-send",
    "-a", "GoaTTY",
    "-u", "normal", // never critical: swaync never hides those
    "-t", "10000",
    "api-work · claude", "is waiting for approval",
).Start()
```

`-A focus=Open` adds a button, implies `--wait`, and prints `focus` when
clicked: run it in a goroutine and `focuswindow` on that answer.

**Never notify from tests.** `server.New` swaps in a silent notifier (and no
Hyprland windows) when `testing.Testing()` is true, so `go test` can't flood
the desktop.

---

## 15. Gotchas

| Symptom                                    | Cause                                           | Fix                                                                 |
| ------------------------------------------ | ----------------------------------------------- | ------------------------------------------------------------------- |
| Programs hang on start                     | emulator replies never reach the PTY            | `io.Copy(ptmx, term)`                                               |
| Arrows broken in vim or less               | application cursor mode ignored                 | `ApplicationCursorKeys()`                                           |
| Keys dead in Claude Code or Codex          | the app enabled the kitty keyboard protocol     | `vt.EncodePaneKey` first, legacy second                             |
| `tput cols` wrong after resize             | resized only the PTY or only the emulator       | both, with the terminal's size                                      |
| `yes` freezes windows                      | a frame per write                               | dirty flag, at most 60 frames a second                              |
| A state change never reaches a window      | "dirty" cleared after a concurrent change       | version counter; clear only when unchanged                          |
| Pictures missing                           | image ids above `vt.SixelMaxID`                 | map ids to small ones                                               |
| An agent shows `blocked` while it writes   | patterns matched the whole conversation         | bottom rows, and a real choice UI                                   |
| A specialist never starts                  | Enter on a trust dialog whose cursor is on *No* | `TrustAnswer`: arrows, then Enter                                   |
| The first prompt loses characters          | typed before the agent drew                     | wait until drawn and idle                                           |
| `hyprctl dispatch` exits with 7            | a Lua Hyprland config                           | `hl.dsp.exec_raw("…")`                                              |
| Data race in MCP handlers                  | touched sessions from an HTTP goroutine         | `s.Call(ctx, fn)`                                                   |
| `address already in use`                   | stale socket after a crash                      | remove it when no server answers                                    |
| Server dies with the window                | inherited the window's session                  | `Setsid: true`                                                      |
| A config typo silently ignored             | unknown keys aren't errors by default           | `md.Undecoded()`; `KnownFields(true)` for GoaTTY's YAML             |
| Notifications flood the desktop in tests   | the real notifier in a test server              | `testing.Testing()` guard                                           |
| A secret scanner flags the repo            | literal fake tokens in tests                    | build them from pieces                                              |
