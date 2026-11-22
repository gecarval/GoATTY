// Package window is GoaTTY's native Wayland window (Gio): it draws a
// Terminal's screen, sends it keys, the mouse and pastes, and handles
// selection, the clipboard and GoaTTY's own shortcuts (VISION §3.1, §3.9,
// §3.10).
package window

import (
	"fmt"
	"image"
	"image/color"
	"io"
	"log"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	gioinput "gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

// AppID is the Wayland app id; Hyprland matches it as class:goatty.
const AppID = "goatty"

// Options configure a window.
type Options struct {
	Config *config.Config
	// Title is the window title when the program sets none.
	Title string
	// TitleFunc, when set, makes the window title from the program's title.
	TitleFunc func(programTitle string) string
	// Status returns the right side of the status line (session · state ·
	// clients); nil shows nothing there.
	Status func() string
	// OnAction handles shortcuts the window doesn't handle itself
	// (session_picker, open_helper_pane...). It returns false when the action
	// isn't available.
	OnAction func(action string) bool
	// OnEnded is called when the terminal ends (its program exited, its
	// session ended). It returns the terminal to show next, or nil to close
	// the window. It runs on its own goroutine.
	OnEnded func(t Terminal) Terminal
	// OnClose is called once the window closed.
	OnClose func()
	// Tabs, when set, returns the tab bar's tabs; fewer than two hide it.
	Tabs func() []Tab
	// OnTab shows tab i (a click on it).
	OnTab func(i int)
	// FontSize, when set, holds the font size shared by every window of a
	// session (task 2.6); nil keeps it per window.
	FontSize *FontSize
}

// FontSize is a font size several windows share.
type FontSize struct {
	mu   sync.Mutex
	pt   float64
	def  float64
	subs []func()
}

// NewFontSize returns a shared font size starting at pt.
func NewFontSize(pt float64) *FontSize { return &FontSize{pt: pt, def: pt} }

// Get returns the size in points.
func (f *FontSize) Get() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pt
}

