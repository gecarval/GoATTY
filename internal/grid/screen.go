package grid

import "slices"

// Screen is one picture of what a window shows: the viewport (the screen, or
// part of the scrollback when scrolled back), the cursor and the modes.
type Screen struct {
	Cols    int
	Rows    int
	Cells   []Cell // Rows*Cols, row by row
	Wrapped []bool // Wrapped[y]: row y continues on row y+1 (a soft wrap)
	Cursor  Cursor
	Modes   Modes
	Title   string
	Scroll  int // lines scrolled back from the bottom; 0 = live
	History int // lines in the scrollback
}

// NewScreen returns a blank screen of cols×rows cells.
func NewScreen(cols, rows int) *Screen {
	cols, rows = max(cols, 1), max(rows, 1)
	return &Screen{
		Cols:    cols,
		Rows:    rows,
		Cells:   make([]Cell, cols*rows),
		Wrapped: make([]bool, rows),
	}
}

// At returns the cell at column x, row y, or a blank outside the screen.
func (s *Screen) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= s.Cols || y >= s.Rows {
		return Cell{}
	}
	return s.Cells[y*s.Cols+x]
}

// Set writes the cell at column x, row y; outside the screen it does nothing.
func (s *Screen) Set(x, y int, c Cell) {
	if x < 0 || y < 0 || x >= s.Cols || y >= s.Rows {
		return
	}
	s.Cells[y*s.Cols+x] = c
}

// Row returns row y's cells (shared with the screen, for reading).
func (s *Screen) Row(y int) []Cell {
	if y < 0 || y >= s.Rows {
		return nil
	}
	return s.Cells[y*s.Cols : (y+1)*s.Cols]
}

// Clone returns a deep copy.
func (s *Screen) Clone() *Screen {
	c := *s
	c.Cells = slices.Clone(s.Cells)
	c.Wrapped = slices.Clone(s.Wrapped)
	return &c
}

// Span is a run of changed cells in one row, starting at column X.
type Span struct {
	Y     int    `json:"y"`
	X     int    `json:"x"`
	Cells []Cell `json:"cells"`
}

// Frame is what changed between two Screens. A Full frame replaces the whole
// grid (on attach, and after a resize).
type Frame struct {
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	Full    bool   `json:"full,omitempty"`
	Spans   []Span `json:"spans,omitempty"`
	Wrapped []bool `json:"wrapped,omitempty"` // sent whole when any row changed
	Cursor  Cursor `json:"cursor"`
	Modes   Modes  `json:"modes"`
	Title   string `json:"title,omitempty"`
	Scroll  int    `json:"scroll,omitempty"`
	History int    `json:"history,omitempty"`
}

// CellCount returns how many cells the frame carries.
func (f *Frame) CellCount() int {
	n := 0
	for _, sp := range f.Spans {
		n += len(sp.Cells)
	}
	return n
}

// spanGap is how many unchanged cells may sit inside one span: sending a few
// unchanged cells is cheaper than starting another span.
const spanGap = 3

// Diff returns the frame that turns old into cur, and whether anything
// changed. A nil old, or one of another size, gives a Full frame.
func Diff(old, cur *Screen) (Frame, bool) {
	f := Frame{
		Cols: cur.Cols, Rows: cur.Rows,
		Cursor: cur.Cursor, Modes: cur.Modes, Title: cur.Title,
		Scroll: cur.Scroll, History: cur.History,
	}
	if old == nil || old.Cols != cur.Cols || old.Rows != cur.Rows {
		f.Full = true
		for y := range cur.Rows {
			f.Spans = append(f.Spans, Span{Y: y, X: 0, Cells: slices.Clone(cur.Row(y))})
		}
		f.Wrapped = slices.Clone(cur.Wrapped)
		return f, true
	}
	for y := range cur.Rows {
		a, b := old.Row(y), cur.Row(y)
		start, last := -1, -1
		flush := func() {
			if start >= 0 {
				f.Spans = append(f.Spans, Span{Y: y, X: start, Cells: slices.Clone(b[start : last+1])})
				start = -1
			}
		}
		for x := range b {
			if a[x] == b[x] {
				continue
			}
			if start >= 0 && x-last > spanGap+1 {
				flush()
			}
			if start < 0 {
				start = x
			}
			last = x
		}
		flush()
	}
	if !slices.Equal(old.Wrapped, cur.Wrapped) {
		f.Wrapped = slices.Clone(cur.Wrapped)
	}
	changed := len(f.Spans) > 0 || f.Wrapped != nil || old.Cursor != cur.Cursor ||
		old.Modes != cur.Modes || old.Title != cur.Title ||
		old.Scroll != cur.Scroll || old.History != cur.History
	return f, changed
}

// Apply brings the screen up to date with a frame made by Diff.
func (s *Screen) Apply(f Frame) {
	if f.Full || f.Cols != s.Cols || f.Rows != s.Rows {
		*s = *NewScreen(f.Cols, f.Rows)
	}
	for _, sp := range f.Spans {
		for i, c := range sp.Cells {
			s.Set(sp.X+i, sp.Y, c)
		}
	}
	if f.Wrapped != nil {
		copy(s.Wrapped, f.Wrapped)
	}
	s.Cursor, s.Modes, s.Title = f.Cursor, f.Modes, f.Title
	s.Scroll, s.History = f.Scroll, f.History
}
