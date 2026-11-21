# GoaTTY: the Charm API you'll actually use

A focused guide to **Bubble Tea**, **Bubbles**, **Lip Gloss** and **Glamour**
for GoaTTY, a terminal workspace that runs and manages coding agents. It covers
only the functions, types and components this project needs, each with what the
API does and a GoaTTY use case.

GoaTTY is its own terminal emulator; this guide covers **GoaTTY's own
screens** (session picker, skill picker, skills viewer, prompts, status line),
which are Bubble Tea programs drawn inside GoaTTY windows (VISION §3.1).
Terminals (PTY, emulator), the MCP server, the socket, config and skill files,
Hyprland and notifications are in [SERVER_API_GUIDE.md](SERVER_API_GUIDE.md).

Versions documented (read from the source with `go doc`, Nov 2026):

| Library    | Import                    | Version |
| ---------- | ------------------------- | ------- |
| Bubble Tea | `charm.land/bubbletea/v2` | v2.1.2  |
| Bubbles    | `charm.land/bubbles/v2`   | v2.2.1  |
| Lip Gloss  | `charm.land/lipgloss/v2`  | v2.1.1  |
| Glamour    | `charm.land/glamour/v2`   | v2.0.1  |

Sources: [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Bubbles](https://github.com/charmbracelet/bubbles) (and its `UPGRADE_GUIDE_V2.md`),
[Lip Gloss](https://github.com/charmbracelet/lipgloss),
[pkg.go.dev](https://pkg.go.dev/charm.land/bubbletea/v2). Look anything up
locally with `go doc charm.land/bubbletea/v2.Model` (add `-all` or `-src` for more).

---

## 0. What you need, and what you can skip

**Use:**

- **Bubble Tea:** `Model`, `Msg`, `Cmd`, `Program`, `View`, `KeyPressMsg`,
  `WindowSizeMsg`, `PasteMsg`, `BackgroundColorMsg`, `MouseClickMsg`, `Quit`,
  `Batch`, `Sequence`, `Tick`, `RequestBackgroundColor`, `Program.Send`
- **Bubbles:** `textarea` (prompt input), `viewport` (scrolling output and
  the skills viewer), `key` + `help` (keybindings and the help bar), `spinner`
  ("working" indicator), `list` (the session picker and the skill picker)
- **Lip Gloss:** `NewStyle`, `Color`, borders, padding, `Width`/`Height`,
  `Render`, `GetFrameSize`, `JoinHorizontal`/`JoinVertical`, `Place`,
  `lipgloss.Width`, `LightDark`
- **Glamour:** `NewTermRenderer`, `WithStandardStyle`, `WithWordWrap`,
  `Render` (skills viewer)

**Skip for now:** `table`, `tree`, `filepicker`, `paginator`, `progress`,
`timer`, `stopwatch`, `textinput` (`textarea` covers prompts), Lip Gloss
`Canvas`/`Compositor`/`Layer`, clipboard and terminal-query extras.

---

## 1. The model structure (the Elm Architecture)

Every Bubble Tea program is one loop:

```
          ┌──────────── Msg (key, resize, agent output, tick…) ────────────┐
          ▼                                                                │
   Update(msg) ──► new Model + Cmd ──► View() ──► screen       Cmd runs in a
          ▲                              │                     goroutine and
          └──────────────────────────────┴──── returns a Msg ──────────────┘
```

### `tea.Model`: the interface your app implements

```go
type Model interface {
    Init() Cmd                 // first call: return a command to run at start (or nil)
    Update(Msg) (Model, Cmd)   // handle one message, return the new state + optional command
    View() View                // render the current state (called after every Update)
}
```

- **Model** is your state: a plain struct (pane sizes, agent states, the
  sub-components). It is the *single source of truth*.
- **Update** is the only place state changes. You get a `Msg`, return the
  updated model and maybe a `Cmd`.
- **View** is a pure function of the model: no side effects and no I/O.
  It runs often.

### `tea.Msg`: "something happened"

`Msg` is an alias for `any` (technically `uv.Event`). Messages from the
runtime include `tea.KeyPressMsg` and `tea.WindowSizeMsg`. **You define your own
for app events:**

```go
type agentChunkMsg string           // a piece of streamed agent output
type agentDoneMsg struct{ err error } // the agent finished
```

Use a type switch in `Update` to tell them apart.

### `tea.Cmd`: "do this I/O, then tell me"

```go
type Cmd func() Msg
```

A `Cmd` is a function Bubble Tea runs **in its own goroutine**. Whatever `Msg`
it returns is fed back into `Update`. This is how you do anything slow (read a
PTY, call an API, wait) **without blocking the UI**. `nil` means "no command".

### ⚠️ The value-receiver rule (bit me while writing this guide)

Models use **value receivers**, so `Update` gets a *copy*. That's why it must
**return** the model. Changes are kept only if they're in the returned model.

`Init()` returns only a `Cmd`, **not** a model, so any change you make to `m`
inside `Init` is **thrown away**:

```go
// ❌ WRONG: Focus() mutates a copy; the textarea never gets focus, typing is ignored
func (m model) Init() tea.Cmd { return m.input.Focus() }

// ✅ RIGHT: set up state in the constructor, use Init only for commands
func newModel() model {
    ta := textarea.New()
    ta.Focus()
    return model{input: ta}
}
func (m model) Init() tea.Cmd { return textarea.Blink }
```

> Note: some v2 doc comments (e.g. on `tea.Tick`) still show
> `Init() (Model, Cmd)`. In v2.1.2 the real signature is `Init() Cmd`.

---

## 2. Bubble Tea API

### Starting the program

```go
p := tea.NewProgram(newModel())   // func NewProgram(model Model, opts ...ProgramOption) *Program
if _, err := p.Run(); err != nil { // Run blocks until quit; returns the final model
    fmt.Fprintln(os.Stderr, err)
    os.Exit(1)
}
```

- `Run()` sets up the terminal, sends the first `WindowSizeMsg`, loops until
  `tea.Quit`, then restores the terminal.
- Useful options: `tea.WithContext(ctx)` (cancel from outside) and
  `tea.WithFPS(n)` (cap the redraw rate; useful when agents stream fast).
  Testing options: `tea.WithInput`/`tea.WithOutput`/`tea.WithWindowSize`.

### `tea.View`: what `View()` returns (new in v2)

```go
type View struct {
    Content     string    // the rendered UI
    AltScreen   bool      // full-screen mode (v1 used WithAltScreen())
    WindowTitle string    // terminal tab title
    MouseMode   MouseMode // MouseModeNone / MouseModeCellMotion / MouseModeAllMotion
    Cursor      *Cursor   // real terminal cursor position/shape; nil = hidden
    ReportFocus bool      // receive tea.FocusMsg / tea.BlurMsg
    // also: OnMouse, BackgroundColor, ForegroundColor, ProgressBar, …
}
func NewView(s string) View
```

Terminal modes are **declared per frame** in the View, not set with options:

```go
func (m model) View() tea.View {
    v := tea.NewView(m.render())
    v.AltScreen = true                  // GoaTTY is a full-screen app
    v.WindowTitle = "GoaTTY"
    v.MouseMode = tea.MouseModeCellMotion // click a pane to focus it
    return v
}
```

### Keyboard: `tea.KeyPressMsg`

Key events are `tea.KeyPressMsg` (press) and `tea.KeyReleaseMsg` (release).
`tea.KeyMsg` is an interface that matches **both**, so in a `switch` use
`KeyPressMsg` unless you really want releases too.

```go
case tea.KeyPressMsg:
    switch msg.String() {    // short form: "ctrl+c", "enter", "tab", "a", "shift+up"
    case "ctrl+c":
        return m, tea.Quit
    }
```

For finer checks, `msg.Key()` returns a `tea.Key`:

| Field       | Meaning                                                          |
| ----------- | ---------------------------------------------------------------- |
| `Code rune` | the key: `tea.KeyEnter`, `tea.KeyTab`, `tea.KeyEscape`, or `'a'` |
| `Text`      | the printable text typed (empty for Enter, Tab, ctrl combos)     |
| `Mod`       | modifiers: `tea.ModCtrl`, `tea.ModAlt`, `tea.ModShift`           |

```go
k := msg.Key()
if k.Code == tea.KeyEnter && k.Mod == tea.ModAlt { /* alt+enter: newline */ }
```

In GoaTTY, prefer `key.Matches` from Bubbles (§3.3) over raw strings, so the
same bindings drive the help bar.

### Terminal size: `tea.WindowSizeMsg`

```go
type WindowSizeMsg struct{ Width, Height int }
```

Sent **once at startup and on every resize**. Store it and lay out the panes
from it. Until it arrives, the size is 0, so don't render size-dependent things yet.

```go
case tea.WindowSizeMsg:
    m.width, m.height = msg.Width, msg.Height
    m.resizePanes()
```

### Other messages GoaTTY needs

| Message                        | When                                                    | GoaTTY use                                                                   |
| ------------------------------ | ------------------------------------------------------- | ---------------------------------------------------------------------------- |
| `tea.PasteMsg{Content}`        | the user pastes text                                    | paste a long prompt in one go (`textarea` handles it if you forward the msg) |
| `tea.BackgroundColorMsg`       | after `tea.RequestBackgroundColor`                      | `msg.IsDark()` picks light/dark styles                                       |
| `tea.MouseClickMsg`            | click (needs `MouseMode`)                               | `msg.X`, `msg.Y` decide which pane gets focus                                |
| `tea.FocusMsg` / `tea.BlurMsg` | terminal window gains/loses focus (needs `ReportFocus`) | pause the spinners                                                           |
| `tea.QuitMsg`                  | program is quitting                                     | rarely needed                                                                |

### Built-in commands

| Command                      | What it does                                                           |
| ---------------------------- | ---------------------------------------------------------------------- |
| `tea.Quit`                   | exit cleanly (it is a `Cmd`: `return m, tea.Quit`)                     |
| `tea.Batch(cmds...)`         | run several commands **concurrently**; nil ones are ignored            |
| `tea.Sequence(cmds...)`      | run commands **one after another**, in order                           |
| `tea.Tick(d, fn)`            | wait `d`, then send `fn(time)`. **Once only**: return it again to loop |
| `tea.Every(d, fn)`           | like Tick but aligned to the system clock                              |
| `tea.ClearScreen`            | clear and redraw                                                       |
| `tea.RequestBackgroundColor` | ask the terminal; replies with `BackgroundColorMsg`                    |
| `tea.ExecProcess(cmd, fn)`   | suspend the TUI and run an interactive program (e.g. `$EDITOR`)        |

```go
// Poll agent status every second
type pollMsg time.Time
func poll() tea.Cmd {
    return tea.Tick(time.Second, func(t time.Time) tea.Msg { return pollMsg(t) })
}
// in Update:  case pollMsg: m.refreshStates(); return m, poll()   // re-arm the loop
```

```go
// Open the prompt in $EDITOR, come back when it closes
c := exec.Command(os.Getenv("EDITOR"), tmpFile)
return m, tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{err} })
```

### Getting data from goroutines into the UI

GoaTTY's agents produce output **outside** the event loop. There are two
patterns.

**A. Channel + "wait" command (keeps everything inside Update):**

```go
func waitFor(ch <-chan tea.Msg) tea.Cmd {
    return func() tea.Msg { return <-ch }  // blocks in a Cmd goroutine, not in the UI
}

// start:  go runAgent(prompt, m.stream); return m, waitFor(m.stream)
// then:
case agentChunkMsg:
    m.appendOutput(string(msg))
    return m, waitFor(m.stream)            // listen for the next chunk
```

**B. `Program.Send` (simplest when you hold the `*tea.Program`):**

```go
func (p *Program) Send(msg Msg) // safe from any goroutine; no-op after exit

p := tea.NewProgram(newModel())
go func() {
    for chunk := range agentOutput {
        p.Send(agentChunkMsg(chunk))
    }
}()
p.Run()
```

Use B for long-lived streams (one per pane/agent), and A when a single request
produces a bounded stream.
`p.Quit()` and `p.Kill()` stop the program from outside.

### Component messages: forward them

Bubbles components are also models. **Anything you don't handle, pass to the
components**, or they stop working (blink, scroll, typing):

```go
var cmd tea.Cmd
m.input, cmd = m.input.Update(msg)   // returns the concrete textarea.Model, not tea.Model
cmds = append(cmds, cmd)
m.output, cmd = m.output.Update(msg)
cmds = append(cmds, cmd)
return m, tea.Batch(cmds...)
```

---

## 3. Bubbles (only the six GoaTTY uses)

All v2 components: `New()` constructor, `Update(msg) (Model, tea.Cmd)`,
`View() string`. Sizes use **setters/getters** (`SetWidth(w)` / `Width()`), not
the exported fields from v1.

### 3.1 `textarea`: the prompt box

`import "charm.land/bubbles/v2/textarea"`

| API                                                                       | What it does                            |
| ------------------------------------------------------------------------- | --------------------------------------- |
| `textarea.New()`                                                          | new multi-line input                    |
| `.Focus() tea.Cmd` / `.Blur()`                                            | only a focused textarea accepts keys    |
| `.Value() string`                                                         | the current text                        |
| `.SetValue(s)` / `.Reset()`                                               | replace / clear the text                |
| `.InsertString(s)`                                                        | insert at the cursor (e.g. a file path) |
| `.SetWidth(w)` / `.SetHeight(h)`                                          | size (call on every resize)             |
| `.Placeholder`, `.Prompt`, `.ShowLineNumbers`, `.CharLimit`, `.MaxHeight` | fields to configure                     |
| `textarea.Blink`                                                          | command that starts the cursor blinking |

```go
ta := textarea.New()
ta.Placeholder = "Ask the agent…"
ta.ShowLineNumbers = false
ta.SetHeight(3)
ta.Focus()

// on submit:
prompt := strings.TrimSpace(m.input.Value())
m.input.Reset()
```

Enter inserts a newline by default, so bind **send** to another key (e.g.
`ctrl+s`) or intercept `enter` **before** forwarding the key to the textarea.

### 3.2 `viewport`: scrolling agent output

`import "charm.land/bubbles/v2/viewport"`

| API                                                                                         | What it does                                 |
| ------------------------------------------------------------------------------------------- | -------------------------------------------- |
| `viewport.New(viewport.WithWidth(w), viewport.WithHeight(h))` or `viewport.New()` + setters | create                                       |
| `.SetContent(s)`                                                                            | replace the whole text                       |
| `.GotoBottom()` / `.GotoTop()`                                                              | jump (use GotoBottom for "follow output")    |
| `.AtBottom() bool`                                                                          | is the user already at the end?              |
| `.ScrollUp(n)` / `.ScrollDown(n)` / `.PageUp()` / `.HalfPageDown()`                         | manual scrolling                             |
| `.SetWidth(w)` / `.SetHeight(h)`                                                            | size                                         |
| `.SoftWrap`, `.MouseWheelEnabled`                                                           | wrap long lines; scroll with the mouse wheel |
| `.TotalLineCount()`, `.ScrollPercent()`                                                     | for a scroll indicator                       |

**Follow-the-output pattern**: only auto-scroll if the user hasn't scrolled up:

```go
case agentChunkMsg:
    follow := m.output.AtBottom()
    m.log.WriteString(string(msg))      // m.log is a *strings.Builder (see §8)
    m.output.SetContent(m.log.String())
    if follow {
        m.output.GotoBottom()
    }
```

The viewport handles arrow keys, PgUp/PgDn and the wheel in its own `Update`,
as long as you forward messages to it.

### 3.3 `key`: keybindings

`import "charm.land/bubbles/v2/key"`

| API                                                                      | What it does                           |
| ------------------------------------------------------------------------ | -------------------------------------- |
| `key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "send"))` | define a binding                       |
| `key.Matches(msg, b1, b2…) bool`                                         | does this key event match any binding? |
| `b.SetEnabled(false)` / `b.Enabled()`                                    | disable it (also hides it in help)     |
| `b.SetKeys(...)`                                                         | rebind at runtime (config file)        |

```go
type keyMap struct{ Send, Quit, NextPane, Split key.Binding }

var keys = keyMap{
    Send:     key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "send")),
    Quit:     key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
    NextPane: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next pane")),
    Split:    key.NewBinding(key.WithKeys("ctrl+n"), key.WithHelp("ctrl+n", "new agent")),
}

case tea.KeyPressMsg:
    switch {
    case key.Matches(msg, keys.Quit):
        return m, tea.Quit
    case key.Matches(msg, keys.NextPane):
        m.focus = (m.focus + 1) % len(m.panes)
    }
```

Disable `Send` while an agent is working: `keys.Send.SetEnabled(m.state != stateWorking)`.

### 3.4 `help`: the keybinding bar

`import "charm.land/bubbles/v2/help"`

Your `keyMap` implements `help.KeyMap`:

```go
func (k keyMap) ShortHelp() []key.Binding  { return []key.Binding{k.Send, k.NextPane, k.Quit} }
func (k keyMap) FullHelp() [][]key.Binding { return [][]key.Binding{{k.Send, k.Split}, {k.NextPane, k.Quit}} }
```

| API                                    | What it does                                              |
| -------------------------------------- | --------------------------------------------------------- |
| `help.New()`                           | new help model                                            |
| `.View(keys) string`                   | renders `ShortHelp`, or `FullHelp` when `.ShowAll = true` |
| `.SetWidth(w)`                         | truncates to fit                                          |
| `.Styles = help.DefaultStyles(isDark)` | light/dark styles (v2 doesn't auto-detect)                |

Toggle full help with `?`: `m.help.ShowAll = !m.help.ShowAll`.

### 3.5 `spinner`: "agent is working"

`import "charm.land/bubbles/v2/spinner"`

| API                                                                    | What it does                           |
| ---------------------------------------------------------------------- | -------------------------------------- |
| `spinner.New(spinner.WithSpinner(spinner.Dot), spinner.WithStyle(st))` | create                                 |
| `.Tick` (a `tea.Cmd`)                                                  | start animating                        |
| `.Update(msg)` on `spinner.TickMsg`                                    | advance a frame; returns the next tick |
| `.View()`                                                              | current frame                          |

Styles include `Line`, `Dot`, `MiniDot`, `Jump`, `Pulse`, `Points`, `Globe`,
`Moon`, `Meter` and `Ellipsis`.

```go
// start when the agent starts working:
return m, m.spin.Tick
// keep it going only while working; returning nil stops the loop:
case spinner.TickMsg:
    if m.state != stateWorking {
        return m, nil
    }
    var cmd tea.Cmd
    m.spin, cmd = m.spin.Update(msg)
    return m, cmd
```

With several agent panes, give each its own spinner. `TickMsg` carries an ID, and
each spinner ignores ticks that aren't its own.

### 3.6 `list`: the session picker and the skill picker

`import "charm.land/bubbles/v2/list"`

A scrollable, filterable list. GoaTTY uses it twice: the session picker
(*"Which session do you want to resume?"*, VISION task 3.2) and the
multi-select skill picker (task 7.5).

| API | What it does |
| --- | ------------ |
| `list.Item` interface: `FilterValue() string` | what typing `/` filters on |
| `list.DefaultItem`: `Item` + `Title()` + `Description()` | the two lines the default delegate draws |
| `list.New(items, list.NewDefaultDelegate(), w, h)` | create |
| `l.Title = "…"` | the header line |
| `l.SelectedItem() Item` / `l.Index() int` | the highlighted row |
| `l.Items()` / `l.SetItems(items) tea.Cmd` | read / replace all rows |
| `l.SetItem(i, item) tea.Cmd` | replace one row (toggle a checkbox) |
| `l.SetSize(w, h)` | size (call on every resize) |
| `l.SettingFilter() bool` | the user is typing in the filter box |
| `l.SetFilteringEnabled`, `SetShowHelp`, `SetShowStatusBar`, `SetShowTitle` | trim the chrome (compact mode) |
| `l.Styles = list.DefaultStyles(isDark)` | light/dark styles |

**Two rules:** forward unhandled messages to `l.Update`, and **don't
intercept keys while `l.SettingFilter()` is true**, or the user can't type a
filter containing `j`, `k` or a space.

✅ The multi-select skill picker. Driven headlessly with the keys
<kbd>j</kbd> <kbd>space</kbd> <kbd>enter</kbd> (`tea.WithInput`), it returned
`[bubbletea lipgloss-layout]`:

```go
type skillItem struct {
    name, desc string
    checked    bool
}

func (i skillItem) Title() string {
    if i.checked {
        return "[x] " + i.name
    }
    return "[ ] " + i.name
}
func (i skillItem) Description() string { return i.desc }
func (i skillItem) FilterValue() string { return i.name }

type skillPicker struct {
    list     list.Model
    selected []string
}

func newSkillPicker(subtag string, items []list.Item) skillPicker {
    l := list.New(items, list.NewDefaultDelegate(), 60, 14)
    l.Title = "Which skills should this agent load? (" + subtag + ")"
    return skillPicker{list: l}
}

func (m skillPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.WindowSizeMsg:
        m.list.SetSize(msg.Width, msg.Height)
    case tea.KeyPressMsg:
        if m.list.SettingFilter() {
            break // typing a filter: the list gets every key
        }
        switch msg.String() {
        case "space": // in v2 the space bar is "space", not " "
            if it, ok := m.list.SelectedItem().(skillItem); ok {
                it.checked = !it.checked
                return m, m.list.SetItem(m.list.Index(), it)
            }
        case "enter":
            for _, li := range m.list.Items() {
                if it := li.(skillItem); it.checked {
                    m.selected = append(m.selected, it.name)
                }
            }
            return m, tea.Quit
        }
    }
    var cmd tea.Cmd
    m.list, cmd = m.list.Update(msg)
    return m, cmd
}
```

**The session picker** uses the same pieces: one item per session, with the
tree drawn into `Title()` (`★ api-work`, `  ├ ◆ ui-builder`) and a
`selectable bool` field; on `enter`, ignore rows that aren't selectable (the
specialists come with their orchestrator).

> Testing tip: `tea.NewProgram(m, tea.WithInput(strings.NewReader("j \r")),
> tea.WithOutput(io.Discard), tea.WithWindowSize(80, 20))`, then inspect the
> model `Run()` returns. That's how the picker above was checked.

---

## 4. Lip Gloss: styling and layout

`import "charm.land/lipgloss/v2"`

### Styles

A `Style` is an **immutable value**: every method returns a new copy, so you
can define base styles once and derive from them.

```go
var (
    pane = lipgloss.NewStyle().
        Border(lipgloss.RoundedBorder()).
        BorderForeground(lipgloss.Color("240")).   // dim when not focused
        Padding(0, 1)

    focusedPane = pane.BorderForeground(lipgloss.Color("63")) // derived copy, purple

    statusBar = lipgloss.NewStyle().
        Foreground(lipgloss.Color("#FAFAFA")).
        Background(lipgloss.Color("#7D56F4")).
        Bold(true).
        Padding(0, 1)
)

out := focusedPane.Width(40).Height(10).Render(content)  // Render(strs ...string) string
```

| Method group | Methods                                                                                                                                                               |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Color        | `Foreground(c)`, `Background(c)`, with `lipgloss.Color("63")` (ANSI 256) or `lipgloss.Color("#7D56F4")` (hex)                                                         |
| Text         | `Bold`, `Italic`, `Faint`, `Underline`, `Reverse`, `Strikethrough`                                                                                                    |
| Box          | `Padding(v, h)` / `Padding(t, r, b, l)`, `Margin(...)`, `Width(n)`, `Height(n)`, `MaxWidth(n)`, `MaxHeight(n)`                                                        |
| Border       | `Border(lipgloss.RoundedBorder())`, `NormalBorder()`, `ThickBorder()`, `DoubleBorder()`, `HiddenBorder()`; `BorderForeground(c)`; `BorderTop(false)` to drop one side |
| Alignment    | `Align(lipgloss.Center)`, `AlignVertical(lipgloss.Bottom)`                                                                                                            |
| Measuring    | `GetFrameSize() (x, y int)`: border + padding + margin, used to size content inside a box                                                                             |
| Output       | `Render(s...) string`                                                                                                                                                 |

**`GetFrameSize` is the key to correct pane sizes.** Subtract the frame from the
space you give a component, or the borders push the layout off-screen:

```go
fx, fy := pane.GetFrameSize()
m.output.SetWidth(paneWidth - fx)
m.output.SetHeight(paneHeight - fy)
```

### Layout functions

| Function                                      | What it does                                                                                      | GoaTTY use                              |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------- | --------------------------------------- |
| `lipgloss.JoinHorizontal(pos, a, b, …)`       | put blocks side by side; `pos` aligns them vertically (`Top`/`Center`/`Bottom`)                   | panes left/right                        |
| `lipgloss.JoinVertical(pos, a, b, …)`         | stack blocks; `pos` aligns horizontally (`Left`/`Center`/`Right`)                                 | output / input / status bar             |
| `lipgloss.Place(w, h, hPos, vPos, s)`         | center (or align) `s` in a `w×h` box                                                              | "no agents yet" splash, dialogs         |
| `lipgloss.PlaceHorizontal(w, pos, s)`         | align in a width                                                                                  | right-align the clock in the status bar |
| `lipgloss.Width(s)` / `Height(s)` / `Size(s)` | **visible** size of a rendered string, ignoring ANSI codes and counting wide characters correctly | always use these, never `len()`         |

`Position` is a float: `0` is left/top, `0.5` is center and `1` is right/bottom.
The constants `lipgloss.Left`, `Center`, `Right`, `Top` and `Bottom` name them.

```go
// Two agent panes side by side, status bar below
left  := focusedPane.Width(m.width/2 - 2).Render(m.panes[0].View())
right := pane.Width(m.width/2 - 2).Render(m.panes[1].View())
ui := lipgloss.JoinVertical(lipgloss.Left,
    lipgloss.JoinHorizontal(lipgloss.Top, left, right),
    statusBar.Width(m.width).Render("2 agents • 1 working"),
)
```

```go
// Status bar with left and right parts
leftPart  := statusBar.Render("GoaTTY")
rightPart := statusBar.Render(time.Now().Format("15:04"))
gap := m.width - lipgloss.Width(leftPart) - lipgloss.Width(rightPart)
bar := leftPart + strings.Repeat(" ", max(gap, 0)) + rightPart
```

### Light and dark terminals

v2 removed `AdaptiveColor`, so pick colors yourself from the background:

```go
func (m model) Init() tea.Cmd { return tea.RequestBackgroundColor }

case tea.BackgroundColorMsg:
    ld := lipgloss.LightDark(msg.IsDark())       // returns func(light, dark color.Color) color.Color
    m.accent = ld(lipgloss.Color("#5A3FC0"), lipgloss.Color("#9D7CFF"))
    m.help.Styles = help.DefaultStyles(msg.IsDark())
```

---

## 5. GoaTTY recipes

### Agent state in the model

```go
type agentState int

const (
    stateIdle agentState = iota
    stateWorking
    stateBlocked
)

type agentPane struct {
    name   string
    state  agentState
    output viewport.Model
    log    *strings.Builder   // pointer! see the gotcha in §8
    spin   spinner.Model
}

type model struct {
    width, height int
    panes         []agentPane
    focus         int            // index of the focused pane
    input         textarea.Model
    help          help.Model
}
```

### Route keys to the focused pane

```go
case tea.KeyPressMsg:
    if key.Matches(msg, keys.NextPane) {
        m.focus = (m.focus + 1) % len(m.panes)
        return m, nil
    }
    p := &m.panes[m.focus]
    var cmd tea.Cmd
    p.output, cmd = p.output.Update(msg)   // only the focused pane scrolls
    return m, cmd
```

### Focus a pane by clicking

```go
// View: v.MouseMode = tea.MouseModeCellMotion
case tea.MouseClickMsg:
    paneW := m.width / len(m.panes)
    m.focus = min(msg.X/paneW, len(m.panes)-1)
```

### Messages from many agents

Tag each message with its pane, so `Update` knows where it goes:

```go
type agentChunkMsg struct {
    pane int
    text string
}

// one goroutine per agent:
go func(i int) {
    for chunk := range agents[i].Output {
        p.Send(agentChunkMsg{pane: i, text: chunk})
    }
}(i)
```

---

## 6. Full working skeleton

This compiles against the versions above and was **run in a real terminal**:
typing, `ctrl+s` to send, streamed output, spinner while working, and `ctrl+c`
to quit (exit 0). It uses a fake agent; replace `fakeAgent` with a real
process.

```go
package main

import (
    "fmt"
    "os"
    "strings"
    "time"

    "charm.land/bubbles/v2/help"
    "charm.land/bubbles/v2/key"
    "charm.land/bubbles/v2/spinner"
    "charm.land/bubbles/v2/textarea"
    "charm.land/bubbles/v2/viewport"
    tea "charm.land/bubbletea/v2"
    "charm.land/lipgloss/v2"
)

type agentState int

const (
    stateIdle agentState = iota
    stateWorking
    stateBlocked
)

func (s agentState) String() string {
    return [...]string{"idle", "working", "blocked"}[s]
}

// Messages: the only way data enters Update.
type agentChunkMsg string // a piece of streamed agent output
type agentDoneMsg struct{ err error }

type keyMap struct {
    Send, Quit, NextPane key.Binding
}

func (k keyMap) ShortHelp() []key.Binding  { return []key.Binding{k.Send, k.NextPane, k.Quit} }
func (k keyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.ShortHelp()} }

var keys = keyMap{
    Send:     key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "send")),
    Quit:     key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit")),
    NextPane: key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next pane")),
}

type model struct {
    width, height int
    output        viewport.Model
    input         textarea.Model
    spin          spinner.Model
    help          help.Model
    state         agentState
    log           *strings.Builder // pointer: the model is copied on every Update
    stream        chan tea.Msg
}

var (
    paneStyle   = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("63"))
    statusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FAFAFA")).Background(lipgloss.Color("#7D56F4")).Padding(0, 1)
)

func newModel() model {
    ta := textarea.New()
    ta.Placeholder = "Ask the agent…"
    ta.ShowLineNumbers = false
    ta.SetHeight(3)
    ta.Focus() // focus HERE: changes made in Init are lost (value receiver)
    return model{
        output: viewport.New(),
        input:  ta,
        spin:   spinner.New(spinner.WithSpinner(spinner.Dot)),
        help:   help.New(),
        log:    &strings.Builder{},
    }
}

func (m model) Init() tea.Cmd {
    return tea.Batch(textarea.Blink, tea.RequestBackgroundColor)
}

// fakeAgent streams chunks into a channel; a real one would read a PTY.
func fakeAgent(prompt string, out chan<- tea.Msg) {
    for _, w := range strings.Fields("echo: " + prompt) {
        time.Sleep(150 * time.Millisecond)
        out <- agentChunkMsg(w + " ")
    }
    out <- agentDoneMsg{}
}

// waitFor turns "receive one message from the channel" into a Cmd.
func waitFor(ch <-chan tea.Msg) tea.Cmd {
    return func() tea.Msg { return <-ch }
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    var cmds []tea.Cmd
    switch msg := msg.(type) {
    case tea.WindowSizeMsg:
        m.width, m.height = msg.Width, msg.Height
        frameW, frameH := paneStyle.GetFrameSize()
        m.input.SetWidth(msg.Width - frameW)
        m.output.SetWidth(msg.Width - frameW)
        m.output.SetHeight(msg.Height - frameH*2 - m.input.Height() - 2)
        m.help.SetWidth(msg.Width)
    case tea.BackgroundColorMsg:
        m.help.Styles = help.DefaultStyles(msg.IsDark())
    case tea.KeyPressMsg:
        switch {
        case key.Matches(msg, keys.Quit):
            return m, tea.Quit
        case key.Matches(msg, keys.Send):
            prompt := strings.TrimSpace(m.input.Value())
            if prompt == "" || m.state == stateWorking {
                return m, nil
            }
            m.input.Reset()
            m.log.WriteString("> " + prompt + "\n")
            m.output.SetContent(m.log.String())
            m.state = stateWorking
            m.stream = make(chan tea.Msg)
            go fakeAgent(prompt, m.stream)
            return m, tea.Batch(waitFor(m.stream), m.spin.Tick)
        }
    case agentChunkMsg:
        m.log.WriteString(string(msg))
        m.output.SetContent(m.log.String())
        m.output.GotoBottom()
        return m, waitFor(m.stream) // keep listening
    case agentDoneMsg:
        m.log.WriteString("\n")
        m.state = stateIdle
        return m, nil
    case spinner.TickMsg:
        if m.state != stateWorking {
            return m, nil // stop the spinner loop
        }
        var cmd tea.Cmd
        m.spin, cmd = m.spin.Update(msg)
        return m, cmd
    }
    var cmd tea.Cmd
    m.input, cmd = m.input.Update(msg)
    cmds = append(cmds, cmd)
    m.output, cmd = m.output.Update(msg)
    cmds = append(cmds, cmd)
    return m, tea.Batch(cmds...)
}

func (m model) View() tea.View {
    status := m.state.String()
    if m.state == stateWorking {
        status = m.spin.View() + " " + status
    }
    ui := lipgloss.JoinVertical(lipgloss.Left,
        paneStyle.Render(m.output.View()),
        paneStyle.Render(m.input.View()),
        statusStyle.Render("agent: "+status),
        m.help.View(keys),
    )
    v := tea.NewView(ui)
    v.AltScreen = true
    v.WindowTitle = "GoaTTY"
    return v
}

func main() {
    if _, err := tea.NewProgram(newModel()).Run(); err != nil {
        fmt.Fprintln(os.Stderr, "error:", err)
        os.Exit(1)
    }
}
```

To try it: `go get charm.land/bubbles/v2` (the project doesn't depend on Bubbles
yet), then paste it into `cmd/goatty/main.go`.

> Why `*strings.Builder` and not `strings.Builder`? The model is copied on
> every `Update`, and Go **panics** when a non-empty `strings.Builder` is copied
> and written to (`illegal use of non-zero Builder copied by value`). The first
> draft of this skeleton had exactly that bug. The same applies to anything that
> must not be copied (`sync.Mutex`, `bytes.Buffer` you share): keep a pointer
> in the model.

---

## 7. Glamour: rendering skills (Markdown)

`import "charm.land/glamour/v2"`

The skills viewer shows `SKILL.md` and `SPECIALIST.md` files as styled
Markdown inside a `viewport`.

| API | What it does |
| --- | ------------ |
| `glamour.NewTermRenderer(opts...) (*TermRenderer, error)` | a renderer |
| `glamour.WithStandardStyle("dark")` | built-in style: `dark`, `light`, `notty`, `ascii`, `dracula`, `tokyo-night`, `pink` |
| `glamour.WithWordWrap(width)` | wrap at the viewport's width |
| `r.Render(markdown) (string, error)` | the styled text |

✅ Rendered a heading and bold text at width 60:

```go
func renderSkill(md string, width int, dark bool) tea.Cmd {
    return func() tea.Msg { // rendering is slow-ish: do it in a Cmd, not in View
        style := "light"
        if dark {
            style = "dark"
        }
        r, err := glamour.NewTermRenderer(glamour.WithStandardStyle(style), glamour.WithWordWrap(width))
        if err != nil {
            return skillRenderedMsg{err: err}
        }
        out, err := r.Render(md)
        return skillRenderedMsg{text: out, err: err}
    }
}

// in Update:
case skillRenderedMsg:
    m.viewer.SetContent(msg.text) // a viewport.Model
```

- Pass only the Markdown **body** (strip the YAML frontmatter first; the
  splitter is in SERVER_API_GUIDE §7).
- Re-render on `tea.WindowSizeMsg` (the wrap width changed) and on
  `tea.BackgroundColorMsg` (dark/light); cache the result per width.

The terminal side (PTY, emulator, keys, OSC 133, snapshots) is in
[SERVER_API_GUIDE.md](SERVER_API_GUIDE.md).

---

## 8. Gotchas cheat sheet

| Symptom                                                  | Cause                                                                                          | Fix                                                           |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| `have View() string, want View() tea.View`               | v1 code                                                                                        | `func (m model) View() tea.View { return tea.NewView(s) }`    |
| Typing does nothing                                      | textarea not focused, or focused inside `Init`                                                 | `ta.Focus()` in the constructor; forward msgs to the textarea |
| Component frozen (no blink/scroll)                       | message not forwarded                                                                          | `m.x, cmd = m.x.Update(msg)` for unhandled msgs               |
| Spinner/tick runs once                                   | `Tick` is one-shot                                                                             | return the tick command again from `Update`                   |
| Keys fire on release too                                 | `tea.KeyMsg` matches press **and** release (releases arrive when keyboard enhancements are on) | match `tea.KeyPressMsg`                                       |
| Layout overflows by 2 columns                            | forgot borders/padding                                                                         | subtract `style.GetFrameSize()`                               |
| Box misaligned with accents/emoji                        | `len()` counts bytes                                                                           | `lipgloss.Width(s)`                                           |
| UI freezes                                               | blocking work in `Update`                                                                      | move it into a `tea.Cmd` or goroutine + `p.Send`              |
| `vp.Width = 80` doesn't compile                          | v2 uses setters                                                                                | `vp.SetWidth(80)`, `vp.Width()`                               |
| Panic: `illegal use of non-zero Builder copied by value` | `strings.Builder` (or a mutex) stored by value in a model that gets copied                     | store a pointer: `log *strings.Builder`                       |
| Can't type `j`/space in the list filter | intercepting keys while filtering | skip your key handling when `l.SettingFilter()` |
| Space bar does nothing | matched `" "` | in v2 the key string is `"space"` |
| No alt screen                                            | v2 removed `tea.WithAltScreen()`                                                               | `v.AltScreen = true` in `View`                                |