// Set changes the size (≥ 4 pt) and tells every window.
func (f *FontSize) Set(pt float64) {
	f.mu.Lock()
	f.pt = max(pt, 4)
	subs := append([]func(){}, f.subs...)
	f.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// Reset returns to the starting size.
func (f *FontSize) Reset() { f.Set(f.def) }

func (f *FontSize) subscribe(fn func()) {
	f.mu.Lock()
	f.subs = append(f.subs, fn)
	f.mu.Unlock()
}

// win is the state of one open window.
type win struct {
	w        *app.Window
	term     Terminal
	opt      Options
	cfg      *config.Config
	bindings map[string]config.Binding
	tag      *int

	painter  painter
	pxPerEm  float32
	fontSize *FontSize
	pad      int
	cols     int
	rows     int
	scr      *grid.Screen
	title    string

	focused  bool
	cursorOn bool
	sel      selection

	status      string
	statusUntil time.Time
	pendPaste   string

	// mouse
	pressed    input.Button
	lastClick  time.Time
	clickPos   image.Point
	clicks     int
	scrollAcc  float32
	focusAsked bool

	redraw       *throttle
	aw           atomic.Pointer[app.Window] // replaced when the window is reopened
	closing      atomic.Bool                // GoaTTY asked the window to close
	reopens      reopenLimit
	sentCellW    int
	top          int // the grid's top in pixels: below the tab bar
	tabRects     []image.Rectangle
	sentCellH    int
	stop         chan struct{}
	pending      atomic.Pointer[Terminal]
	current      atomic.Pointer[Terminal]
	statusMsg    atomic.Pointer[string]
	askMsg       atomic.Pointer[pendingAsk]
	menuMsg      atomic.Pointer[Menu]
	promptMsg    atomic.Pointer[Prompt]
	menu         *menuState
	prompt       *promptState
	asking       *pendingAsk
	lastInput    time.Time
	defaultShape grid.CursorShape
}

// contextLike is the part of layout.Context a frame uses.
type contextLike struct{ layout.Context }

func (c contextLike) metric() unit.Metric { return c.Metric }

func (c contextLike) event(f ...event.Filter) (event.Event, bool) { return c.Event(f...) }

func (c contextLike) execute(cmd gioinput.Command) { c.Execute(cmd) }

// FontSizer is a terminal whose font size lives elsewhere: a session in the
// server, shared by every window that shows it (task 2.6).
type FontSizer interface {
	FontSize() float64 // 0 while unknown
	SetFontSize(pt float64)
	ResetFontSize()
}

// Window is an open GoaTTY window. Its terminal can change while it is open
// (switching sessions, task 3.5).
type Window struct{ ww *win }

// Run opens a window on term and runs it until the window closes. Call it
// from a goroutine and app.Main from main.
func Run(term Terminal, opt Options) error { return New(opt).Run(term) }

// New prepares a window; Run opens it.
func New(opt Options) *Window {
	app.ID = AppID
	cfg := opt.Config
	if cfg == nil {
		cfg = config.Default()
		opt.Config = cfg
	}
	if opt.Title == "" {
		opt.Title = "goatty"
	}
	fs := opt.FontSize
	if fs == nil {
		fs = NewFontSize(cfg.Font.Size)
	}
	w := new(app.Window)
	w.Option(app.Title(opt.Title), app.Size(unit.Dp(900), unit.Dp(560)))
	ww := &win{
		opt: opt, cfg: cfg,
		bindings: cfg.Bindings(),
		tag:      new(int),
		fontSize: fs,
		title:    opt.Title,
		cursorOn: true,
		defaultShape: map[string]grid.CursorShape{
			"block": grid.CursorBlock, "beam": grid.CursorBar, "underline": grid.CursorUnderline,
		}[cfg.Window.CursorShape],
		painter: painter{
			shaper: newShaper(),
			faces:  newFaces(resolveFamily(cfg.Font.Family), cfg.Font.Emoji),
			theme:  newTheme(cfg.Colors),

			noLigatures: !cfg.Font.Ligatures,
		},
		stop: make(chan struct{}),
	}
	ww.aw.Store(w)
	ww.redraw = newThrottle(frameInterval, func() { ww.gw().Invalidate() })
	fs.subscribe(ww.redraw.Kick)
	return &Window{ww: ww}
}

// Run shows term and runs the window until it closes.
func (w *Window) Run(term Terminal) error {
	w.ww.install(term)
	return w.ww.loop()
}

// SetTerminal shows another terminal from the next frame on. The old one is
// left as it is: closing or detaching it is the caller's job. Any goroutine.
func (w *Window) SetTerminal(t Terminal) {
	w.ww.pending.Store(&t)
	w.ww.gw().Invalidate()
}

// Terminal returns the terminal the window shows.
func (w *Window) Terminal() Terminal {
	if t := w.ww.current.Load(); t != nil {
		return *t
	}
	return nil
}

// Close closes the window. Any goroutine.
func (w *Window) Close() {
	w.ww.closing.Store(true)
	w.ww.gw().Perform(system.ActionClose)
}

// Ask shows a yes/no question in a dialog over the middle of the window
// (dialog.go); No is the default. Keys and clicks answer it and go no
// further. Any goroutine.
func (w *Window) Ask(title, question string, answer func(yes bool)) {
	w.ww.askMsg.Store(&pendingAsk{title: title, question: question, answer: answer, sel: 1})
	w.ww.gw().Invalidate()
}

// Refresh redraws the window (after the tabs changed). Any goroutine.
func (w *Window) Refresh() { w.ww.gw().Invalidate() }

// Status shows a message in the status line. Any goroutine.
func (w *Window) Status(msg string) {
	w.ww.statusMsg.Store(&msg)
	w.ww.gw().Invalidate()
}

// install makes t the window's terminal. Loop only (or before the loop).
func (ww *win) install(t Terminal) {
	if ww.term != nil {
		ww.term.SetNotify(nil)
	}
	ww.term = t
	ww.current.Store(&t)
	ww.cols, ww.rows = 0, 0 // the next frame sends the size
	ww.sel = selection{}
	ww.pendPaste = ""
	t.SetNotify(ww.redraw.Kick)
	go ww.watch(t)
	ww.gw().Invalidate()
}

// watch waits for t to end: then OnEnded may give the next terminal, or the
// window closes (task 1.8).
func (ww *win) watch(t Terminal) {
	select {
	case <-t.Done():
	case <-ww.stop:
		return
	}
	if cur := ww.current.Load(); cur == nil || *cur != t {
		return // switched away already
	}
	if ww.pending.Load() != nil {
		return // being replaced: the window shows the next one
	}
	if ww.opt.OnEnded != nil {
		if next := ww.opt.OnEnded(t); next != nil {
			ww.pending.Store(&next)
			ww.gw().Invalidate()
			return
		}
	}
	ww.closing.Store(true)
	ww.gw().Perform(system.ActionClose)
}

func (ww *win) loop() error {
	var ops op.Ops
	defer close(ww.stop)
	go ww.blinker(ww.stop)
	for {
		switch e := ww.gw().Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil && !ww.closing.Load() && ww.reopens.allow(time.Now()) {
				// The GPU side failed (Vulkan on some drivers, when a tiling
				// window manager resizes the window many times a second): open
				// a new window on the same terminal instead of losing it.
				log.Printf("window: %v; reopening on the same session", e.Err)
				ww.reopen()
				continue
			}
			if e.Err != nil {
				log.Printf("window closed: %v", e.Err)
			}
			ww.term.Close()
			if ww.opt.OnClose != nil {
				ww.opt.OnClose()
			}
			return e.Err
		case app.FrameEvent:
			if t := ww.pending.Swap(nil); t != nil {
				ww.install(*t)
			}
			if m := ww.statusMsg.Swap(nil); m != nil {
				ww.setStatus(*m)
			}
			if q := ww.askMsg.Swap(nil); q != nil {
				ww.asking = q
			}
			if m := ww.menuMsg.Swap(nil); m != nil {
				ww.openMenu(m)
			}
			if ww.menu != nil {
				ww.menu.applyFresh()
			}
			if p := ww.promptMsg.Swap(nil); p != nil {
				ww.prompt = &promptState{p: p}
			}
			gtx := app.NewContext(&ops, e)
			ww.safeFrame(gtx, e.Size)
			if err := present(e, gtx.Ops); err != nil {
				// Gio panics when the GPU device is lost (Vulkan reports
				// VK_ERROR_DEVICE_LOST on some drivers when a tiling window
				// manager resizes windows very fast): a new window gets a new
				// device, and the session carries on in it.
				if !ww.reopens.allow(time.Now()) {
					log.Printf("window: %v; too many in a minute, closing", err)
					return err
				}
				log.Printf("window: %v; reopening on the same session", err)
				old := ww.gw()
				ww.reopen()
				retire(old)
			}
		}
	}
}

