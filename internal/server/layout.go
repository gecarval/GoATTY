package server

import (
	"strings"
	"sync"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
)

// helper is a helper pane: a terminal for typing input (passwords, prompts)
// under the session's own terminal (VISION §3.6).
type helper struct {
	pane    *pane.Pane
	id      string
	command string // what runs; "" for a shell you opened yourself
	reason  string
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
	x0, y0 int // the pane's top-left cell in the window
	w, h   int // its size in cells
	helper *helper
}

// layout is what a session's windows show: its terminal, and at most one
// helper pane beside or under it, like a tmux split. With no helper it is
// exactly the main terminal. Writer goroutines read it, the loop changes
// it: mu guards it.
type layout struct {
	mu         sync.Mutex
	main       *pane.Pane
	helpers    []*helper // at most one
	focus      int       // 0 the main pane, 1 the helper
	cols, rows int
	lastScroll int    // the focused pane's scroll in the last Screen, for Text
	cellW      int    // a cell's size in pixels, from the windows
	cellH      int    //
	split      string // "auto", "down" or "right" ([window] helper_split)
}

func newLayout(main *pane.Pane, cols, rows int) *layout {
	return &layout{main: main, cols: cols, rows: rows, split: "auto"}
}

// right reports whether the helper goes beside the terminal: always with
// "right", in a wide window with "auto".
func (l *layout) right() bool {
	switch l.split {
	case "right":
		return l.cols >= 40
	case "down":
		return false
	}
	return l.cols >= 3*l.rows && l.cols >= 100
}

// Chrome around a helper: below the terminal, a blank margin row, a title
// row and a thin rule; beside it, a margin, a thin rule and a margin, with
// the title and its rule on top of the helper's column.
const (
	downChrome  = 3
	rightChrome = 3
)

// regionsLocked places the terminal and the helpers: beside it (one
// column, helpers stacked in it) or under it (helpers one after another),
// each helper under its own title and rule.
func (l *layout) regionsLocked() []region {
	n := len(l.helpers)
	if n == 0 {
		return []region{{p: l.main, w: l.cols, h: l.rows}}
	}
	if l.right() {
		hw := min(max(l.cols*2/5, 30), l.cols-20)
		mw := l.cols - hw - rightChrome
		rs := []region{{p: l.main, w: mw, h: l.rows}}
		each := max(l.rows/n, 3)
		y := 0
		for i, h := range l.helpers {
			hh := each
			if i == n-1 {
				hh = l.rows - y
			}
			rs = append(rs, region{p: h.pane, x0: mw + rightChrome, y0: y + 2, w: hw, h: max(hh-2, 1), helper: h})
			y += hh
		}
		return rs
	}
	area := min(max(l.rows*2/5, n*(downChrome+2)), l.rows-3)
	mh := max(l.rows-area, 1)
	rs := []region{{p: l.main, w: l.cols, h: mh}}
	each := max(area/n, downChrome+1)
	y := mh
	for i, h := range l.helpers {
		hh := each
		if i == n-1 {
			hh = l.rows - y
		}
		rs = append(rs, region{p: h.pane, y0: y + downChrome, w: l.cols, h: max(hh-downChrome, 1), helper: h})
		y += hh
	}
	return rs
}

func (l *layout) regions() []region {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.regionsLocked()
}

// resizeAll sizes every pane to its region.
func (l *layout) resizeAll() {
	for _, r := range l.regions() {
		_ = r.p.Resize(r.w, r.h)
	}
}

// Resize sets the window size.
func (l *layout) Resize(cols, rows int) error {
	l.mu.Lock()
	l.cols, l.rows = max(cols, 1), max(rows, 1)
	l.mu.Unlock()
	l.resizeAll()
	return nil
}

func (l *layout) focused() (*pane.Pane, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.focus > 0 && l.focus <= len(l.helpers) {
		return l.helpers[l.focus-1].pane, l.focus
	}
	return l.main, 0
}

// Screen composes the panes.
func (l *layout) Screen(scroll int) *grid.Screen {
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
		for y := 0; y < r.h && y < ps.Rows; y++ {
			row := s.Row(r.y0 + y)
			copy(row[r.x0:min(r.x0+r.w, cols)], ps.Row(y))
			if r.x0 == 0 && r.w == cols {
				s.Wrapped[r.y0+y] = ps.Wrapped[y]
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
			s.Cursor.X += r.x0
			s.Cursor.Y += r.y0
			s.Modes = ps.Modes
			s.Scroll, s.History = ps.Scroll, ps.History
			l.mu.Lock()
			l.lastScroll = ps.Scroll
			l.mu.Unlock()
		}
	}
	return s
}

// helperTitle is a helper's title: what runs there and why.
func helperTitle(h *helper) string {
	t := "helper"
	if h.command != "" {
		t += " · " + h.command
	}
	if h.reason != "" {
		t += " · " + h.reason
	}
	return t
}

