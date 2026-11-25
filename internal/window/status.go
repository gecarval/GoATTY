package window

import (
	"image"
	"image/color"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/op"
)

// The status line is the window's last row. Its left side shows, by
// priority: a paste waiting for confirmation, a recent message, how far the
// view is scrolled back, or the program's title. Its right side is
// Options.Status (session · state · windows).

// statusFor is how long a message stays in the status line.
const statusFor = 3 * time.Second

// setStatus shows a message in the status line for a few seconds. Loop
// only; other goroutines use Window.Status.
func (ww *win) setStatus(msg string) {
	ww.status = msg
	ww.statusUntil = time.Now().Add(statusFor)
	time.AfterFunc(statusFor+100*time.Millisecond, ww.gw().Invalidate)
}

// statusLeft is the left side of the status line.
func (ww *win) statusLeft() string {
	switch {
	case ww.pendPaste != "":
		return "paste " + itoa(strings.Count(ww.pendPaste, "\n")+1) + " lines? Enter pastes, Esc cancels"
	case time.Now().Before(ww.statusUntil):
		return ww.status
	case ww.scr.Scroll > 0:
		return "scrollback: " + itoa(ww.scr.Scroll) + " lines up"
	}
	return ww.scr.Title
}

// drawStatus draws the status line under the grid.
func (ww *win) drawStatus(ops *op.Ops, size image.Point) {
	p := &ww.painter
	t := p.theme
	ch := p.m.cellH
	y0 := size.Y - ww.pad - ch
	fillRect(ops, image.Rect(0, y0-ww.pad/2, size.X, size.Y), blend(t.bg, t.fg, 0.08))

	dim := blend(t.bg, t.fg, 0.7)
	maxCols := max((size.X-2*ww.pad)/p.m.cellW, 1)
	ww.statusText(ops, ww.statusLeft(), 0, maxCols, y0, dim)
	if ww.opt.Status != nil {
		if right := ww.opt.Status(); right != "" {
			n := utf8.RuneCountInString(right)
			ww.statusText(ops, right, max(maxCols-n, 0), maxCols, y0, dim)
		}
	}
}

// statusText draws s from column col, cut at maxCols.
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