// fontPt is the font size in points: the session's, or this window's.
func (ww *win) fontPt() float64 {
	if fs, ok := ww.term.(FontSizer); ok {
		if pt := fs.FontSize(); pt > 0 {
			return pt
		}
	}
	return ww.fontSize.Get()
}

func (ww *win) changeFont(delta float64, reset bool) {
	if fs, ok := ww.term.(FontSizer); ok {
		switch {
		case reset:
			fs.ResetFontSize()
		default:
			fs.SetFontSize(ww.fontPt() + delta)
		}
		return
	}
	if reset {
		ww.fontSize.Reset()
	} else {
		ww.fontSize.Set(ww.fontSize.Get() + delta)
	}
}

// blinker toggles the cursor while the window has focus.
func (ww *win) blinker(stop <-chan struct{}) {
	if !ww.cfg.Window.CursorBlink {
		return
	}
	t := time.NewTicker(530 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ww.gw().Invalidate()
		}
	}
}

// frame handles input and draws one frame.
func (ww *win) frame(ops *op.Ops, gtx contextLike, size image.Point) {
	m := gtx.metric()
	pxPerEm := float32(ww.fontPt()*96/72) * m.PxPerSp
	if pxPerEm != ww.pxPerEm {
		ww.pxPerEm = pxPerEm
		ww.painter.m = measure(ww.painter.shaper, ww.painter.faces.regular, pxPerEm)
	}
	ww.pad = int(float32(ww.cfg.Window.Padding) * m.PxPerDp)
	cw, ch := ww.painter.m.cellW, ww.painter.m.cellH
	var tabs []Tab
	if ww.opt.Tabs != nil {
		tabs = ww.opt.Tabs()
	}
	ww.top = ww.pad
	if len(tabs) > 1 {
		ww.top = ww.pad + tabBarHeight(ch)
	} else {
		tabs = nil
	}
	cols := max((size.X-2*ww.pad)/cw, 1)
	rows := max((size.Y-ww.top-ww.pad-ch)/ch, 1) // one row for the status line
	if cols != ww.cols || rows != ww.rows || cw != ww.sentCellW || ch != ww.sentCellH {
		ww.cols, ww.rows = cols, rows
		if cs, ok := ww.term.(CellSizer); ok {
			cs.SetCellSize(cw, ch)
		}
		ww.sentCellW, ww.sentCellH = cw, ch
		ww.term.Resize(cols, rows) // task 1.7
	}
	ww.scr = ww.term.Screen()
	ww.updateTitle()

	ww.handleEvents(gtx)
	ww.scr = ww.term.Screen() // input may have scrolled or typed

	// Blink, but stay on right after input.
	blinkOn := !ww.cfg.Window.CursorBlink || time.Since(ww.lastInput) < 530*time.Millisecond ||
		time.Now().UnixMilli()/530%2 == 0
	if ww.scr.Cursor.Shape == grid.CursorBlock {
		ww.scr.Cursor.Shape = ww.defaultShape
	}

	t := ww.painter.theme
	fillRect(ops, image.Rectangle{Max: size}, t.bg)
	area := clip.Rect(image.Rectangle{Max: size}).Push(ops)
	event.Op(ops, ww.tag)
	area.Pop()
	if !ww.focusAsked {
		gtx.execute(key.FocusCmd{Tag: ww.tag})
		ww.focusAsked = true
	}

	if tabs != nil {
		ww.drawTabs(ops, size, tabs)
	} else {
		ww.tabRects = ww.tabRects[:0]
	}
	ww.painter.draw(ops, ww.scr, image.Pt(ww.pad, ww.top), ww.sel.rangeOn(ww.scr), blinkOn || !ww.focused, ww.focused)
	if ps, ok := ww.term.(PictureSource); ok {
		ww.painter.drawPictures(ops, ww.scr, image.Pt(ww.pad, ww.top), ps)
	}
	ww.drawStatus(ops, size)
	switch {
	case ww.asking != nil:
		ww.drawDialog(ops, size)
	case ww.prompt != nil:
		ww.drawPrompt(ops, size)
	case ww.menu != nil:
		ww.drawMenu(ops, size)
	}
}

