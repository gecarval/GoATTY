package server

import (
	"strings"
	"sync"

	"github.com/gecarval/GoATTY/internal/emu"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/pane"
)

// Helper is a helper pane: a terminal for typing input (passwords, prompts)
// under the session's own terminal (VISION §3.6).
type Helper struct {
	Pane    *pane.Pane
	id      string
	Command string // what runs; "" for a shell you opened yourself
	Reason  string
	by      string // who opened it: "you", or the agent's session
	// done gets the exit code and last lines when the program ends, for an
	// open_input_pane call waiting on it.
	done chan helperResult
}

type helperResult struct {
	code int
	tail string
}

// region is where a pane sits in the window.
type region struct {
	p      *pane.Pane
	X0, Y0 int // the pane's top-left cell in the window
	W, H   int // its size in cells
	helper *Helper
}

// Layout is what a session's windows show: its terminal, and at most one
// helper pane beside or under it, like a tmux split. With no helper it is
// exactly the main terminal. Writer goroutines read it, the loop changes
// it: mu guards it.
type Layout struct {
	mu         sync.Mutex
	main       *pane.Pane
	helpers    []*Helper // at most one
	focus      int       // 0 the main pane, 1 the helper
	cols, rows int
	lastScroll int    // the focused pane's scroll in the last Screen, for Text
	cellW      int    // a cell's size in pixels, from the windows
	cellH      int    //
	Split      string // "auto", "down" or "right" ([window] helper_split)
}

func NewLayout(main *pane.Pane, cols, rows int) *Layout {
	return &Layout{main: main, cols: cols, rows: rows, Split: "auto"}
}

// right reports whether the helper goes beside the terminal: always with
// "right", in a wide window with "auto".
func (l *Layout) right() bool {
	switch l.Split {
	case "right":
		return l.cols >= 40
	case "down":
		return false
	}
	return l.cols >= 3*l.rows && l.cols >= 100
}

// Chrome around a helper: below the terminal, a blank row and a thin rule;
// beside it, a margin, a thin rule column and a margin (and a rule row
// between stacked helpers).
const (
	downChrome  = 2
	rightChrome = 3
)

// regionsLocked places the terminal and the helpers: beside it (one
// column, helpers stacked in it) or under it (helpers one after another),
// each helper under its own title and rule.
func (l *Layout) regionsLocked() []region {
	n := len(l.helpers)
	if n == 0 {
		return []region{{p: l.main, W: l.cols, H: l.rows}}
	}
	if l.right() {
		hw := min(max(l.cols*2/5, 30), l.cols-20)
		mw := l.cols - hw - rightChrome
		rs := []region{{p: l.main, W: mw, H: l.rows}}
		each := max(l.rows/n, 3)
		y := 0
		for i, h := range l.helpers {
			hh := each
			if i == n-1 {
				hh = l.rows - y
			}
			top := 0
			if i > 0 || helperTitle(h) != "" {
				top = 1 // a rule between stacked helpers, or above an agent's
			}
			rs = append(rs, region{p: h.Pane, X0: mw + rightChrome, Y0: y + top, W: hw, H: max(hh-top, 1), helper: h})
			y += hh
		}
		return rs
	}
	area := min(max(l.rows*2/5, n*(downChrome+2)), l.rows-3)
	mh := max(l.rows-area, 1)
	rs := []region{{p: l.main, W: l.cols, H: mh}}
	each := max(area/n, downChrome+1)
	y := mh
	for i, h := range l.helpers {
		hh := each
		if i == n-1 {
			hh = l.rows - y
		}
		rs = append(rs, region{p: h.Pane, Y0: y + downChrome, W: l.cols, H: max(hh-downChrome, 1), helper: h})
		y += hh
	}
	return rs
}

func (l *Layout) Regions() []region {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.regionsLocked()
}

// resizeAll sizes every pane to its region.
func (l *Layout) resizeAll() {
	for _, r := range l.Regions() {
		_ = r.p.Resize(r.W, r.H)
	}
}

// Resize sets the window size.
func (l *Layout) Resize(cols, rows int) error {
	l.mu.Lock()
	l.cols, l.rows = max(cols, 1), max(rows, 1)
	l.mu.Unlock()
	l.resizeAll()
	return nil
}