// drawHelperChrome draws the quiet frame around a helper: a dim thin rule,
// the title (bright when the helper has focus, dim otherwise) and the key
// that closes it, with blank margins so the terminal above can breathe.
func drawHelperChrome(s *grid.Screen, r region, right, focused bool) {
	dim := grid.Cell{FG: grid.Indexed(8)}
	titleStyle := grid.Cell{FG: grid.Indexed(8)}
	if focused {
		titleStyle = grid.Cell{Attr: grid.Bold}
	}
	put := func(x, y int, text string, c grid.Cell, maxX int) int {
		for _, ch := range text {
			if x >= maxX {
				break
			}
			cell := c
			cell.Text = string(ch)
			s.Set(x, y, cell)
			x++
		}
		return x
	}
	hint := "ctrl+shift+w closes"
	if right {
		sep := r.x0 - 2
		for y := 0; y < s.Rows; y++ {
			put(sep, y, "│", dim, s.Cols)
		}
		end := r.x0 + r.w
		put(r.x0, r.y0-2, helperTitle(r.helper), titleStyle, end-len(hint)-2)
		put(end-len(hint), r.y0-2, hint, dim, end)
		for x := r.x0; x < end; x++ {
			put(x, r.y0-1, "─", dim, end)
		}
		return
	}
	ty := r.y0 - 2
	put(1, ty, helperTitle(r.helper), titleStyle, s.Cols-len(hint)-3)
	put(s.Cols-len(hint)-1, ty, hint, dim, s.Cols)
	for x := 0; x < s.Cols; x++ {
		put(x, r.y0-1, "─", dim, s.Cols)
	}
}

// HistoryLen is the focused pane's scrollback.
func (l *layout) HistoryLen() int {
	p, _ := l.focused()
	return p.HistoryLen()
}

// at maps a window cell to its pane and that pane's row.
func (l *layout) at(x, y int) (region, int, bool) {
	for _, r := range l.regions() {
		if y >= r.y0 && y < r.y0+r.h && x >= r.x0 && x < r.x0+r.w {
			return r, y - r.y0, true
		}
	}
	return region{}, 0, false
}

// Text returns selected text. With helpers, positions are mapped to the pane
// under them; a selection stays inside one pane.
func (l *layout) Text(a, b input.Pos) string {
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
	rb, yb, ok := l.at(min(max(b.Col, ra.x0), ra.x0+ra.w-1), b.Line-top)
	if !ok || rb.p != ra.p {
		yb, b.Col = ra.h-1, ra.x0+ra.w-1
	}
	a.Col -= ra.x0
	b.Col = min(b.Col-ra.x0, ra.w-1)
	base := ra.p.HistoryLen()
	if ra.p == fp {
		l.mu.Lock()
		base -= l.lastScroll
		l.mu.Unlock()
	}
	return ra.p.Text(input.Pos{Line: base + ya, Col: a.Col}, input.Pos{Line: base + yb, Col: b.Col})
}

// Key, Paste: to the focused pane.
func (l *layout) Key(k input.Key) error {
	p, _ := l.focused()
	return p.Key(k)
}

func (l *layout) Paste(text string) error {
	p, _ := l.focused()
	return p.Paste(text)
}

// Mouse goes to the pane under the pointer.
func (l *layout) Mouse(m input.Mouse) (bool, error) {
	r, y, ok := l.at(m.X, m.Y)
	if !ok {
		return false, nil
	}
	m.X, m.Y = m.X-r.x0, y
	return r.p.Mouse(m)
}

// addHelper adds a helper pane at the bottom and focuses it.
func (l *layout) addHelper(h *helper) {
	l.mu.Lock()
	if l.cellW > 0 {
		_ = h.pane.SetCellSize(l.cellW, l.cellH)
	}
	l.helpers = append(l.helpers, h)
	l.focus = len(l.helpers)
	l.mu.Unlock()
	l.resizeAll()
}

// removeHelper takes a helper away; focus returns to the main pane.
func (l *layout) removeHelper(id string) *helper {
	l.mu.Lock()
	var gone *helper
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
func (l *layout) cycle(dir int) {
	l.mu.Lock()
	n := len(l.helpers) + 1
	l.focus = ((l.focus+dir)%n + n) % n
	l.mu.Unlock()
}

// focusedHelper returns the focused helper, or nil.
func (l *layout) focusedHelper() *helper {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.focus > 0 && l.focus <= len(l.helpers) {
		return l.helpers[l.focus-1]
	}
	return nil
}

// helperList returns the helpers.
func (l *layout) helperList() []*helper {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]*helper(nil), l.helpers...)
}

// tailOf returns a pane's last lines with text.
func tailOf(p *pane.Pane, n int) string {
	return strings.Join(p.TailText(n), "\n")
}

// SetCellSize tells every pane a cell's size in pixels.
func (l *layout) SetCellSize(w, h int) {
	l.mu.Lock()
	l.cellW, l.cellH = w, h
	ps := []*pane.Pane{l.main}
	for _, hp := range l.helpers {
		ps = append(ps, hp.pane)
	}
	l.mu.Unlock()
	for _, p := range ps {
		_ = p.SetCellSize(w, h)
	}
}

// Picture finds a picture by id in the panes.
func (l *layout) Picture(id uint32) *emu.Picture {
	l.mu.Lock()
	ps := []*pane.Pane{l.main}
	for _, hp := range l.helpers {
		ps = append(ps, hp.pane)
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
func (s *Server) layoutFor(main *pane.Pane, cols, rows int) *layout {
	l := newLayout(main, cols, rows)
	if s.cfg.Window.HelperSplit != "" {
		l.split = s.cfg.Window.HelperSplit
	}
	return l
}