// updateTitle sets the window title from the program's title.
func (ww *win) updateTitle() {
	t := ww.opt.Title
	if ww.opt.TitleFunc != nil {
		t = ww.opt.TitleFunc(ww.scr.Title)
	}
	if t != ww.title {
		ww.title = t
		ww.gw().Option(app.Title(t))
	}
}

// drawStatus draws the status line under the grid.
func (ww *win) drawStatus(ops *op.Ops, size image.Point) {
	p := &ww.painter
	t := p.theme
	ch := p.m.cellH
	y0 := size.Y - ww.pad - ch
	bar := blend(t.bg, t.fg, 0.08)
	fillRect(ops, image.Rect(0, y0-ww.pad/2, size.X, size.Y), bar)
	left := ww.scr.Title
	if ww.pendPaste != "" {
		left = "paste " + itoa(strings.Count(ww.pendPaste, "\n")+1) + " lines? Enter pastes, Esc cancels"
	} else if time.Now().Before(ww.statusUntil) {
		left = ww.status
	} else if ww.scr.Scroll > 0 {
		left = "scrollback: " + itoa(ww.scr.Scroll) + " lines up"
	}
	right := ""
	if ww.opt.Status != nil {
		right = ww.opt.Status()
	}
	dim := blend(t.bg, t.fg, 0.7)
	maxCols := max((size.X-2*ww.pad)/p.m.cellW, 1)
	ww.statusText(ops, left, 0, maxCols, y0, dim)
	if right != "" {
		n := utf8.RuneCountInString(right)
		ww.statusText(ops, right, max(maxCols-n, 0), maxCols, y0, dim)
	}
}

