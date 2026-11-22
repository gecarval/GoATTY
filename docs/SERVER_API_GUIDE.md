# GoaTTY: the server-side APIs you'll actually use

The companion to [CHARM_API_GUIDE.md](CHARM_API_GUIDE.md). That guide covers
the client (Bubble Tea, Bubbles, Lip Gloss, Glamour); this one covers
everything else GoaTTY needs: real terminals, terminal emulation, the MCP
server, the client/server socket, config and skill files, file watching,
Hyprland and notifications. Only the parts GoaTTY uses are here, each tied to
the task in [VISION.md](VISION.md) that needs it.

Versions documented (read from the source with `go doc`, Nov 2026):

| Package                                  | Version | Used for (vision task)                                                |
| ---------------------------------------- | ------- | --------------------------------------------------------------------- |
| `github.com/creack/pty`                  | v1.1.24 | real shells on a PTY (1.2, 1.7)                                       |
| `tuios.dev/vt` (+ `vt/snapshot`)         | v0.3.3  | terminal emulator, scrollback, OSC 133, snapshots (1.3–1.6, 6.2, 8.2) |
| `golang.org/x/sys/unix`                  | v0.50.0 | foreground process of a terminal (6.5)                                |
| `github.com/modelcontextprotocol/go-sdk` | v1.8.0  | MCP server and tools (4.x, 5.2, 7.x)                                  |
| `net`, `encoding/json` (stdlib)          | Go 1.27 | client⇄server Unix socket protocol (2.1, 2.2)                         |
| `github.com/BurntSushi/toml`             | v1.6.0  | `config.toml` (3.4, R.1)                                              |
| `go.yaml.in/yaml/v3`                     | v3.0.6  | `tags.yaml`, `skills.yaml`, `SPECIALIST.md` (7.2, 7.3)                |
| `github.com/fsnotify/fsnotify`           | v1.10.1 | hot reload of skills (7.2)                                            |
| `github.com/zricethezav/gitleaks/v8`     | v8.30.1 | secret redaction in transcripts (6.9)                                 |
| `hyprctl` (Hyprland v0.57.2)             | CLI     | workspaces and silent windows (3.7, 7.6)                              |
| `notify-send` (libnotify v0.8.9)         | CLI     | agent notifications (5.2, 6.7)                                        |

> ✅ **Verified.** Every snippet marked ✅ was compiled and run on this machine
> in one module **together with Bubble Tea v2.1.2, Lip Gloss v2.1.1 and Bubbles
> v2.2.1**, so these versions resolve together without dependency conflicts.
> The one thing not run is `hyprctl dispatch exec` with a workspace rule (it
> opens a window); it's marked ⚠️.

---

## 0. The shape of a terminal in GoaTTY

Every session, sub-session and helper pane is the same three-part machine:

```
 program (bash, claude, nvim…)
   ▲ keys, paste              │ output bytes
   │                          ▼
 ┌──────────── PTY (creack/pty) ────────────┐
 │  ptmx *os.File: Write = input, Read = output │
 └──────────────────────────────────────────┘
   ▲ replies (cursor pos…)    │ output bytes
   │                          ▼
 ┌──────── emulator (tuios.dev/vt) ─────────┐
 │  screen cells, cursor, scrollback, modes, │
 │  OSC 133 marks, title, cwd, snapshots     │
 └──────────────────────────────────────────┘
                              │ String / Render / snapshot
                              ▼
            server: transcripts, read_pane, frames to clients
```

One goroutine reads the PTY and writes into the emulator; another copies the
emulator's replies back into the PTY. Everything else (rendering, MCP reads,
snapshots) reads the emulator under the same lock.

---

## 1. `creack/pty`: real terminals

`import "github.com/creack/pty"`

| API                                                                   | What it does                                                                 |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| `pty.StartWithSize(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error)` | starts `cmd` on a new PTY of that size; returns the **master** side (`ptmx`) |
| `pty.Winsize{Rows, Cols uint16}`                                      | size in cells (`X`, `Y` are pixels; leave 0)                                 |
| `pty.Setsize(ptmx, &pty.Winsize{…})`                                  | resize; the program gets `SIGWINCH`                                          |
| `pty.GetsizeFull(ptmx)`                                               | read the current size                                                        |
| `ptmx.Write(b)` / `ptmx.Read(b)`                                      | send input / receive output                                                  |

