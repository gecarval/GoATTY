# GoaTTY: the window-side APIs

How a GoaTTY window is built: a native Wayland window drawn with **Gio**, which
turns a `grid.Screen` into pixels, turns keys and the mouse into input for the
terminal, and draws GoaTTY's own UI (menus, dialogs, prompts, tabs, the status
line) as overlays. The last section covers **Bubble Tea** (Charm), which
GoaTTY uses only for screens that run in-process as a terminal program.

Everything behind the socket (PTY, emulator, protocol, MCP) is in
[SERVER_API_GUIDE.md](SERVER_API_GUIDE.md); the build order is in
[LEARNING.md](LEARNING.md).

| Library                    | Import                    | Version |
| -------------------------- | ------------------------- | ------- |
| Gio                        | `gioui.org`               | v0.10.3 |
| fixed-point text metrics   | `golang.org/x/image/math/fixed` | v0.26.0 |
| Bubble Tea (in-process screens) | `charm.land/bubbletea/v2` | v2.1.2 |
| Lip Gloss (their layout)   | `charm.land/lipgloss/v2`  | v2.1.1  |

Look anything up locally with `go doc gioui.org/app.Window` (add `-all` or
`-src`). Gio's own examples live at `gioui.org/example`.

---

## 0. What the window package needs from Gio

| Package                   | Used for                                                                 |
| ------------------------- | ------------------------------------------------------------------------ |
| `gioui.org/app`           | the window, its events, `app.Main`, `app.ID` (the Wayland class)         |
| `gioui.org/op`            | the operation list a frame is made of; offsets, transforms               |
| `gioui.org/op/clip`       | shapes: `Rect`, `RRect`, `Path`, `Stroke`, `Outline`                     |
| `gioui.org/op/paint`      | colours and images: `ColorOp`, `PaintOp`, `ImageOp`, `FillShape`         |
| `gioui.org/text`, `font`  | the shaper (shaping, fallback, ligatures, emoji bitmaps), font faces     |
| `gioui.org/io/key`        | key presses, typed text, focus                                           |
| `gioui.org/io/pointer`    | the mouse: press, drag, release, scroll                                  |
| `gioui.org/io/clipboard`, `io/transfer` | the Wayland clipboard                                      |
| `gioui.org/io/system`     | `ActionClose`                                                            |
| `gioui.org/gpu/headless`  | rendering to an image in tests                                           |

The window never imports the emulator. It draws whatever implements
`window.Terminal`:

```go
type Terminal interface {
    Screen() *grid.Screen       // the picture; the window only reads it
    SetNotify(fn func())        // called when the screen may have changed; must not block
    Key(k input.Key)
    Paste(text string)          // the terminal makes it safe
    Mouse(m input.Mouse) bool   // true when the program took it
    Resize(cols, rows int)
    ScrollBy(lines int)
    ScrollTo(lines int)
    Text(a, b input.Pos) string // selection copy
    Done() <-chan struct{}      // closed when the program ended
    Close()
}
```