func (ww *win) statusText(ops *op.Ops, s string, col, maxCols, y0 int, c color.NRGBA) {
	var cols []int
	var rs []rune
	for _, r := range s {
		if col >= maxCols {
			break
		}
		rs = append(rs, r)
		cols = append(cols, col)
		col++
	}
	if len(rs) > 0 {
		ww.painter.drawRun(ops, string(rs), cols, runStyle{fg: c}, ww.pad, y0)
	}
}

// setStatus shows a message in the status line for a few seconds.
func (ww *win) setStatus(msg string) {
	ww.status = msg
	ww.statusUntil = time.Now().Add(3 * time.Second)
	time.AfterFunc(3100*time.Millisecond, ww.gw().Invalidate)
}

// handleEvents reads this frame's input.
func (ww *win) handleEvents(gtx contextLike) {
	allMods := key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper
	filters := []event.Filter{
		key.FocusFilter{Target: ww.tag},
		key.Filter{Focus: ww.tag, Optional: allMods},
		key.Filter{Focus: ww.tag, Name: key.NameTab, Optional: allMods},
		pointer.Filter{
			Target:  ww.tag,
			Kinds:   pointer.Press | pointer.Release | pointer.Drag | pointer.Move | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		},
		transfer.TargetFilter{Target: ww.tag, Type: "application/text"},
	}
	for {
		ev, ok := gtx.event(filters...)
		if !ok {
			return
		}
		switch e := ev.(type) {
		case key.FocusEvent:
			ww.focused = e.Focus
		case key.Event:
			if e.State == key.Press {
				ww.lastInput = time.Now()
				ww.onKey(gtx, e)
			}
		case key.EditEvent:
			switch {
			case ww.prompt != nil:
				ww.promptText(e.Text)
			case ww.menu != nil:
				ww.menuText(e.Text)
			}
			if ww.pendPaste == "" && !ww.overlayOpen() {
				for _, k := range textKeys(e.Text) {
					ww.term.Key(k)
				}
			}
			// Keep the input method's idea of the text empty: a terminal has no
			// editable buffer.
			gtx.execute(key.SnippetCmd{Tag: ww.tag})
			gtx.execute(key.SelectionCmd{Tag: ww.tag})
		case pointer.Event:
			if ww.asking != nil {
				if e.Kind == pointer.Press {
					ww.dialogClick(e.Position)
				}
				continue
			}
			if ww.menu != nil {
				switch e.Kind {
				case pointer.Press:
					ww.menuClick(e.Position)
				case pointer.Scroll:
					if n := int(e.Scroll.Y / 33); n != 0 {
						ww.menuScroll(n)
					}
				}
				continue
			}
			if ww.prompt != nil {
				continue
			}
			if e.Kind == pointer.Press && int(e.Position.Y) < ww.top && len(ww.tabRects) > 0 {
				if i := ww.tabAt(e.Position); i >= 0 && ww.opt.OnTab != nil {
					go ww.opt.OnTab(i)
				}
				continue
			}
			ww.onPointer(gtx, e)
		case transfer.DataEvent:
			if r := e.Open(); r != nil {
				data, _ := io.ReadAll(io.LimitReader(r, 16<<20))
				r.Close()
				ww.paste(string(data))
			}
		}
	}
}