`StartWithSize` already makes the child a **session leader with the PTY as its
controlling terminal** (it sets `Setsid` and `Setctty`), so `ctrl+c`, job
control and `TIOCGPGRP` (§3) work without extra setup.

✅ Start a shell with GoaTTY's environment:

```go
cmd := exec.Command(os.Getenv("SHELL"))
cmd.Dir = cwd
cmd.Env = append(os.Environ(),
    "TERM=xterm-256color",
    "GOATTY_SESSION="+sessionID,
    "GOATTY_PANE_ID="+paneID,
    "GOATTY_MCP_URL=http://127.0.0.1:7777/mcp",
)
ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
if err != nil {
    return err
}
```

✅ **Resize the PTY and the emulator together** (task 1.7), always with the
pane's *inner* size (window minus status line):

```go
pty.Setsize(ptmx, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
term.Resize(cols, rows)
```

Verified with `stty size` inside the shell printing `30 100` after a resize to
100×30.

**Exit** (task 1.8): a goroutine waits for the process and tells the event loop:

```go
go func() {
    err := cmd.Wait()
    events <- paneExited{pane: paneID, err: err}
}()
```

---

## 2. `tuios.dev/vt`: the terminal emulator

`import "tuios.dev/vt"`

The emulator keeps what a program drew: cells, colours, cursor, scrollback and
modes. It's the emulator of TUIOS (Go + Bubble Tea v2), pure Go by default
(a `ghostty` build tag swaps in libghostty-vt through cgo).

### 2.1 Creating and feeding it

| API                                    | What it does                                                                                    |
| -------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `vt.New(w, h) vt.Terminal`             | new emulator (default scrollback: 10 000 lines)                                                 |
| `vt.NewWithScrollback(w, h, maxLines)` | choose the scrollback size                                                                      |
| `term.Write(p)`                        | feed it what the program printed                                                                |
| `term.Read(p)`                         | its **replies** to the program (cursor position, device attributes…); blocks until there is one |
| `term.TakeResponses() []byte`          | non-blocking alternative to `Read`, called after each `Write`                                   |
| `term.Resize(w, h)`                    | new size (reflows scrollback)                                                                   |
| `term.Close()`                         | stop it; a blocked `Read` returns `io.EOF`                                                      |

✅ The two goroutines from §0:

```go
term := vt.New(cols, rows)
go io.Copy(ptmx, term) // replies back to the program

go func() {
    buf := make([]byte, 32*1024)
    for {
        n, err := ptmx.Read(buf)
        if n > 0 {
            p.mu.Lock()
            term.Write(buf[:n])
            p.dirty = true // the ~60 fps tick redraws only dirty panes (task 1.5)
            p.mu.Unlock()
        }
        if err != nil {
            return // the program exited or the PTY closed
        }
    }
}()
```

Keep reads of the screen under the same mutex as `Write`.

### 2.2 Reading the screen

| API                                  | Returns                                                                | GoaTTY use                                                     |
| ------------------------------------ | ---------------------------------------------------------------------- | -------------------------------------------------------------- |
| `term.String()`                      | the screen as plain text (trailing spaces trimmed)                     | tests, transcripts                                             |
| `term.Render()`                      | the screen with styles as escape sequences                             | a text-mode client, debugging (the window draws cells instead) |
| `term.TailText(n)`                   | the last `n` rows **of the screen** that have text, blank rows skipped | MCP `read_pane`, screen-based state detection                  |
| `term.CellAt(x, y)`                  | one cell (`.Content`, style)                                           | fine-grained checks                                            |
| `term.CursorPosition()`              | cursor column/row                                                      | where the window draws the cursor                              |
| `term.IsCursorHidden()`              | is the cursor hidden                                                   | don't draw it                                                  |
| `term.IsAltScreen()`                 | is a full-screen app (vim, htop, claude) running                       | alt-screen rows don't enter scrollback                         |
| `term.ScrollbackLen()`               | lines in scrollback                                                    | scroll position                                                |
| `term.ScrollbackText(from, end, fn)` | scrollback lines as text, via a callback                               | `read_pane` with history, cold-resume text                     |

> Gotcha: `String()` trims trailing spaces, so a `$ ` prompt reads as `$`.

### 2.3 Sending keys and paste

The emulator **encodes** keys only for the modern keyboard modes:

