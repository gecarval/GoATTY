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
	Active bool // the one the window shows
	Alert  bool // its agent needs you
}

// tabBarHeight is the bar's height in pixels for a cell height.
func tabBarHeight(ch int) int { return ch + ch/2 }

// drawTabs draws Chrome-like tabs across the top: rounded top corners, the
// active tab joined to the terminal below, an orange dot on tabs that need
// you. It records where each tab is, for clicks.
func (ww *win) drawTabs(ops *op.Ops, size image.Point, tabs []Tab) {
	p := &ww.painter
	t := p.theme
	cw, ch := p.m.cellW, p.m.cellH
	h := tabBarHeight(ch)
	bar := blend(t.bg, t.fg, 0.03)
	fillRect(ops, image.Rect(0, 0, size.X, h+ww.pad), bar)
	ww.tabRects = ww.tabRects[:0]
	x := ww.pad
	maxW := (size.X - 2*ww.pad) / max(len(tabs), 1)
	accent := t.palette[3]
	for _, tab := range tabs {
		w := min((utf8.RuneCountInString(tab.Title)+4)*cw, maxW, 28*cw)
		r := image.Rect(x, ww.pad/2+ch/4, x+w-cw/3, h+ww.pad)
		bg := blend(t.bg, t.fg, 0.10)
		fg := blend(t.bg, t.fg, 0.65)
		if tab.Active {
			bg, fg = t.bg, t.fg
		}
		roundTop(ops, r, ch/3, bg)
		if tab.Active {
			fillRect(ops, image.Rect(r.Min.X+ch/3, r.Min.Y, r.Max.X-ch/3, r.Min.Y+max(ch/10, 2)), accent)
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
		if tab.Alert {
			d := max(ch/4, 4)
			cx, cy := r.Min.X+cw*3/4, ty+ch/2
			dot(ops, image.Pt(cx, cy), d, accent)
		}
		ww.tabRects = append(ww.tabRects, r)
		x += w
	}
}

// roundTop fills r with its top corners rounded by radius.
func roundTop(ops *op.Ops, r image.Rectangle, radius int, c color.NRGBA) {
	rr := clip.RRect{Rect: r, NW: radius, NE: radius}
	paint.FillShape(ops, c, rr.Op(ops))
}

// dot draws a filled circle of diameter d centred at c.
func dot(ops *op.Ops, center image.Point, d int, c color.NRGBA) {
	r := image.Rect(center.X-d/2, center.Y-d/2, center.X+d/2, center.Y+d/2)
	paint.FillShape(ops, c, clip.Ellipse(r).Op(ops))
}

// tabAt returns the tab under a click, or -1.
func (ww *win) tabAt(pos f32.Point) int {
	pt := image.Pt(int(pos.X), int(pos.Y))
	for i, r := range ww.tabRects {
		if pt.In(r) {
			return i
		}
	}
	return -1
}