// action returns the shortcut a key press matches, or "".
func (ww *win) action(e key.Event) string {
	b := shortcutOf(e)
	for name, bb := range ww.bindings {
		if !bb.Off() && bb == b {
			return name
		}
	}
	return ""
}

func (ww *win) onKey(gtx contextLike, e key.Event) {
	if ww.asking != nil {
		ww.dialogKey(e)
		return
	}
	if ww.prompt != nil {
		ww.promptKey(e)
		return
	}
	if ww.menu != nil {
		ww.menuKey(e)
		return
	}
	if ww.pendPaste != "" {
		switch e.Name {
		case key.NameReturn, key.NameEnter:
			ww.term.Paste(ww.pendPaste)
			ww.pendPaste = ""
		case key.NameEscape:
			ww.pendPaste = ""
			ww.setStatus("paste cancelled")
		}
		return
	}
	if a := ww.action(e); a != "" {
		ww.runAction(gtx, a)
		return
	}
	if k, ok := keyFor(e); ok {
		ww.term.Key(k)
	}
}

// runAction carries out a shortcut.
func (ww *win) runAction(gtx contextLike, a string) {
	page := max(ww.rows-1, 1)
	switch a {
	case "copy":
		ww.copySelection(gtx)
	case "paste":
		gtx.execute(clipboard.ReadCmd{Tag: ww.tag})
	case "scroll_line_up":
		ww.term.ScrollBy(1)
	case "scroll_line_down":
		ww.term.ScrollBy(-1)
	case "scroll_page_up":
		ww.term.ScrollBy(page)
	case "scroll_page_down":
		ww.term.ScrollBy(-page)
	case "scroll_top":
		ww.term.ScrollTo(1 << 30)
	case "scroll_bottom":
		ww.term.ScrollTo(0)
	case "font_bigger":
		ww.changeFont(1, false)
	case "font_smaller":
		ww.changeFont(-1, false)
	case "font_reset":
		ww.changeFont(0, true)
	default:
		if ww.opt.OnAction == nil || !ww.opt.OnAction(a) {
			if a == "help" {
				ww.setStatus(helpLine)
			} else {
				ww.setStatus(strings.ReplaceAll(a, "_", " ") + ": not available here")
			}
		}
	}
}

// helpLine is the short help shown without a help screen.
const helpLine = "C-S-c copy · C-S-v paste · C-S-↑/↓ scroll · C-S-=/- font · C-S-s sessions"

// copySelection copies the selection to the configured targets.
func (ww *win) copySelection(gtx contextLike) {
	r := ww.sel.rangeOn(ww.scr)
	if !r.ok {
		return
	}
	text := ww.term.Text(r.a, r.b)
	if text == "" {
		return
	}
	target := ww.cfg.Clipboard.Target
	if target == "clipboard" || target == "both" {
		gtx.execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(text))})
	}
	if target == "primary" || target == "both" {
		go func() { _ = writePrimary(text) }()
	}
	ww.setStatus("copied " + itoa(utf8.RuneCountInString(text)) + " chars")
}

// paste sends text, after confirmation when configured (task 1.11).
func (ww *win) paste(text string) {
	if text == "" {
		return
	}
	if ww.cfg.Clipboard.ConfirmMultilinePaste && strings.ContainsAny(text, "\r\n") && !ww.scr.Modes.BracketedPaste {
		ww.pendPaste = text
		return
	}
	ww.term.Paste(text)
}

// cellAt converts a pointer position to a cell, clamped to the screen.
func (ww *win) cellAt(p f32.Point) (x, y int) {
	x = (int(p.X) - ww.pad) / ww.painter.m.cellW
	y = (int(p.Y) - ww.top) / ww.painter.m.cellH
	if int(p.Y) < ww.top {
		y = -1
	}
	return min(max(x, 0), ww.scr.Cols-1), min(y, ww.scr.Rows)
}