| API                                                                        | What it does                                                                                                                                     |
| -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| `vt.EncodePaneKey(key, term.KittyKeyboardFlags(), term.ModifyOtherKeys())` | bytes for a key press when the program asked for the kitty keyboard protocol or modifyOtherKeys; `""` when the key keeps its **legacy** encoding |
| `term.ApplicationCursorKeys()`                                             | the program wants arrows as `ESC O A` instead of `ESC [ A`                                                                                       |
| `term.BracketedPasteEnabled()`                                             | the program wants pastes wrapped in `ESC[200~ … ESC[201~`                                                                                        |
| `vt.SanitizePaste(text)`                                                   | removes control characters from pasted text                                                                                                      |

A Bubble Tea `tea.Key` converts directly: `vt.KeyPressEvent(msg.Key())`.

✅ **The legacy encoder is yours to write** (task 1.6). This one passed the
tests for Enter, ctrl+c, arrows (normal and application mode), text and alt:

```go
func encodeKey(term vt.Terminal, k tea.Key) string {
    if s := vt.EncodePaneKey(vt.KeyPressEvent(k), term.KittyKeyboardFlags(), term.ModifyOtherKeys()); s != "" {
        return s // the program asked for kitty keys or modifyOtherKeys
    }
    arrow := func(c byte) string {
        if term.ApplicationCursorKeys() {
            return "\x1bO" + string(c)
        }
        return "\x1b[" + string(c)
    }
    var s string
    switch k.Code {
    case tea.KeyEnter:
        s = "\r"
    case tea.KeyTab:
        s = "\t"
    case tea.KeyBackspace:
        s = "\x7f"
    case tea.KeyEscape:
        s = "\x1b"
    case tea.KeyUp:
        s = arrow('A')
    case tea.KeyDown:
        s = arrow('B')
    case tea.KeyRight:
        s = arrow('C')
    case tea.KeyLeft:
        s = arrow('D')
    default:
        if k.Mod.Contains(tea.ModCtrl) && k.Code >= 'a' && k.Code <= 'z' {
            s = string(rune(k.Code - 'a' + 1)) // ctrl+a → 0x01 … ctrl+z → 0x1a
        } else {
            s = k.Text
        }
    }
    if k.Mod.Contains(tea.ModAlt) && s != "" {
        s = "\x1b" + s
    }
    return s
}
```

Still to add as you need them: Home/End, PgUp/PgDn, Delete, F-keys, shift+tab
(`ESC [ Z`).

**Paste** (client `tea.PasteMsg`, MCP `send_text`):

```go
text = vt.SanitizePaste(text)
if term.BracketedPasteEnabled() {
    text = "\x1b[200~" + text + "\x1b[201~"
}
ptmx.Write([]byte(text))
if submit {
    time.Sleep(50 * time.Millisecond) // let the app finish the paste first
    ptmx.Write([]byte("\r"))
}
```

### 2.4 Callbacks: what the program tells the host

```go
term.SetCallbacks(vt.Callbacks{
    Title:            func(t string) { events <- titleChanged{pane, t} },  // window title, picker
    WorkingDirectory: func(dir string) { events <- cwdChanged{pane, dir} }, // OSC 7 → session cwd
    Bell:             func() { events <- bell{pane} },
    AltScreen:        func(on bool) { events <- altScreen{pane, on} },
})
```

Assume callbacks run while `Write` parses the output, on the PTY reader
goroutine, so only send events to the event loop from them; never change
sessions there. `WorkingDirectory` keeps a
session's `cwd` current for cold resume.

### 2.5 OSC 133 marks: the source of transcripts

Shells with "semantic prompt" integration print OSC 133 marks: `A` prompt
starts, `B` command starts, `C` output starts, `D;<exit>` command finished. The
emulator records them.

✅ Feeding the marks a shell prints for `ls -la` (exit 0) gave:

```
A(line=0 exit=-1 text="")
B(line=0 exit=-1 text="")
C(line=1 exit=-1 text="ls -la")   ← CapturedText: the command
D(line=3 exit=0  text="")         ← ExitCode
```

| API                              | What it does                                                                                   |
| -------------------------------- | ---------------------------------------------------------------------------------------------- |
| `term.SemanticMarkers()`         | the marker list (thread-safe, bounded)                                                         |
| `.Markers() []vt.SemanticMarker` | all markers: `Type` (`'A'`…`'D'`), `AbsLine`, `Col`, `ExitCode` (`-1` unknown), `CapturedText` |
| `.Last(vt.MarkerPromptStart)`    | the latest marker of a type                                                                    |

