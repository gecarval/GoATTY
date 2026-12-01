package window

import (
	"image"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/gecarval/GoaTTY/internal/grid"
)

// An overlay is a box drawn over the terminal that takes the input while it
// is open: GoATTY's dialogs, menus and prompts.
//
// Overlays are the window's input states. The window keeps them in a stack
// and hands every key, text and pointer event to the one on top; the
// terminal gets input only when the stack is empty. Each overlay decides
// when it is done and removes itself with win.dismiss.
type overlay interface {
	Draw(ww *Win, ops *op.Ops, size image.Point)
	onKey(ww *Win, e key.Event)
	onText(ww *Win, text string)
	onPointer(ww *Win, e pointer.Event)
	// closed releases what the overlay holds. The window calls it once,
	// when the overlay leaves the stack.
	closed()
}

// push opens o on top of the other overlays. Loop only.
func (ww *Win) push(o overlay) {
	ww.overlays = append(ww.overlays, o)
	ww.redraw.Kick()
}

// topOverlay returns the overlay that takes the input, or nil.
func (ww *Win) topOverlay() overlay {
	if len(ww.overlays) == 0 {
		return nil
	}
	return ww.overlays[len(ww.overlays)-1]
}

// dismiss closes o. Loop only.
func (ww *Win) dismiss(o overlay) {
	ww.dismissWhere(func(x overlay) bool { return x == o })
}

// dismissWhere closes every overlay that match reports. Loop only.
func (ww *Win) dismissWhere(match func(overlay) bool) {
	kept := ww.overlays[:0]
	for _, o := range ww.overlays {
		if match(o) {
			o.closed()
			continue
		}
		kept = append(kept, o)
	}
	clear(ww.overlays[len(kept):])
	ww.overlays = kept
	ww.redraw.Kick()
}

// drawOverlay dims the window and draws a box screen in its middle, with a
// soft shadow; it returns the box's top-left corner in pixels. Every
// overlay draws through it, so they all share one look.
func (ww *Win) drawOverlay(ops *op.Ops, size image.Point, scr *grid.Screen, cursor bool) image.Point {
	p := &ww.Painter
	t := p.Theme
	dim := t.Bg
	dim.A = 0xb8
	FillRect(ops, image.Rectangle{Max: size}, dim)

	cw, ch := p.M.CellW, p.M.CellH
	origin := image.Pt((size.X-scr.Cols*cw)/2, max((size.Y-scr.Rows*ch)/2, 0))
	shadow := t.Bg
	shadow.A = 0x90
	FillRect(ops, image.Rect(origin.X+cw/2, origin.Y+ch/2, origin.X+scr.Cols*cw+cw/2, origin.Y+scr.Rows*ch+ch/2), shadow)

	// The box is a touch lighter than the screen behind it.
	saved := p.Theme.palette[0]
	p.Theme.palette[0] = blend(t.Bg, t.fg, 0.06)
	p.Draw(ops, scr, origin, SelRange{}, cursor, true)
	p.Theme.palette[0] = saved
	return origin
}