func pointerButton(b pointer.Buttons) input.Button {
	switch {
	case b.Contain(pointer.ButtonPrimary):
		return input.ButtonLeft
	case b.Contain(pointer.ButtonTertiary):
		return input.ButtonMiddle
	case b.Contain(pointer.ButtonSecondary):
		return input.ButtonRight
	}
	return input.ButtonNone
}

// onPointer handles the mouse: the program's when it reports the mouse
// (unless Shift is held), else selection, scrolling and middle-click paste.
func (ww *win) onPointer(gtx contextLike, e pointer.Event) {
	x, y := ww.cellAt(e.Position)
	cy := min(max(y, 0), ww.scr.Rows-1)
	mods := inputMods(e.Modifiers)
	toProgram := ww.scr.Modes.Mouse && !e.Modifiers.Contain(key.ModShift)
	abs := input.Pos{Line: ww.scr.History - ww.scr.Scroll + cy, Col: x}

	switch e.Kind {
	case pointer.Press:
		gtx.execute(key.FocusCmd{Tag: ww.tag})
		btn := pointerButton(e.Buttons)
		ww.pressed = btn
		if toProgram {
			ww.term.Mouse(input.Mouse{Kind: input.MousePress, X: x, Y: cy, Button: btn, Mod: mods})
			return
		}
		switch btn {
		case input.ButtonLeft:
			now := time.Now()
			if now.Sub(ww.lastClick) < 400*time.Millisecond && ww.clickPos == image.Pt(x, cy) {
				ww.clicks = ww.clicks%3 + 1
			} else {
				ww.clicks = 1
			}
			ww.lastClick, ww.clickPos = now, image.Pt(x, cy)
			ww.sel = selection{
				active:   ww.clicks > 1,
				dragging: true,
				mode:     selMode(ww.clicks - 1),
				anchor:   abs,
				head:     abs,
			}
			if ww.clicks > 1 {
				ww.afterSelect(gtx)
			}
		case input.ButtonMiddle:
			go func() {
				if text, err := readPrimary(); err == nil && text != "" {
					ww.term.Paste(text)
				}
			}()
		}
	case pointer.Drag:
		if toProgram {
			ww.term.Mouse(input.Mouse{Kind: input.MouseMotion, X: x, Y: cy, Button: ww.pressed, Mod: mods})
			return
		}
		if ww.sel.dragging {
			switch {
			case y < 0:
				ww.term.ScrollBy(1)
			case y >= ww.scr.Rows:
				ww.term.ScrollBy(-1)
			}
			if abs != ww.sel.head || ww.sel.mode != selChar {
				ww.sel.head = abs
				ww.sel.active = true
				ww.redraw.Kick()
			}
		}
	case pointer.Release:
		if toProgram {
			ww.term.Mouse(input.Mouse{Kind: input.MouseRelease, X: x, Y: cy, Button: ww.pressed, Mod: mods})
			ww.pressed = input.ButtonNone
			return
		}
		if ww.sel.dragging {
			ww.sel.dragging = false
			if ww.sel.active {
				ww.afterSelect(gtx)
			}
		}
		ww.pressed = input.ButtonNone
	case pointer.Move:
		if toProgram {
			ww.term.Mouse(input.Mouse{Kind: input.MouseMotion, X: x, Y: cy, Mod: mods})
		}
	case pointer.Scroll:
		ww.scrollAcc += e.Scroll.Y
		const pxPerLine = 33 // a wheel notch is ~100 px in Gio: three lines
		lines := int(ww.scrollAcc / pxPerLine)
		if lines == 0 {
			return
		}
		ww.scrollAcc -= float32(lines) * pxPerLine
		switch {
		case toProgram:
			btn := input.ButtonWheelDown
			if lines < 0 {
				btn = input.ButtonWheelUp
			}
			for range abs1(lines) {
				ww.term.Mouse(input.Mouse{Kind: input.MouseWheel, X: x, Y: cy, Button: btn, Mod: mods})
			}
		case ww.scr.Modes.AltScreen:
			// A full-screen program without mouse reporting: arrows, like
			// xterm's alternate scroll mode.
			code := keyDown
			if lines < 0 {
				code = keyUp
			}
			for range abs1(lines) {
				ww.term.Key(input.Key{Code: code})
			}
		default:
			ww.term.ScrollBy(-lines)
		}
	}
}