A transcript entry (VISION §3.7) is: `<prompt>` = `CapturedText` of `C`;
`<result>` = the text from the `C` line to the `D` line (scrollback + screen);
`exit` = `D.ExitCode`. GoaTTY must make its shells **print** the marks (task
6.2): inject a small zsh/bash snippet that emits `\e]133;A\a` in the prompt,
`\e]133;C\a` before a command runs and `\e]133;D;$?\a` after it.

### 2.6 Snapshots: attach and cold resume

`import "tuios.dev/vt/snapshot"`

| API                                                                          | What it does                                                                                                          |
| ---------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `snapshot.Capture(term, width, height, maxScrollback, have) *snapshot.State` | everything needed to redraw this terminal; `have` = scrollback rows the receiver already holds (0 for a fresh client) |
| `snapshot.Apply(term, state)`                                                | brings another emulator to that state                                                                                 |
| `snapshot.Replay(state) []byte`                                              | bytes that repaint it on any xterm-compatible terminal                                                                |

A `State` encodes with `encoding/json` and `encoding/gob`, so the same value
travels over the socket (task 2.3, attach) and goes to disk
(`scrollback.snap`, task 8.2).

✅ Round trip through JSON, screens identical:

```go
st := snapshot.Capture(src, w, h, 1000, 0)
data, _ := json.Marshal(st) // socket or file
var back snapshot.State
json.Unmarshal(data, &back)
dst := vt.New(w, h)
snapshot.Apply(dst, &back) // dst.String() == src.String()
```

**After attach, frames are diffs** (VISION design rule 10). `tuios.dev/vt`
v0.3.3 has no changed-cell tracking (no damage or dirty API), so the server
keeps the last grid it sent to each window and compares it with
`term.CellAt(x, y)`, sending only the cells that differ, plus the cursor and
modes. `Capture`'s `have` argument already avoids resending scrollback rows a
window holds.

### 2.7 The adapter (design rule 2)

Keep `tuios.dev/vt` behind GoaTTY's own interface so it can be swapped for
`github.com/charmbracelet/x/vt` (which has its own `SendKey`/`Paste`) in one
file:

```go
type Emulator interface {
    Write(p []byte) (int, error)
    Resize(cols, rows int)
    Render() string
    PlainText() string
    TailText(n int) []string
    Cursor() (x, y int, visible bool)
    EncodeKey(k tea.Key) string
    Paste(text string) []byte
    Snapshot(have int) ([]byte, error)
}
```

---

## 3. `golang.org/x/sys/unix`: which program is in the foreground

`import "golang.org/x/sys/unix"`

The foreground process group of a terminal tells GoaTTY which agent (or
editor) is running, for agent detection (task 6.5) and the cold-resume policy
(task 8.5).

✅ With `sleep 3` running in the shell this printed `sleep`:

```go
pgid, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPGRP)
if err != nil {
    return "", err
}
comm, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pgid))
name := strings.TrimSpace(string(comm)) // "claude", "nvim", "zsh", …
```

- `/proc/<pgid>/comm` is the short name (max 15 chars); `/proc/<pgid>/cmdline`
  (NUL-separated) is the full command line, which is what cold resume saves to
  relaunch an editor with the same files.
- When `name` is the shell itself, nothing is running in the foreground.
- Some agents run as `node` (pi runs `node …/node_modules/.bin/pi`) or a
  version-named binary. Match on `cmdline` only as a last resort, after the
  agent's own integration and `comm` (VISION §3.8).

---

## 4. MCP Go SDK: the server agents call

`import "github.com/modelcontextprotocol/go-sdk/mcp"`

### 4.1 Server and tools

| API                                                                                         | What it does                                                                                           |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| `mcp.NewServer(&mcp.Implementation{Name, Version}, &mcp.ServerOptions{Instructions: "…"})`  | the server; `Instructions` reach every client on connect (put the two-line orchestration summary here) |
| `mcp.AddTool(srv, &mcp.Tool{Name, Description}, handler)`                                   | adds a **typed** tool                                                                                  |
| `func(ctx, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error)`              | the handler shape (`ToolHandlerFor[In, Out]`)                                                          |
| `mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, nil)`         | an `http.Handler` for the Streamable HTTP transport                                                    |
| `srv.AddResourceTemplate(&mcp.ResourceTemplate{URITemplate: "skill://{name}", …}, handler)` | `skill://{name}` resources (task 7.7)                                                                  |

`AddTool` does the boring parts for you:

- the **input JSON schema** comes from the `In` struct; descriptions come from
  `jsonschema:"…"` tags; invalid input is rejected before your handler runs;