func (l *Layout) focused() (*pane.Pane, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.focus > 0 && l.focus <= len(l.helpers) {
		return l.helpers[l.focus-1].Pane, l.focus
	}
	return l.main, 0
}

// Screen composes the panes.
func (l *Layout) Screen(scroll int) *grid.Screen {
	l.mu.Lock()
	rs := l.regionsLocked()
	cols, rows, focus, right := l.cols, l.rows, l.focus, l.right()
	l.mu.Unlock()
	if len(rs) == 1 {
		s := l.main.Screen(scroll)
		l.mu.Lock()
		l.lastScroll = s.Scroll
		l.mu.Unlock()
		return s
	}
	s := grid.NewScreen(cols, rows)
	for i, r := range rs {
		sc := 0
		if i == focus {
			sc = scroll
		}
		ps := r.p.Screen(sc)
		for y := 0; y < r.H && y < ps.Rows; y++ {
			row := s.Row(r.Y0 + y)
			copy(row[r.X0:min(r.X0+r.W, cols)], ps.Row(y))
			if r.X0 == 0 && r.W == cols {
				s.Wrapped[r.Y0+y] = ps.Wrapped[y]
			}
		}
		if r.helper != nil {
			drawHelperChrome(s, r, right, focus == i)
		}
		if i == 0 {
			s.Title = ps.Title
		}
		if i == focus {
			s.Cursor = ps.Cursor
			s.Cursor.X += r.X0
			s.Cursor.Y += r.Y0
			s.Modes = ps.Modes
			s.Scroll, s.History = ps.Scroll, ps.History
			l.mu.Lock()
			l.lastScroll = ps.Scroll
			l.mu.Unlock()
		}
	}
	return s
}

// helperTitle says what an agent's helper runs and why ("" for a shell
// you opened yourself: the frame says enough).
func helperTitle(h *Helper) string {
	t := h.Command
	if h.Reason != "" {
		if t != "" {
			t += " · "
		}
		t += h.Reason
	}
	return t
}

// drawHelperChrome draws the quiet frame of a helper: a dim thin rule
// between it and the terminal (a rule column beside it). Only a helper an
// agent opened says, inside the rule, what it runs and why.
func drawHelperChrome(s *grid.Screen, r region, right, focused bool) {
	dim := grid.Cell{FG: grid.Indexed(8)}
	text := dim
	if focused {
		text = grid.Cell{FG: grid.Indexed(7)}
	}
	put := func(x, y int, str string, c grid.Cell, maxX int) {
		for _, ch := range str {
			if x >= maxX {
				break
			}
			cell := c
			cell.Text = string(ch)
			s.Set(x, y, cell)
			x++
		}
	}
	title := helperTitle(r.helper)
	if right {
		for y := 0; y < s.Rows; y++ {
			put(r.X0-2, y, "│", dim, s.Cols)
		}
		if r.Y0 > 0 {
			for x := r.X0; x < r.X0+r.W; x++ {
				put(x, r.Y0-1, "─", dim, s.Cols)
			}
		}
		if title != "" && r.Y0 > 0 {
			put(r.X0+2, r.Y0-1, " "+title+" ", text, r.X0+r.W-2)
		}
		return
	}
	for x := 0; x < s.Cols; x++ {
		put(x, r.Y0-1, "─", dim, s.Cols)
	}
	if title != "" {
		put(2, r.Y0-1, " "+title+" ", text, s.Cols-2)
	}
}

// HistoryLen is the focused pane's scrollback.
func (l *Layout) HistoryLen() int {
	p, _ := l.focused()
	return p.HistoryLen()
}

// at maps a window cell to its pane and that pane's row.
func (l *Layout) at(x, y int) (region, int, bool) {
	for _, r := range l.Regions() {
		if y >= r.Y0 && y < r.Y0+r.H && x >= r.X0 && x < r.X0+r.W {
			return r, y - r.Y0, true
		}
	}
	return region{}, 0, false
}