// afterSelect copies a finished selection when copy on select is on.
func (ww *win) afterSelect(gtx contextLike) {
	if ww.cfg.Clipboard.CopyOnSelect {
		ww.copySelection(gtx)
	}
}

func abs1(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func blend(a, b color.NRGBA, t float32) color.NRGBA {
	mix := func(x, y uint8) uint8 { return uint8(float32(x)*(1-t) + float32(y)*t) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 0xff}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// throttle runs fn at most once per interval, and always after the last Kick.
type throttle struct {
	mu        sync.Mutex
	interval  time.Duration
	last      time.Time
	scheduled bool
	fn        func()
}

func newThrottle(interval time.Duration, fn func()) *throttle {
	return &throttle{interval: interval, fn: fn}
}

// Kick asks for fn to run soon.
func (t *throttle) Kick() {
	t.mu.Lock()
	if t.scheduled {
		t.mu.Unlock()
		return
	}
	wait := t.interval - time.Since(t.last)
	if wait <= 0 {
		t.last = time.Now()
		t.mu.Unlock()
		t.fn()
		return
	}
	t.scheduled = true
	t.mu.Unlock()
	time.AfterFunc(wait, func() {
		t.mu.Lock()
		t.scheduled = false
		t.last = time.Now()
		t.mu.Unlock()
		t.fn()
	})
}

// gw is the Gio window: it changes when the window is reopened.
func (ww *win) gw() *app.Window { return ww.aw.Load() }

// reopen replaces a window the GPU side lost with a new one on the same
// terminal.
func (ww *win) reopen() {
	nw := new(app.Window)
	nw.Option(app.Title(ww.title), app.Size(unit.Dp(900), unit.Dp(560)))
	ww.aw.Store(nw)
	ww.focusAsked = false
	ww.cols, ww.rows = 0, 0 // the new window sends its size
	nw.Invalidate()
}

// reopenLimit allows a few reopens a minute, so a window that can't draw at
// all closes instead of reopening forever.
type reopenLimit struct{ times []time.Time }

func (r *reopenLimit) allow(now time.Time) bool {
	kept := r.times[:0]
	for _, t := range r.times {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	r.times = kept
	if len(r.times) >= 5 {
		return false
	}
	r.times = append(r.times, now)
	return true
}

// safeFrame draws a frame; a panic while drawing (a bad screen during a burst
// of resizes) costs that frame, not the window.
func (ww *win) safeFrame(gtx layout.Context, size image.Point) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("window: frame panicked: %v\n%s", r, debug.Stack())
			gtx.Ops.Reset()
			ww.redraw.Kick()
		}
	}()
	ww.frame(gtx.Ops, contextLike{gtx}, size)
}

// present hands a frame to Gio, turning a panic in its GPU code into an
// error.
func present(e app.FrameEvent, ops *op.Ops) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("drawing failed: %v", r)
		}
	}()
	e.Frame(ops)
	return nil
}

// retire closes a window whose GPU side broke. Its events are drained on
// their own goroutine (an undrained window blocks its loop) and the close
// is asked for there too, so the main loop never waits on it.
func retire(old *app.Window) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, ok := old.Event().(app.DestroyEvent); ok {
				return
			}
		}
	}()
	go func() {
		old.Perform(system.ActionClose)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Printf("window: the broken window didn't close")
		}
	}()
}