- the `Out` value becomes `StructuredContent`, and also the JSON text content;
- returning an **error** produces a tool error (`IsError: true`, the message
  as text), not a protocol failure, so the agent can read it and recover. That's
  how "specialists cannot spawn agents" reaches the specialist.

✅ A tool, served, and called by a real MCP client:

```go
type readPaneIn struct {
    Session string `json:"session" jsonschema:"session name or id"`
    Lines   int    `json:"lines,omitempty" jsonschema:"how many lines, default 50"`
}
type readPaneOut struct {
    Text string `json:"text"`
}

srv := mcp.NewServer(&mcp.Implementation{Name: "goatty", Version: version},
    &mcp.ServerOptions{Instructions: "GoaTTY: sessions, panes, specialists and skills."})

mcp.AddTool(srv, &mcp.Tool{Name: "read_pane", Description: "Last lines of a session's screen."},
    func(ctx context.Context, req *mcp.CallToolRequest, in readPaneIn) (*mcp.CallToolResult, readPaneOut, error) {
        caller := ""
        if req.Extra != nil {
            caller = req.Extra.Header.Get("X-GoaTTY-Session") // who is calling (see 4.3)
        }
        text, err := ask(ctx, loop, func(s *State) (string, error) { // the bridge (4.2)
            return s.readPane(caller, in.Session, in.Lines)
        })
        return nil, readPaneOut{Text: text}, err
    })

hs := &http.Server{Addr: "127.0.0.1:7777", Handler: mcp.NewStreamableHTTPHandler(
    func(*http.Request) *mcp.Server { return srv }, nil)}
go hs.ListenAndServe()
// on shutdown: hs.Shutdown(ctx)  (task R.2)
```

The verification call returned `{"caller":"api-work","echo":"hello"}`, and a
handler returning `errors.New("text is empty")` came back as `IsError: true`
with that message.

### 4.2 The bridge to the event loop (design rule 1)

MCP handlers run on HTTP goroutines. They never touch sessions; they send a
request with a reply channel to the event loop and wait:

✅ Ran under `go run -race` with an event loop owning the state: a found and a
missing session both came back correctly, with no data race.

```go
type request struct {
    do    func(s *State) (any, error) // runs inside the event loop
    reply chan result
}
type result struct {
    val any
    err error
}

func ask[T any](ctx context.Context, loop chan<- request, do func(*State) (T, error)) (T, error) {
    var zero T
    r := request{
        do:    func(s *State) (any, error) { return do(s) },
        reply: make(chan result, 1), // buffered: the loop never blocks on a gone caller
    }
    select {
    case loop <- r:
    case <-ctx.Done():
        return zero, ctx.Err()
    }
    select {
    case res := <-r.reply:
        if res.err != nil {
            return zero, res.err
        }
        return res.val.(T), nil
    case <-ctx.Done():
        return zero, ctx.Err()
    case <-time.After(5 * time.Second):
        return zero, errors.New("goatty: event loop timeout")
    }
}
```

### 4.3 Who is calling

Two ways, both available:

- **A header**: `req.Extra.Header` holds the HTTP request headers ✅. If an
  agent's MCP config can send a custom header with an environment variable in
  it (`X-GoaTTY-Session: ${GOATTY_SESSION}`), the server knows the caller
  without any argument. *Not verified yet: check each agent's MCP config
  (task 6.6).*
- **An argument**: every tool takes an optional `caller` filled from
  `$GOATTY_SESSION` / `$GOATTY_PANE_ID`. It works with every agent, so make it
  the fallback.

### 4.4 Testing

- **In Go** (what the verification did): `mcp.NewClient(…).Connect(ctx,
  &mcp.StreamableClientTransport{Endpoint: url}, nil)` then
  `session.CallTool(ctx, &mcp.CallToolParams{Name: "read_pane", Arguments:
  map[string]any{…}})`. Run the server on `127.0.0.1:0` in tests.
- **By hand**: `npx @modelcontextprotocol/inspector`, Streamable HTTP,
  `http://127.0.0.1:7777`.

---

## 5. The client⇄server socket (stdlib)

`net` + `encoding/json`: newline-delimited JSON over a Unix socket (tasks 2.1, 2.2).

✅ Server and client exchanging an envelope:

