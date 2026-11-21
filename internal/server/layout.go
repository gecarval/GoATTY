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
	y0, h  int    // first row and height of the pane's own rows
	title  string // the separator row above it ("" for the main pane)
	helper *helper
}

// layout is what a session's windows show: its terminal on top, helper
// panes stacked below, like tmux panes. With no helpers it is exactly the
// main terminal. Writer goroutines read it, the loop changes it: mu guards
// it.
type layout struct {
	mu         sync.Mutex
	main       *pane.Pane
	helpers    []*helper
	focus      int // 0 the main pane, i helpers[i-1]
	cols, rows int
	lastScroll int // the focused pane's scroll in the last Screen, for Text
	cellW      int // a cell's size in pixels, from the windows
	cellH      int
}

func newLayout(main *pane.Pane, cols, rows int) *layout {
	return &layout{main: main, cols: cols, rows: rows}
}

// regionsLocked splits the rows: helpers share about two fifths at the
// bottom, each under a one-row title.
func (l *layout) regionsLocked() []region {
	if len(l.helpers) == 0 {
		return []region{{p: l.main, y0: 0, h: l.rows}}
	}
	n := len(l.helpers)
	helperRows := max(l.rows*2/5, 4*n)
	helperRows = min(helperRows, l.rows-3) // keep 3 rows for the main pane
	each := max(helperRows/n, 2)
	mainH := max(l.rows-each*n, 1)
	rs := []region{{p: l.main, y0: 0, h: mainH}}
	y := mainH
	for i, h := range l.helpers {
		hh := each
		if i == n-1 {
			hh = l.rows - y // the last one takes what is left
		}
		title := "helper"
		if h.command != "" {
			title += " · " + h.command
		}
		if h.reason != "" {
			title += " · " + h.reason
		}
		rs = append(rs, region{p: h.pane, y0: y + 1, h: max(hh-1, 1), title: title, helper: h})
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
	l.mu.Lock()
	rs := l.regionsLocked()
	cols := l.cols
	l.mu.Unlock()
	for _, r := range rs {
		_ = r.p.Resize(cols, r.h)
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
	cols, rows, focus := l.cols, l.rows, l.focus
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
		if r.title != "" && r.y0 > 0 {
			drawTitle(s, r.y0-1, r.title, i == focus)
		}
		for y := 0; y < r.h && y < ps.Rows; y++ {
			copy(s.Row(r.y0 + y)[:min(cols, ps.Cols)], ps.Row(y))
			s.Wrapped[r.y0+y] = ps.Wrapped[y]
		}
		if i == 0 {
			s.Title = ps.Title
		}
		if i == focus {
			s.Cursor = ps.Cursor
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

// drawTitle draws a helper's separator row.
func drawTitle(s *grid.Screen, y int, title string, focused bool) {
	text := "── " + title + " "
	attr := grid.Faint
	if focused {
		attr = grid.Reverse | grid.Bold
	}
	row := s.Row(y)
	x := 0
	for _, r := range text {
		if x >= len(row) {
			break
		}
		row[x] = grid.Cell{Text: string(r), Attr: attr}
		x++
	}
	for ; x < len(row); x++ {
		row[x] = grid.Cell{Text: "─", Attr: attr}
	}
}

// HistoryLen is the focused pane's scrollback.
func (l *layout) HistoryLen() int {
	p, _ := l.focused()
	return p.HistoryLen()
}

// at maps a window row to its pane and that pane's row.
func (l *layout) at(y int) (region, int, bool) {
	for _, r := range l.regions() {
		if y >= r.y0 && y < r.y0+r.h {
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
	ra, ya, ok := l.at(a.Line - top)
	if !ok {
		return ""
	}
	rb, yb, ok := l.at(b.Line - top)
	if !ok || rb.p != ra.p {
		yb, b.Col = ra.h-1, 1<<20
	}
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
	r, y, ok := l.at(m.Y)
	if !ok {
		return false, nil
	}
	m.Y = y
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
