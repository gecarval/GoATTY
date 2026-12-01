package window

import (
	"image"
	"sync"

	"github.com/gecarval/GoATTY/internal/emu"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
)

// Terminal is what a window shows and types into. In one process it is a
// local pane (Local); once the server exists it is a session on the server.
type Terminal interface {
	// Screen returns the current picture. The window only reads it.
	Screen() *grid.Screen
	// SetNotify sets a function called when the screen may have changed or
	// the terminal ended. It must not block.
	SetNotify(fn func())
	// Key sends a key press; Paste sends pasted text (made safe by the
	// terminal); Mouse sends a mouse event and reports whether the program
	// took it.
	Key(k input.Key)
	Paste(text string)
	Mouse(m input.Mouse) bool
	// Resize asks for a size in cells.
	Resize(cols, rows int)
	// ScrollBy moves the viewport back (positive) or forward (negative) by
	// lines; ScrollTo sets it (0 = live).
	ScrollBy(lines int)
	ScrollTo(lines int)
	// Text returns the text between two positions (selection copy).
	Text(a, b input.Pos) string
	// Done is closed when the terminal ended (its program exited).
	Done() <-chan struct{}
	// Close is called when the window closes.
	Close()
}

// CellSizer is a terminal that wants a cell's size in pixels (for images).
type CellSizer interface{ SetCellSize(w, h int) }

// PictureSource is a terminal that shows pictures (kitty graphics, sixel).
type PictureSource interface {
	// Picture returns a picture and how many cells it covers; nil while
	// unknown.
	Picture(id uint32) (img image.Image, cols, rows int)
}

// Source is a terminal in this process: a pane, or one of GoATTY's own
// screens (pane.Program).
type Source interface {
	Key(k input.Key) error
	Paste(text string) error
	Mouse(m input.Mouse) (bool, error)
	Resize(cols, rows int) error
	Screen(scroll int) *grid.Screen
	HistoryLen() int
	Text(a, b input.Pos) string
	Done() <-chan struct{}
	Close()
}

// Local is a Terminal over a Source in the same process.
type Local struct {
	src Source

	mu       sync.Mutex
	scroll   int
	lastHist int
	notify   func()
}

// NewLocal returns a Terminal over src. Call Changed from the source's
// change callback so the window redraws.
func NewLocal(src Source) *Local {
	l := &Local{src: src}
	go func() {
		<-src.Done()
		l.Changed()
	}()
	return l
}

// Changed tells the window the screen changed.
func (l *Local) Changed() {
	l.mu.Lock()
	fn := l.notify
	l.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// SetNotify sets the change function.
func (l *Local) SetNotify(fn func()) {
	l.mu.Lock()
	l.notify = fn
	l.mu.Unlock()
}

// Screen returns the viewport. While scrolled back it stays on the same
// lines as new output arrives.
func (l *Local) Screen() *grid.Screen {
	hist := l.src.HistoryLen()
	l.mu.Lock()
	if l.scroll > 0 && hist > l.lastHist {
		l.scroll += hist - l.lastHist
	}
	l.lastHist = hist
	scroll := l.scroll
	l.mu.Unlock()
	s := l.src.Screen(scroll)
	l.mu.Lock()
	l.scroll = s.Scroll // clamped by the emulator
	l.mu.Unlock()
	return s
}

// Key sends a key press and returns the viewport to the live screen.
func (l *Local) Key(k input.Key) {
	l.ScrollTo(0)
	_ = l.src.Key(k)
}

// Paste sends pasted text and returns to the live screen.
func (l *Local) Paste(text string) {
	l.ScrollTo(0)
	_ = l.src.Paste(text)
}

// Mouse sends a mouse event.
func (l *Local) Mouse(m input.Mouse) bool {
	ok, _ := l.src.Mouse(m)
	return ok
}

// Resize asks for a new size.
func (l *Local) Resize(cols, rows int) { _ = l.src.Resize(cols, rows) }

// ScrollBy moves the viewport.
func (l *Local) ScrollBy(lines int) {
	l.mu.Lock()
	l.scroll = max(l.scroll+lines, 0)
	l.mu.Unlock()
	l.Changed()
}

// ScrollTo sets the viewport.
func (l *Local) ScrollTo(lines int) {
	l.mu.Lock()
	changed := l.scroll != lines
	l.scroll = max(lines, 0)
	l.mu.Unlock()
	if changed {
		l.Changed()
	}
}

// Text returns the text between two positions.
func (l *Local) Text(a, b input.Pos) string { return l.src.Text(a, b) }

// Done is closed when the program exited.
func (l *Local) Done() <-chan struct{} { return l.src.Done() }

// Close hangs up the program.
func (l *Local) Close() { l.src.Close() }

// SetCellSize passes a cell's size in pixels to the source.
func (l *Local) SetCellSize(w, h int) {
	if cs, ok := l.src.(interface{ SetCellSize(w, h int) error }); ok {
		_ = cs.SetCellSize(w, h)
	}
}

// Picture returns a picture from the source.
func (l *Local) Picture(id uint32) (image.Image, int, int) {
	if ps, ok := l.src.(interface{ Picture(id uint32) *emu.Picture }); ok {
		if p := ps.Picture(id); p != nil {
			return p.Img, p.Cols, p.Rows
		}
	}
	return nil, 0, 0
}

// Blank is an empty terminal, behind a menu when a window opens before it
// shows a session.
type Blank struct {
	mu   sync.Mutex
	scr  *grid.Screen
	done chan struct{}
	once sync.Once
}

// NewBlank returns an empty terminal.
func NewBlank() *Blank { return &Blank{scr: grid.NewScreen(1, 1), done: make(chan struct{})} }

// Screen returns the empty screen.
func (b *Blank) Screen() *grid.Screen {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.scr.Clone()
}

// SetNotify does nothing: a blank terminal never changes.
func (b *Blank) SetNotify(func()) {}

// Key, Paste and the rest do nothing.
func (b *Blank) Key(input.Key)              {}
func (b *Blank) Paste(string)               {}
func (b *Blank) Mouse(input.Mouse) bool     { return false }
func (b *Blank) ScrollBy(int)               {}
func (b *Blank) ScrollTo(int)               {}
func (b *Blank) Text(_, _ input.Pos) string { return "" }

// Resize keeps the size, so the window lays out as usual.
func (b *Blank) Resize(cols, rows int) {
	b.mu.Lock()
	b.scr = grid.NewScreen(cols, rows)
	b.mu.Unlock()
}

// Done is closed by Close.
func (b *Blank) Done() <-chan struct{} { return b.done }

// Close ends it.
func (b *Blank) Close() { b.once.Do(func() { close(b.done) }) }