```go
type Msg struct {
    Type    string          `json:"type"`              // "list_sessions", "attach", "input", "frame"…
    ID      int             `json:"id,omitempty"`      // matches replies to requests
    Payload json.RawMessage `json:"payload,omitempty"` // decoded per Type
}

// server
dir := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "goatty")
os.MkdirAll(dir, 0o700)
path := filepath.Join(dir, "goatty.sock")
os.Remove(path) // a stale socket from a crash blocks Listen
ln, err := net.Listen("unix", path)
os.Chmod(path, 0o600) // only this user

for {
    c, err := ln.Accept()
    if err != nil {
        return err
    }
    go serveClient(c) // json.NewDecoder(c) in a loop, json.NewEncoder(c) for replies
}

// client
c, err := net.Dial("unix", path) // fails → start the server (§9), retry
json.NewEncoder(c).Encode(Msg{Type: "list_sessions", ID: 1})
```

- `json.Encoder.Encode` writes one value plus `\n`; `json.Decoder.Decode`
  reads one at a time, so the stream needs no extra framing.
- Use one writer goroutine per connection (frames and replies interleave);
  `Encode` from two goroutines at once corrupts the stream.
- Put `"proto": 1` in the first `hello` message so old clients fail clearly.

---

## 6. `BurntSushi/toml`: `config.toml`

`import "github.com/BurntSushi/toml"`

| API                                                  | What it does                                             |
| ---------------------------------------------------- | -------------------------------------------------------- |
| `toml.DecodeFile(path, &cfg) (toml.MetaData, error)` | parse a file into a struct                               |
| `toml.Decode(text, &cfg)`                            | parse a string (tests)                                   |
| `md.Undecoded()`                                     | keys in the file that **no struct field** matched: typos |
| `md.IsDefined("skills", "sources")`                  | was a key set (to tell "unset" from "zero")              |

✅ Decoded the sample below and reported `undecoded keys: [typo_key]`:

```go
type Config struct {
    Resume string `toml:"resume"` // "manual" | "auto"
    Skills struct {
        Sources []string `toml:"sources"`
    } `toml:"skills"`
    Agents map[string]struct {
        Command string `toml:"command"`
        Resume  string `toml:"resume"`
    } `toml:"agents"`
}

cfg := defaultConfig() // start from defaults; the file only overrides
md, err := toml.DecodeFile(filepath.Join(configDir, "config.toml"), &cfg)
if errors.Is(err, fs.ErrNotExist) {
    // no file: defaults are fine
} else if err != nil {
    return err
}
for _, k := range md.Undecoded() {
    log.Printf("config.toml: unknown key %q (typo?)", k.String())
}
```

`configDir`: `os.UserConfigDir()` + `/goatty` (respects `$XDG_CONFIG_HOME`).

---

## 7. `go.yaml.in/yaml/v3`: tags, skills and specialists

`import "go.yaml.in/yaml/v3"`

| API                                                               | What it does                                  |
| ----------------------------------------------------------------- | --------------------------------------------- |
| `yaml.Unmarshal(data, &v)`                                        | parse into a struct or map                    |
| `yaml.NewDecoder(r)` + `dec.KnownFields(true)` + `dec.Decode(&v)` | **strict** parsing: unknown fields are errors |

### `tags.yaml` and `skills.yaml`

Both are plain maps; decoding straight into `map[string][]string` gives the
"two levels only" rule for free:

```go
var tags map[string][]string // tag → subtags
if err := yaml.Unmarshal(data, &tags); err != nil {
    return fmt.Errorf("tags.yaml: %w", err) // a sub-subtag lands here ✅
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

var skillSubtags map[string][]string // skills.yaml: skill → subtags
```

✅ `frontend:\n  ui: [buttons]` (a nested subtag) fails to decode into
`map[string][]string`, so nesting can't sneak in. Merge the built-in defaults
with the user's file before validating.

### `SPECIALIST.md` frontmatter

```go
type SpecialistMeta struct {
    Name        string   `yaml:"name"`
    Description string   `yaml:"description"`
    Subtag      string   `yaml:"subtag"`
    Agent       string   `yaml:"agent"`
    Skills      []string `yaml:"skills"`
}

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

meta, body, err := splitFrontmatter(data)
dec := yaml.NewDecoder(bytes.NewReader(meta))
dec.KnownFields(true) // "subtagg: ui" is an error, not a silent empty subtag ✅
var sp SpecialistMeta
err = dec.Decode(&sp)
rolePrompt := string(body)
```

Use the same splitter to read `name`/`description` from `SKILL.md` files, but
**not** `KnownFields(true)` there: Claude Code skills may carry fields GoaTTY
doesn't know, and GoaTTY never writes to them.