// Text returns selected text. With helpers, positions are mapped to the pane
// under them; a selection stays inside one pane.
func (l *Layout) Text(a, b input.Pos) string {
	l.mu.Lock()
	n := len(l.helpers)
	l.mu.Unlock()
	if n == 0 {
		return l.main.Text(a, b)
	}
	if b.Before(a) {
		a, b = b, a
	}
	fp, _ := l.focused()
	l.mu.Lock()
	top := fp.HistoryLen() - l.lastScroll // the absolute line of window row 0
	l.mu.Unlock()
	ra, ya, ok := l.at(a.Col, a.Line-top)
	if !ok {
		return ""
	}
	rb, yb, ok := l.at(min(max(b.Col, ra.X0), ra.X0+ra.W-1), b.Line-top)
	if !ok || rb.p != ra.p {
		yb, b.Col = ra.H-1, ra.X0+ra.W-1
	}
	a.Col -= ra.X0
	b.Col = min(b.Col-ra.X0, ra.W-1)
	base := ra.p.HistoryLen()
	if ra.p == fp {
		l.mu.Lock()
		base -= l.lastScroll
		l.mu.Unlock()
	}
	return ra.p.Text(input.Pos{Line: base + ya, Col: a.Col}, input.Pos{Line: base + yb, Col: b.Col})
}

// Key, Paste: to the focused pane.
func (l *Layout) Key(k input.Key) error {
	p, _ := l.focused()
	return p.Key(k)
}

func (l *Layout) Paste(text string) error {
	p, _ := l.focused()
	return p.Paste(text)
}

// Mouse goes to the pane under the pointer.
func (l *Layout) Mouse(m input.Mouse) (bool, error) {
	r, y, ok := l.at(m.X, m.Y)
	if !ok {
		return false, nil
	}
	m.X, m.Y = m.X-r.X0, y
	return r.p.Mouse(m)
}

// AddHelper adds a helper pane at the bottom and focuses it.
func (l *Layout) AddHelper(h *Helper) {
	l.mu.Lock()
	if l.cellW > 0 {
		_ = h.Pane.SetCellSize(l.cellW, l.cellH)
	}
	l.helpers = append(l.helpers, h)
	l.focus = len(l.helpers)
	l.mu.Unlock()
	l.resizeAll()
}

// removeHelper takes a helper away; focus returns to the main pane.
func (l *Layout) removeHelper(id string) *Helper {
	l.mu.Lock()
	var gone *Helper
	for i, h := range l.helpers {
		if h.id == id {
			gone = h
			l.helpers = append(l.helpers[:i], l.helpers[i+1:]...)
			break
		}
	}
	l.focus = min(l.focus, len(l.helpers))
	if gone != nil {
		l.focus = 0
	}
	l.mu.Unlock()
	if gone != nil {
		l.resizeAll()
	}
	return gone
}

// cycle moves the focus by dir (+1 next, -1 previous).
func (l *Layout) cycle(dir int) {
	l.mu.Lock()
	n := len(l.helpers) + 1
	l.focus = ((l.focus+dir)%n + n) % n
	l.mu.Unlock()
}

// focusedHelper returns the focused helper, or nil.
func (l *Layout) focusedHelper() *Helper {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.focus > 0 && l.focus <= len(l.helpers) {
		return l.helpers[l.focus-1]
	}
	return nil
}

// helperList returns the helpers.
func (l *Layout) helperList() []*Helper {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]*Helper(nil), l.helpers...)
}

// tailOf returns a pane's last lines with text.
func tailOf(p *pane.Pane, n int) string {
	return strings.Join(p.TailText(n), "\n")
}

// SetCellSize tells every pane a cell's size in pixels.
func (l *Layout) SetCellSize(w, h int) {
	l.mu.Lock()
	l.cellW, l.cellH = w, h
	ps := []*pane.Pane{l.main}
	for _, hp := range l.helpers {
		ps = append(ps, hp.Pane)
	}
	l.mu.Unlock()
	for _, p := range ps {
		_ = p.SetCellSize(w, h)
	}
}

// Picture finds a picture by id in the panes.
func (l *Layout) Picture(id uint32) *emu.Picture {
	l.mu.Lock()
	ps := []*pane.Pane{l.main}
	for _, hp := range l.helpers {
		ps = append(ps, hp.Pane)
	}
	l.mu.Unlock()
	for _, p := range ps {
		if pic := p.Picture(id); pic != nil {
			return pic
		}
	}
	return nil
}

// layoutFor makes a session's layout with the configured helper split.
func (s *Server) layoutFor(main *pane.Pane, cols, rows int) *Layout {
	l := NewLayout(main, cols, rows)
	if s.cfg.Window.HelperSplit != "" {
		l.Split = s.cfg.Window.HelperSplit
	}
	return l
}