Two implementations: `client.Remote` (a session in the server, the normal
case) and `window.Local` (an in-process source, for `goatty page` and tests).
Optional extras are separate small interfaces the window checks with a type
assertion: `CellSizer` (wants the cell's pixel size, for images),
`PictureSource` (serves image pixels by id), `FontSizer` (the session owns the
font size).

---

## 1. The window and its loop

```go
func main() {
    app.ID = "goatty" // the Wayland app id: Hyprland matches it as class:goatty
    go func() {
        err := run()
        if err != nil {
            log.Print(err)
        }
        os.Exit(0)
    }()
    app.Main() // must own the main goroutine
}

func run() error {
    w := new(app.Window)
    w.Option(app.Title("goatty: A1"), app.Size(unit.Dp(900), unit.Dp(560)))
    var ops op.Ops
    for {
        switch e := w.Event().(type) {
        case app.DestroyEvent:
            return e.Err
        case app.FrameEvent:
            gtx := app.NewContext(&ops, e)
            draw(gtx)         // handle input, then add drawing ops
            e.Frame(gtx.Ops)  // hand the frame to the GPU
        }
    }
}
```

| API                                 | What it does                                                            |
| ----------------------------------- | ----------------------------------------------------------------------- |
| `w.Event()`                         | blocks for the next event; **the loop must keep draining it**           |
| `app.FrameEvent{Size, Metric, …}`   | time to draw; `e.Frame(ops)` presents                                   |
| `app.DestroyEvent{Err}`             | the window is gone; `Err` is set when it failed, not when closed        |
| `w.Invalidate()`                    | ask for a frame; safe from any goroutine                                |
| `w.Option(app.Title(s))`            | change the title (from the loop)                                        |
| `w.Perform(system.ActionClose)`     | close it                                                                |
| `app.NewContext(&ops, e)`           | a `layout.Context`: ops, metric, constraints, `gtx.Event(filters…)`    |

**Redraw on demand.** Gio draws only when asked. The terminal's notify
function calls `Invalidate`, throttled to 60 frames a second; a cursor blink
ticker (530 ms) invalidates while focused. Nothing redraws in a loop.

**Talk to the loop through tasks.** Other goroutines (the socket reader, the
controller) never touch window state. They post a function, and the loop
runs it before its next frame, the same event-loop pattern as the server's:

```go
// post runs fn on the loop before its next frame. Any goroutine.
func (ww *win) post(fn func(*win)) {
    ww.tasksMu.Lock()
    ww.tasks = append(ww.tasks, fn)
    ww.tasksMu.Unlock()
    ww.gw().Invalidate()
}

// the public API is a one-liner per action
func (w *Window) ShowMenu(m *Menu) { w.ww.post(func(ww *win) { ww.openMenu(m) }) }

// in the loop, on FrameEvent: ww.runTasks(), then draw
```

Status messages, dialogs, menus and prompts all arrive this way. A new
terminal (`SetTerminal`, when switching sessions) is the one exception: it is
an `atomic.Pointer`, because the goroutine watching the old terminal must see
that a replacement is on its way. **Order matters when
switching:** install the new terminal first, then release the old one, so the
window never sees "terminal ended" in between.

---

## 2. Drawing: ops, clips and paint

A frame is a list of operations. Each `Push` returns a stack value you `Pop`.

```go
func fillRect(ops *op.Ops, r image.Rectangle, c color.NRGBA) {
    defer clip.Rect(r).Push(ops).Pop()
    paint.ColorOp{Color: c}.Add(ops)
    paint.PaintOp{}.Add(ops)
}

// rounded box (overlays, tabs)
paint.FillShape(ops, bg, clip.RRect{Rect: r, NE: rad, NW: rad, SE: rad, SW: rad}.Op(ops))

// an outline (an overlay's border, a beam cursor)
paint.FillShape(ops, fg, clip.Stroke{Path: rrect.Path(ops), Width: 1}.Op())

// move what follows
defer op.Offset(image.Pt(x, y)).Push(ops).Pop()
```

**One frame, in order** (`frame`):

1. measure the cell size for the current font size (§3) and compute columns
   and rows: `(width − 2·padding) / cellW` and `(height − top − padding −
   one status row) / cellH`; on change, `SetCellSize` and `Resize`;
2. handle input events (§6), then read `Screen()` again (input may have
   scrolled);
3. paint the background, register the window's input area
   (`event.Op(ops, tag)` inside a full-window clip), ask for focus once
   (`key.FocusCmd`);
4. tabs, if any; cells (backgrounds, then text runs, decorations, cursor);
   pictures; the status line;
5. one overlay on top: the dialog, else a prompt, else a menu.

**Cells:** for each row, paint runs of equal background first, then group
cells with the same style into text runs (§3). Selected cells swap to the
selection colour. Wide characters occupy two cells (`Wide` then `Cont`).
Cursor shapes: block (inverted cell), beam (2 px bar), underline; hollow block
when the window isn't focused.

---

## 3. Text: faces, fallback, metrics, runs

```go
sh := text.NewShaper(text.WithCollection(gofont.Collection()))
f := font.Font{Typeface: "FiraCode Nerd Font Mono, Noto Color Emoji, Noto Sans Symbols 2, Noto Sans CJK JP, DejaVu Sans Mono, Go Mono"}
bold := f
bold.Weight = font.Bold
```

- **The `Typeface` is a list.** Gio's shaper loads system fonts and falls back
  along the list per character: the terminal font, the emoji font, symbol and
  CJK fonts, Go Mono last. Bold and italic are the same list with `Weight` and
  `Style` set.
- **Resolve the family once** with `fc-match -f '%{family[0]}' <name>`, so a
  configured name like `monospace` becomes a real family.

**Cell metrics** come from shaping `"M"`:

```go
sh.LayoutString(text.Parameters{Font: f, PxPerEm: pxPerEm, MaxWidth: 1 << 20, MaxLines: 1}, "M")
g, _ := sh.NextGlyph()
for _, more := sh.NextGlyph(); more; _, more = sh.NextGlyph() {} // drain
cellW := g.Advance.Ceil()
baseline := g.Ascent.Ceil()
cellH := baseline + g.Descent.Ceil()
```

`pxPerEm` is points × 96/72 × `gtx.Metric.PxPerSp`, as `fixed.Int26_6`.

**Drawing a run on the grid.** Shape the whole run (that is what makes
ligatures like `->` join), then pin each glyph **cluster** to its cell's
column, so a fallback glyph of another width can't push the rest of the row
off the grid:

```go
sh.LayoutString(text.Parameters{Font: face, PxPerEm: px, MaxWidth: 1 << 24, MaxLines: 1}, run)
gs, runeIdx, start := gs[:0], 0, 0
for g, ok := sh.NextGlyph(); ok; g, ok = sh.NextGlyph() {
    gs = append(gs, g)
    if g.Flags&text.FlagClusterBreak == 0 {
        continue
    }
    col := cols[runeIdx] // the column of this cluster's first rune
    base := gs[start].X
    for i := start; i < len(gs); i++ {
        gs[i].X = fixed.I(col*cellW) + gs[i].X - base
    }
    runeIdx += int(g.Runes)
    start = len(gs)
}
off := op.Offset(image.Pt(x0+gs[0].X.Round(), y0+baseline)).Push(ops)
outline := clip.Outline{Path: sh.Shape(gs)}.Op().Push(ops) // vector glyphs
paint.ColorOp{Color: fg}.Add(ops)
paint.PaintOp{}.Add(ops)
outline.Pop()
if call := sh.Bitmaps(gs); call != (op.CallOp{}) { // colour emoji
    call.Add(ops)
}
off.Pop()
```

Turn ligatures off (`[font] ligatures = false`) by shaping each cell alone.
Underline styles (single, double, curly, dotted, dashed, with their own
colour) and strike-through are drawn as rectangles and paths per cell.

---

## 4. Box drawing, blocks and braille

Glyphs from a font rarely fill a cell exactly, so borders drawn with `─│╭╮`
show gaps and misaligned corners. GoaTTY draws these characters as shapes
sized to the cell (`drawCellGlyph`):

| Range             | Drawn as                                                                    |
| ----------------- | --------------------------------------------------------------------------- |
| U+2500–U+257F box | light, heavy and double strokes from the cell's centre to its edges         |
| U+256D–U+2570     | rounded corners: a quarter arc (`clip.Path` with `Arc`) stroked at the line width |
| U+2580–U+259F     | blocks and shades: rectangles (half, eighths, quadrants); shades as alpha   |
| U+2800–U+28FF     | braille: eight dots on a 2×4 grid, from the code point's bits               |

Line width scales with the cell (a light line is an eighteenth of its height,
at least 1 px; heavy lines are thicker). Anything else falls through to the
font.

---

## 5. Images

Pictures (kitty graphics, sixel) arrive as cells carrying an image id and the
cell's offset inside the picture. For each id on screen, fetch the pixels once
(`PictureSource.Picture(id)`, cached; the server sends them on request), then
draw them scaled to the covered cells:

```go
imgOp := paint.NewImageOp(img) // build once per image, reuse every frame
defer op.Affine(f32.AffineId().
    Scale(f32.Point{}, f32.Pt(float32(dstW)/float32(srcW), float32(dstH)/float32(srcH))).
    Offset(f32.Pt(float32(x), float32(y)))).Push(ops).Pop()
defer clip.Rect(image.Rect(0, 0, srcW, srcH)).Push(ops).Pop()
imgOp.Add(ops)
paint.PaintOp{}.Add(ops)
```

Draw pictures after the cells, so text never paints over them, and clip to
the grid so a picture scrolled half off stays inside it.

---

## 6. Input: keys, text, mouse, focus

Events are read with filters, from inside the frame:

```go
for {
    ev, ok := gtx.Event(
        key.FocusFilter{Target: tag},
        key.Filter{Focus: tag, Optional: allMods},               // every key
        key.Filter{Focus: tag, Name: key.NameTab, Optional: allMods}, // Tab, which Gio uses for focus moves
        pointer.Filter{Target: tag,
            Kinds:   pointer.Press | pointer.Release | pointer.Drag | pointer.Move | pointer.Scroll,
            ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20}},
        transfer.TargetFilter{Target: tag, Type: "application/text"}, // clipboard reads
    )
    if !ok {
        break
    }
    switch e := ev.(type) {
    case key.FocusEvent:     // focused or not: hollow cursor, notifications
    case key.Event:          // a press or release, with Modifiers
    case key.EditEvent:      // typed text (also from input methods)
    case pointer.Event:      // the mouse
    case transfer.DataEvent: // the clipboard's contents, after a ReadCmd
    }
}
```

**Keys vs text.** A printable key arrives twice: as a `key.Event` and as a
`key.EditEvent` with its text. Send printable keys **once**, from the
`EditEvent` (which is also how input methods deliver composed text), and only
keys with Ctrl or Alt, or special keys (arrows, F-keys, Enter, Tab, Escape,
Backspace), from the `key.Event`. Translate both into `input.Key` (ultraviolet's
`uv.Key`: `Code`, `Text`, `Mod`); the server encodes them for the program.

For input methods to work, tell Gio where the text cursor is
(`key.SelectionCmd`, `key.SnippetCmd`), or the compose window floats away.

**Shortcuts first.** Before a key goes to the terminal, build its binding
(modifiers + name) and look it up in the configured shortcuts
(`config.Bindings()`); only unmatched keys reach the program. Ctrl+C and
Ctrl+V are never bindings by default.

**Mouse.** When the program asked for mouse reporting (`Modes.Mouse`) and
Shift isn't held, mouse events go to the terminal (`Mouse` returns true).
Otherwise they select: press starts, drag extends, release copies (copy on
select); two presses within 400 ms select a word, three a line. The wheel
scrolls the scrollback (or reaches the program in the alternate screen).
Clicks on a tab switch tabs; clicks in an overlay pick a row or a button.

---

## 7. Clipboard

```go
// write
gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(s))})

// read: ask, then a transfer.DataEvent arrives through the TargetFilter
gtx.Execute(clipboard.ReadCmd{Tag: tag})
case transfer.DataEvent:
    r := e.Open()
    b, _ := io.ReadAll(r)
    r.Close()
    term.Paste(string(b))
```

Gio has no primary selection, so GoaTTY runs `wl-copy --primary --type
text/plain;charset=utf-8` and `wl-paste --primary --no-newline` (with a
timeout) for `[clipboard] target = "primary"` or `"both"`.

---

## 8. Overlays: menus, dialogs, prompts, tabs

**Overlays are the window's input states** (the State pattern). Each kind
implements one interface, and the window keeps open overlays in a stack: the
top one gets every key, text and pointer event, and the terminal gets input
only when the stack is empty.

```go
type overlay interface {
    draw(ww *win, ops *op.Ops, size image.Point)
    onKey(ww *win, e key.Event)
    onText(ww *win, text string)
    onPointer(ww *win, e pointer.Event)
    closed() // it left the stack: stop its timers
}
```

`dialogState`, `menuState` and `promptState` implement it, and each closes
itself with `ww.dismiss(o)` when answered or cancelled. Adding a kind of
overlay touches no input code.

Every overlay is drawn the same way: build a small `grid.Screen` with the box
(rounded corners, the title set into the top border, an optional hint in the
bottom border), write the content into its cells, and draw it centred over
the terminal with the same painter as the terminal (`boxScreen`,
`drawOverlay`). The overlay therefore uses the terminal's font, colours and
box drawing for free, and its look is one function.

| Overlay | API                                                                                  | Keys                                                                 |
| ------- | ------------------------------------------------------------------------------------ | -------------------------------------------------------------------- |
| dialog  | `w.Ask(title, question, func(yes bool))`                                             | `y`, `n`, Esc, ←/→, Enter, click                                     |
| menu    | `w.ShowMenu(&Menu{Title, Hint, Items, Filter, Multi, OnPick, OnDone, OnCancel, OnKill, Live})` | type to filter, ↑/↓, Enter, Space (multi), Ctrl+X (kill), Esc |
| prompt  | `w.ShowPrompt(&Prompt{Title, Label, Default, Check, OnDone, OnCancel})`              | edit the line, Enter, Esc                                            |

```go
type MenuItem struct {
    Key, Mark, Label, Detail string // Key identifies the row across refreshes
    Disabled, Checked, Alert bool
}
```

Rules that keep menus pleasant:

- **Live rows.** `Menu.Live` returns fresh items; the window calls it once a
  second while the menu is open and keeps the selection on the same `Key`.
- **Details stay visible.** A long label is shortened with `…` so the detail
  column (agent, state, time) always fits.
- **Overlays take the keyboard** while open, then give it back. The terminal
  keeps drawing behind them.

**Tabs** (specialists shown as tabs): `Options.Tabs func() []Tab` returns
`Tab{Title, Active, State}`; a row of browser-like tabs (rounded top corners)
sits above the grid when there are two or more, and `OnTab(i)` switches.
Title colours come from the palette: `done` uses colour 2 (green), `blocked`
and `unknown` colour 1 (red).

**The status line** is the last row: the session name, the agent and its
state, how many windows show it, and short-lived messages.

---

## 9. When drawing fails

A window must never take a session down with it, and must not vanish:

```go
// Drawing code that panics loses one frame, not the window.
func (ww *win) safeFrame(gtx layout.Context, size image.Point) {
    defer func() {
        if r := recover(); r != nil {
            log.Printf("window: frame panicked: %v\n%s", r, debug.Stack())
            gtx.Ops.Reset()
        }
    }()
    ww.frame(gtx.Ops, size)
}

// Gio panics when the GPU device is lost (Vulkan: vkQueueSubmit error -4,
// VK_ERROR_DEVICE_LOST, seen while a tiling compositor resizes very fast).
func present(e app.FrameEvent, ops *op.Ops) (err error) {
    defer func() {
        if r := recover(); r != nil {
            err = fmt.Errorf("drawing failed: %v", r)
        }
    }()
    e.Frame(ops)
    return nil
}
```

On a `present` error, or a `DestroyEvent` with an error the window didn't ask
for, open a **new** `app.Window` on the same terminal (it gets a new GPU
device), and retire the old one off the loop: one goroutine drains its events
until `DestroyEvent` (an undrained Gio window blocks), another asks it to
close. Allow five reopens a minute; past that, close and say why.

The window process logs to `~/.local/state/goatty/window.log`, and
`debug.SetCrashOutput(f, debug.CrashOptions{})` sends any fatal crash trace
there too, so a vanished window always leaves its reason.

---

## 10. Builds and tests

```
make vulkan   # go build -tags noopengl   (needs vulkan-headers)
make opengl   # go build -tags novulkan
make check    # build, vet for both tags, gofmt, go test -race, go mod tidy
```

`window.Renderer` names the backend a binary was built with (files with
`//go:build noopengl && !novulkan` and friends).

**Look without a window.** `gpu/headless` renders ops into an image, so the
renderer, overlays and tabs can be checked as PNGs in a test (build tag
`headless`):

```go
hw, err := headless.NewWindow(w, h)
if err != nil {
    t.Skip("no headless GPU:", err)
}
defer hw.Release()
var ops op.Ops
painter.draw(&ops, screen, origin, sel, true, true)
hw.Frame(&ops)
img := image.NewRGBA(image.Rect(0, 0, w, h))
hw.Screenshot(img)
```

```sh
GOATTY_SHOT=/tmp/shot.png GOATTY_SHOT_MENU=1 go test -tags headless -run Screenshot ./internal/window
```

Keep logic out of Gio where possible: menus' filtering and selection, key
translation and selection ranges are plain functions with plain tests.

---

## 11. Bubble Tea: screens that run as terminal programs

Some screens are easiest written as a terminal program and shown in a
window like any terminal: `goatty page` (a placeholder for trying the window)
runs one. `pane.NewProgram(model, cols, rows, onChange)` runs a Bubble Tea
model **in-process**: its output feeds an emulator, keys reach it through a
pipe, and the window draws it through `window.Local`. GoaTTY's real UI is the
overlays of §8; this path is for whole-screen programs.

The model is the Elm architecture:

```go
type Model interface {
    Init() tea.Cmd                     // a command to run at start, or nil
    Update(tea.Msg) (tea.Model, tea.Cmd) // handle one message, return the new state
    View() tea.View                    // render; no side effects
}
```

```go
type page struct{ text string }

func (p page) Init() tea.Cmd { return nil }

func (p page) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "q" {
        return p, tea.Quit
    }
    return p, nil
}

func (p page) View() tea.View {
    v := tea.NewView(lipgloss.Place(80, 24, lipgloss.Center, lipgloss.Center, p.text))
    v.AltScreen = true
    return v
}

prog := tea.NewProgram(page{"under construction"},
    tea.WithInput(pipeReader),       // keys from the window
    tea.WithOutput(emulatorWriter),  // into the emulator
    tea.WithWindowSize(cols, rows))
```

Gotchas worth knowing:

| Symptom                                | Cause                                                       | Fix                                       |
| -------------------------------------- | ----------------------------------------------------------- | ----------------------------------------- |
| `have View() string, want View() tea.View` | v1 code                                                 | return `tea.NewView(s)`                   |
| State changes in `Init` are lost       | value receivers; `Init` returns only a command              | set state in the constructor              |
| Keys fire twice                        | `tea.KeyMsg` matches press and release                      | match `tea.KeyPressMsg`                   |
| Space does nothing                     | matched `" "`                                               | v2 calls it `"space"`                     |
| Panic copying a `strings.Builder`      | a non-copyable value in a model that gets copied            | keep a pointer                            |
| No alternate screen                    | v2 removed `WithAltScreen`                                  | `v.AltScreen = true` in `View`            |

---

## 12. Gotchas

| Symptom                                     | Cause                                                         | Fix                                                                    |
| ------------------------------------------- | ------------------------------------------------------------- | ---------------------------------------------------------------------- |
| The Vulkan build draws with OpenGL          | both backends compiled in; Gio tries OpenGL first             | build with `-tags noopengl`                                            |
| Hyprland rules don't match the window       | no app id                                                     | `app.ID = "goatty"` before the first window                            |
| Window freezes                              | the loop stopped draining `w.Event()`                         | never block in the loop; drain retired windows too                     |
| Every letter typed twice                    | printable keys sent from both `key.Event` and `EditEvent`     | printable text only from `EditEvent`                                   |
| Tab does nothing                            | Gio uses Tab for focus                                        | a `key.Filter` with `Name: key.NameTab`                                |
| Borders have gaps, rounded corners misalign | font glyphs don't fill the cell                               | draw U+2500–U+259F and braille as shapes                               |
| A symbol pushes the rest of the row         | the fallback glyph has another advance                        | pin each glyph cluster to its column                                   |
| Icons show as boxes                         | the font has no Nerd Font glyphs                              | a Nerd Font first in the typeface list, symbol fonts after it          |
| Emoji draw as outlines                      | bitmap glyphs skipped                                         | add `shaper.Bitmaps(glyphs)` after the outline                         |
| The window vanishes under fast resizes      | Gio panics on a lost Vulkan device                            | recover around `e.Frame`, reopen, retire the old window                |
| Window closes when switching sessions       | old terminal released before the new one was installed        | install first, release after                                           |
| A menu row jumps while it refreshes         | selection kept by index                                       | keep it by `Key`                                                       |
| A crash leaves no trace                     | the window was started by Hyprland, stderr goes nowhere       | `window.log` and `debug.SetCrashOutput`                                |