---

## 8. `fsnotify`: hot reload of skills

`import "github.com/fsnotify/fsnotify"`

| API                                                                         | What it does                            |
| --------------------------------------------------------------------------- | --------------------------------------- |
| `fsnotify.NewWatcher()`                                                     | a watcher                               |
| `w.Add(dir)`                                                                | watch one directory (**not recursive**) |
| `w.Events` / `w.Errors`                                                     | channels to read in a loop              |
| `ev.Name`, `ev.Has(fsnotify.Create)` (`Write`, `Remove`, `Rename`, `Chmod`) | what changed                            |
| `w.Close()`                                                                 | stop                                    |

✅ Creating a `SKILL.md` in a watched directory produced a `Create` event.

Watching isn't recursive, so add the config dir, `skills/`, `specialists/` and
**every skill folder**, and add new folders when they appear. Editors save in
bursts (write temp file, rename), so **debounce** before reloading:

```go
w, _ := fsnotify.NewWatcher()
defer w.Close()
for _, d := range dirsToWatch() { // config dir, skills/, skills/*, specialists/, specialists/*
    w.Add(d)
}
var timer *time.Timer
for {
    select {
    case ev := <-w.Events:
        if ev.Has(fsnotify.Create) {
            if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
                w.Add(ev.Name) // a new skill folder
            }
        }
        if timer != nil {
            timer.Stop()
        }
        timer = time.AfterFunc(200*time.Millisecond, func() { events <- skillsChanged{} })
    case err := <-w.Errors:
        log.Printf("skills watcher: %v", err)
    case <-ctx.Done():
        return
    }
}
```

---

## 9. Starting the server in the background

The client starts `goatty server` when the socket is missing (task 2.4). It must
outlive the client's window:

```go
logf, _ := os.OpenFile(filepath.Join(stateDir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
cmd := exec.Command(os.Args[0], "server")
cmd.Stdout, cmd.Stderr = logf, logf
cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // own session: closing the window doesn't SIGHUP it
if err := cmd.Start(); err != nil {
    return err
}
cmd.Process.Release()
// then retry net.Dial for up to ~2 s
```

In the server, catch signals for a clean shutdown (task R.2):

```go
ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
defer stop()
```

`stateDir`: `$XDG_STATE_HOME/goatty` (default `~/.local/state/goatty`).

---

## 10. Hyprland: workspaces and silent windows

There's no Go package; GoaTTY runs `hyprctl` with `-j` (JSON) and decodes it.

✅ The struct below decodes `hyprctl clients -j` on **Hyprland v0.57.2**:

```go
type HyprClient struct {
    Address   string `json:"address"` // "0x560d…", for focuswindow
    PID       int    `json:"pid"`
    Title     string `json:"title"`
    Class     string `json:"class"`
    Workspace struct {
        ID   int    `json:"id"`   // only on normal workspaces
        Name string `json:"name"`
        Type string `json:"type"` // "normal" or "special" (scratchpads)
    } `json:"workspace"`
}

out, err := exec.Command("hyprctl", "clients", "-j").Output()
var clients []HyprClient
err = json.Unmarshal(out, &clients)
```

> Format note: on v0.57.2 a window's `workspace` is
> `{address, id, type, name}`, and **special** workspaces have **no `id`**.
> Skip `type == "special"`.

**Find the orchestrator's workspace** (task 3.7): match by **title**
(`goatty: <session>`, which the client sets through `tea.View.WindowTitle`), or
by **PID**: GoaTTY is the terminal, so Hyprland reports the GoaTTY window
process itself; compare with that window's `os.Getpid()`.

**Open a window there, without stealing focus** ⚠️ *(not run here, since it
opens a window; verify in task 3.7)*:

```go
rule := fmt.Sprintf("[workspace %d silent] goatty attach %s --sub %s", wsID, session, sub)
exec.Command("hyprctl", "dispatch", "exec", rule).Run()
```

**Focus a window** (when a notification is clicked):

```go
exec.Command("hyprctl", "dispatch", "focuswindow", "address:"+client.Address).Run()
```

Other useful reads: `hyprctl activeworkspace -j` (`id`, `name`) and
`hyprctl activewindow -j` (is the agent's window focused? then don't notify).

---

## 11. Notifications: `notify-send`

On Hyprland the notification daemon is swaync; `notify-send` (libnotify
v0.8.9) talks to it.

