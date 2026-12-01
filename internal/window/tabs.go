package window

import (
	"image"
	"image/color"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

// Tab is one tab in the tab bar: an orchestrator and its specialists when
// [specialists] show = "tabs".
type Tab struct {
	Title  string
	Active bool   // the one the window shows
	State  string // its agent's state: done reads green, blocked or unknown red
}

// TabBarHeight is the bar's height in pixels for a cell height.
func TabBarHeight(ch int) int { return ch + ch/2 }

// DrawTabs draws Chrome-like tabs across the top: rounded top corners, the
// active tab joined to the terminal below, titles coloured by their agent's
// state. It records where each tab is, for clicks.
func (ww *Win) DrawTabs(ops *op.Ops, size image.Point, tabs []Tab) {
	p := &ww.Painter
	t := p.Theme
	cw, ch := p.M.CellW, p.M.CellH
	h := TabBarHeight(ch)
	bar := blend(t.Bg, t.fg, 0.03)
	FillRect(ops, image.Rect(0, 0, size.X, h+ww.Pad), bar)
	ww.tabRects = ww.tabRects[:0]
	x := ww.Pad
	maxW := (size.X - 2*ww.Pad) / max(len(tabs), 1)
	accent := t.palette[3]
	for _, tab := range tabs {
		w := min((utf8.RuneCountInString(tab.Title)+4)*cw, maxW, 28*cw)
		r := image.Rect(x, ww.Pad/2+ch/4, x+w-cw/3, h+ww.Pad)
		bg := blend(t.Bg, t.fg, 0.10)
		fg := blend(t.Bg, t.fg, 0.65)
		if tab.Active {
			bg, fg = t.Bg, t.fg
		}
		switch tab.State {
		case "done":
			fg = t.palette[2]
		case "blocked", "unknown":
			fg = t.palette[1]
		}
		roundTop(ops, r, ch/3, bg)
		if tab.Active {
			FillRect(ops, image.Rect(r.Min.X+ch/3, r.Min.Y, r.Max.X-ch/3, r.Min.Y+max(ch/10, 2)), accent)
		}
		title := tab.Title
		if room := (r.Dx() / cw) - 3; utf8.RuneCountInString(title) > room && room > 1 {
			title = string([]rune(title)[:room-1]) + "…"
		}
		cols := make([]int, utf8.RuneCountInString(title))
		for i := range cols {
			cols[i] = i
		}
		ty := r.Min.Y + (r.Dy()-ch)/2
		p.drawRun(ops, title, cols, runStyle{fg: fg, bold: tab.Active}, r.Min.X+cw*3/2, ty)
		ww.tabRects = append(ww.tabRects, r)
		x += w
	}
}

// roundTop fills r with its top corners rounded by radius.
func roundTop(ops *op.Ops, r image.Rectangle, radius int, c color.NRGBA) {
	rr := clip.RRect{Rect: r, NW: radius, NE: radius}
	paint.FillShape(ops, c, rr.Op(ops))
}

// tabAt returns the tab under a click, or -1.
func (ww *Win) tabAt(pos f32.Point) int {
	pt := image.Pt(int(pos.X), int(pos.Y))
	for i, r := range ww.tabRects {
		if pt.In(r) {
			return i
		}
	}
	return -1
}
