// Package window is GoATTY's native Wayland window, drawn with Gio.
//
// A window shows one Terminal: it draws the terminal's screen, sends it
// keys, the mouse and pastes, and handles selection, the clipboard and
// GoATTY's own shortcuts. GoATTY's UI (dialogs, menus, prompts) is drawn
// over the terminal as overlays. VISION §3.1, §3.9 and §3.10 describe it.
//
// The package is split by concern:
//
//	window.go    the Window type, its options and its public API
//	loop.go      the event loop and the task queue other goroutines post to
//	frame.go     one frame: layout, the grid, tabs, status line, overlays
//	input.go     keys, typed text and shortcuts
//	mouse.go     the pointer: selection, scrolling, the program's mouse
//	status.go    the status line
//	recover.go   surviving drawing panics and lost GPU devices
//	overlay.go   the overlay stack; dialog.go, menu.go and prompt.go
//	draw.go      the cell painter; font.go, boxdraw.go and pictures.go
package window

import (
	"image"
	"sync"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	gioinput "gioui.org/io/input"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/unit"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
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

// FontSizer is a terminal whose font size lives elsewhere: a session in the
// server, shared by every window that shows it (task 2.6).
type FontSizer interface {
	FontSize() float64 // 0 while unknown
	SetFontSize(pt float64)
	ResetFontSize()
}

// Window is an open GoATTY window. Its terminal can change while it is open
// (switching sessions, task 3.5). Its methods are safe from any goroutine.
type Window struct{ ww *Win }

// Win is the state of one open window. Fields without a note belong to the
// loop goroutine.
type Win struct {
	opt      Options
	cfg      *config.Config
	bindings map[string]config.Binding
	tag      *int // the window's input target

	// What is shown.
	term      Terminal
	scr       *grid.Screen
	title     string
	overlays  []overlay // GoATTY's UI over the terminal; the last one takes input
	ctxAction string    // an action picked from the context menu, run after the events

	// Layout, in pixels and cells.
	Painter   Painter
	pxPerEm   float32
	fontSize  *FontSize
	Pad       int
	top       int // the grid's top: below the tab bar
	cols      int
	rows      int
	sentCellW int
	sentCellH int
	tabRects  []image.Rectangle

	// Input.
	focused      bool
	focusAsked   bool
	sel          Selection
	pendPaste    string // a multi-line paste waiting for Enter
	lastInput    time.Time
	defaultShape grid.CursorShape
	mouse        mouseState

	// The status line's message.
	status      string
	statusUntil time.Time

	// Shared with other goroutines.
	aw      atomic.Pointer[app.Window] // replaced when the window is reopened
	closing atomic.Bool                // GoATTY asked the window to close
	pending atomic.Pointer[Terminal]   // the next terminal to show
	current atomic.Pointer[Terminal]   // the terminal shown
	tasksMu sync.Mutex
	tasks   []func(*Win) // run by the loop before its next frame
	redraw  *throttle
	stop    chan struct{} // closed when the loop ends

	reopens ReopenLimit
}

// mouseState tracks presses for clicks, double clicks and dragging.
type mouseState struct {
	pressed   input.Button
	lastClick time.Time
	clickPos  image.Point
	clicks    int
	scrollAcc float32
}

// contextLike is the part of layout.Context a frame uses; tests fake it.
type contextLike struct{ layout.Context }

func (c contextLike) metric() unit.Metric { return c.Metric }

func (c contextLike) event(f ...event.Filter) (event.Event, bool) { return c.Event(f...) }

func (c contextLike) execute(cmd gioinput.Command) { c.Execute(cmd) }

// Run opens a window on term and runs it until the window closes. Call it
// from a goroutine and app.Main from main.
func Run(term Terminal, opt Options) error { return New(opt).Run(term) }

// New prepares a window; Run opens it.
func New(opt Options) *Window {
	app.ID = AppID
	if opt.Config == nil {
		opt.Config = config.Default()
	}
	if opt.Title == "" {
		opt.Title = "goatty"
	}
	cfg := opt.Config
	fs := opt.FontSize
	if fs == nil {
		fs = NewFontSize(cfg.Font.Size)
	}
	ww := &Win{
		opt:          opt,
		cfg:          cfg,
		bindings:     cfg.Bindings(),
		tag:          new(int),
		fontSize:     fs,
		title:        opt.Title,
		defaultShape: cursorShapes[cfg.Window.CursorShape],
		Painter: Painter{
			Shaper:      NewShaper(),
			Faces:       NewFaces(ResolveFamily(cfg.Font.Family), cfg.Font.Emoji),
			Theme:       NewTheme(cfg.Colors),
			noLigatures: !cfg.Font.Ligatures,
		},
		stop: make(chan struct{}),
	}
	ww.aw.Store(newGioWindow(opt.Title))
	ww.redraw = NewThrottle(frameInterval, func() { ww.gw().Invalidate() })
	fs.subscribe(ww.redraw.Kick)
	return &Window{ww: ww}
}

// cursorShapes maps [window] cursor_shape to the cursor drawn when the
// program asks for none.
var cursorShapes = map[string]grid.CursorShape{
	"block": grid.CursorBlock, "beam": grid.CursorBar, "underline": grid.CursorUnderline,
}

// newGioWindow makes a Gio window with GoATTY's title and starting size.
func newGioWindow(title string) *app.Window {
	w := new(app.Window)
	w.Option(app.Title(title), app.Size(unit.Dp(900), unit.Dp(560)))
	return w
}

// gw is the Gio window: it changes when the window is reopened.
func (ww *Win) gw() *app.Window { return ww.aw.Load() }

// Run shows term and runs the window until it closes.
func (w *Window) Run(term Terminal) error {
	w.ww.install(term)
	return w.ww.loop()
}

// SetTerminal shows another terminal from the next frame on. The old one is
// left as it is: closing or detaching it is the caller's job.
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

// Close closes the window.
func (w *Window) Close() {
	w.ww.closing.Store(true)
	w.ww.gw().Perform(system.ActionClose)
}

// Ask shows a yes/no question in a dialog over the middle of the window;
// No is the default. answer runs on its own goroutine.
func (w *Window) Ask(title, question string, answer func(yes bool)) {
	w.ww.post(func(ww *Win) {
		ww.push(&DialogState{Title: title, Question: question, answer: answer, Sel: 1})
	})
}

// Refresh redraws the window (after the tabs changed).
func (w *Window) Refresh() { w.ww.gw().Invalidate() }

// Status shows a message in the status line for a few seconds.
func (w *Window) Status(msg string) {
	w.ww.post(func(ww *Win) { ww.setStatus(msg) })
}