```go
exec.Command("notify-send",
    "-a", "GoaTTY",     // app name
    "-u", "normal",     // never "critical": swaync never auto-hides critical ones
    "-t", "10000",      // hide after 10 s
    "api-work · claude", "is waiting for approval",
).Start()
```

**Click to focus** (optional, task 6.7): `-A focus=Open` adds a button,
**implies `--wait`**, and prints `focus` on stdout when clicked. Run it in a
goroutine:

```go
go func() {
    out, err := exec.Command("notify-send", "-a", "GoaTTY", "-u", "normal", "-t", "10000",
        "-A", "focus=Open", title, body).Output()
    if err == nil && strings.TrimSpace(string(out)) == "focus" {
        exec.Command("hyprctl", "dispatch", "focuswindow", "address:"+addr).Run()
    }
}()
```

---

## 11a. gitleaks: redacting secrets (VISION §3.7)

`import "github.com/zricethezav/gitleaks/v8/detect"`

| API                                                           | What it does                                                                                     |
| ------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `detect.NewDetectorDefaultConfig() (*detect.Detector, error)` | a detector with gitleaks' default rules; build it once, it's slow to create                      |
| `d.DetectString(s) []report.Finding`                          | every secret found in `s`                                                                        |
| `report.Finding`                                              | `RuleID` (e.g. `github-pat`), `Secret` (the exact text), `StartLine`, `StartColumn`, `EndColumn` |

✅ Verified (v8.30.1): this printed
`export GITHUB_TOKEN=«redacted:github-pat» && curl -H "Authorization: Bearer x"`:

```go
d, err := detect.NewDetectorDefaultConfig()
if err != nil {
    return err
}
out := line
for _, f := range d.DetectString(line) {
    out = strings.ReplaceAll(out, f.Secret, "«redacted:"+f.RuleID+"»")
}
```

- The short `Bearer x` was **not** caught: gitleaks wants real-looking
  tokens. GoaTTY's own rules (auth headers, `--password=`, `user:pass@`,
  secret-named `NAME=value`) and the literal values of secret env vars run
  alongside it.
- Redact the text **before** it's written; never write and clean up later.
- Read a session's starting env from `/proc/<pid>/environ` (NUL-separated).
  It only shows the environment at start; values exported later come from
  the commands themselves (OSC 133 `C` marks).

---

## 12. Gotchas cheat sheet

| Symptom                                    | Cause                                         | Fix                                                                   |
| ------------------------------------------ | --------------------------------------------- | --------------------------------------------------------------------- |
| Waiting for `"$ "` never matches           | `term.String()` trims trailing spaces         | match `"$"`, or read `CellAt`                                         |
| Programs hang on start (vim, some prompts) | emulator replies never reach the PTY          | `go io.Copy(ptmx, term)` or `TakeResponses()` after `Write`           |
| Arrow keys broken in vim/less              | ignored application cursor mode               | check `term.ApplicationCursorKeys()` (`ESC O A`)                      |
| Keys do nothing in Claude Code/Codex       | the app enabled the kitty keyboard protocol   | `vt.EncodePaneKey` first, legacy second                               |
| `tput cols` wrong after resize             | resized the emulator or the PTY, not both     | `pty.Setsize` + `term.Resize` with the inner size                     |
| `yes` freezes the UI                       | redraw per write                              | mark dirty, redraw on a ~60 fps tick                                  |
| Scrollback missing for vim/htop output     | full-screen apps draw on the alternate screen | expected: alt-screen rows never enter scrollback                      |
| MCP tool "crashes" the agent's call        | returned a protocol error                     | return a Go `error` from the handler: it becomes `IsError: true`      |
| Data race in MCP handlers                  | touched sessions from an HTTP goroutine       | go through the event loop (§4.2)                                      |
| `listen unix …: address already in use`    | stale socket after a crash                    | `os.Remove(path)` before `Listen` (and check no server answers first) |
| Server dies when the window closes         | inherited the window's session                | `SysProcAttr{Setsid: true}`                                           |
| Skill edits not picked up                  | fsnotify isn't recursive                      | add every skill folder, and new ones on `Create`                      |
| A config typo silently ignored             | struct decoding ignores unknown keys          | `md.Undecoded()` (TOML), `KnownFields(true)` (YAML)                   |
| Notification stuck on screen               | `-u critical`                                 | `-u normal -t 10000`                                                  |
| No workspace id for a window               | it's on a special workspace (scratchpad)      | skip `workspace.type == "special"`                                    |
