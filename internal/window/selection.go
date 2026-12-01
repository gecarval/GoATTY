package window

import (
	"strings"
	"unicode"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
)

// selMode is what a click selects: characters, words (double click) or
// lines (triple click).
type selMode int

const (
	selChar selMode = iota
	SelWord
	SelLine
)

// Selection is the mouse selection, in absolute lines so it stays on its
// text while the view scrolls.
type Selection struct {
	Active   bool
	dragging bool
	Mode     selMode
	Anchor   input.Pos
	Head     input.Pos
}

// wordChars are the characters that belong to a word besides letters and
// digits, so a double click takes a whole path or URL.
const wordChars = "@-./_~?&=%+#:"

func isWordChar(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(wordChars, r) {
			return false
		}
	}
	return true
}

// screenRow returns the visible row of an absolute line, or -1.
func screenRow(s *grid.Screen, line int) int {
	y := line - (s.History - s.Scroll)
	if y < 0 || y >= s.Rows {
		return -1
	}
	return y
}

// RangeOn returns the selected range, expanded to words or lines using the
// visible screen.
func (sel *Selection) RangeOn(s *grid.Screen) SelRange {
	if !sel.Active {
		return SelRange{}
	}
	a, b := sel.Anchor, sel.Head
	if b.Before(a) {
		a, b = b, a
	}
	switch sel.Mode {
	case SelWord:
		a = wordEdge(s, a, -1)
		b = wordEdge(s, b, +1)
	case SelLine:
		a = lineEdge(s, a, -1)
		b = lineEdge(s, b, +1)
	}
	return SelRange{A: a, B: b, OK: true}
}

// wordEdge moves p to the start (dir -1) or end (dir +1) of its word.
func wordEdge(s *grid.Screen, p input.Pos, dir int) input.Pos {
	y := screenRow(s, p.Line)
	if y < 0 {
		return p
	}
	row := s.Row(y)
	if p.Col < 0 || p.Col >= len(row) || !isWordChar(row[p.Col].Text) {
		return p
	}
	x := p.Col
	for {
		nx := x + dir
		if nx >= 0 && nx < len(row) && (row[nx].Cont || isWordChar(row[nx].Text)) {
			x = nx
			continue
		}
		break
	}
	if dir > 0 && x+1 < len(row) && row[x].Wide {
		x++
	}
	return input.Pos{Line: p.Line, Col: x}
}

// lineEdge moves p to the start (dir -1) or end (dir +1) of its logical line:
// soft-wrapped rows count as one line.
func lineEdge(s *grid.Screen, p input.Pos, dir int) input.Pos {
	y := screenRow(s, p.Line)
	if y < 0 {
		if dir < 0 {
			return input.Pos{Line: p.Line}
		}
		return input.Pos{Line: p.Line, Col: s.Cols - 1}
	}
	if dir < 0 {
		for y > 0 && s.Wrapped[y-1] {
			y--
		}
		return input.Pos{Line: p.Line - (screenRow(s, p.Line) - y), Col: 0}
	}
	start := y
	for y < s.Rows-1 && s.Wrapped[y] {
		y++
	}
	return input.Pos{Line: p.Line + (y - start), Col: s.Cols - 1}
}
