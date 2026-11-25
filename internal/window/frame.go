package window

import (
	"image"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op"
	"gioui.org/op/clip"

	"github.com/gecarval/GoaTTY/internal/grid"
)

// frameInterval is the shortest time between two frames (~60 fps, task 1.5).
const frameInterval = time.Second / 60

// frame handles this frame's input and draws it, back to front: the
// background, the tabs, the grid, pictures, the status line, then the top
// overlay.
func (ww *win) frame(ops *op.Ops, gtx contextLike, size image.Point) {
	tabs := ww.layout(gtx, size)
	ww.scr = ww.term.Screen()
	ww.updateTitle()

	ww.handleEvents(gtx)
	ww.scr = ww.term.Screen() // input may have scrolled or typed

	fillRect(ops, image.Rectangle{Max: size}, ww.painter.theme.bg)
	area := clip.Rect(image.Rectangle{Max: size}).Push(ops)
	event.Op(ops, ww.tag)
	area.Pop()
	if !ww.focusAsked {
		gtx.execute(key.FocusCmd{Tag: ww.tag})
		ww.focusAsked = true
	}

	ww.tabRects = ww.tabRects[:0]
	if tabs != nil {
		ww.drawTabs(ops, size, tabs)
	}
	origin := image.Pt(ww.pad, ww.top)
	ww.painter.draw(ops, ww.screenToDraw(), origin, ww.sel.rangeOn(ww.scr), ww.cursorOn(), ww.focused)
	if ps, ok := ww.term.(PictureSource); ok {
		ww.painter.drawPictures(ops, ww.scr, origin, ps)
	}
	ww.drawStatus(ops, size)
	if o := ww.topOverlay(); o != nil {
		o.draw(ww, ops, size)
	}
}

// layout measures the cell for the current font size and fits the grid in
// the window, below the tab bar and above the status line. When the size in
// cells changes, the terminal is resized (task 1.7). It returns the tabs to
// draw, or nil.
func (ww *win) layout(gtx contextLike, size image.Point) []Tab {
	m := gtx.metric()
	pxPerEm := float32(ww.fontPt()*96/72) * m.PxPerSp
	if pxPerEm != ww.pxPerEm {
		ww.pxPerEm = pxPerEm
		ww.painter.m = measure(ww.painter.shaper, ww.painter.faces.regular, pxPerEm)
	}
	ww.pad = int(float32(ww.cfg.Window.Padding) * m.PxPerDp)
	cw, ch := ww.painter.m.cellW, ww.painter.m.cellH

	var tabs []Tab
	if ww.opt.Tabs != nil {
		tabs = ww.opt.Tabs()
	}
	ww.top = ww.pad
	if len(tabs) > 1 {
		ww.top += tabBarHeight(ch)
	} else {
		tabs = nil
	}

	cols := max((size.X-2*ww.pad)/cw, 1)
	rows := max((size.Y-ww.top-ww.pad-ch)/ch, 1) // one row for the status line
	if cols != ww.cols || rows != ww.rows || cw != ww.sentCellW || ch != ww.sentCellH {
		ww.cols, ww.rows = cols, rows
		if cs, ok := ww.term.(CellSizer); ok {
			cs.SetCellSize(cw, ch)
		}
		ww.sentCellW, ww.sentCellH = cw, ch
		ww.term.Resize(cols, rows)
	}
	return tabs
}

// screenToDraw is the screen with the configured cursor shape where the
// program asked for none.
func (ww *win) screenToDraw() *grid.Screen {
	if ww.scr.Cursor.Shape == grid.CursorBlock {
		ww.scr.Cursor.Shape = ww.defaultShape
	}
	return ww.scr
}

// cursorOn reports whether the blinking cursor is visible now. It stays on
// right after input, and always shows (hollow) when unfocused.
func (ww *win) cursorOn() bool {
	if !ww.focused || !ww.cfg.Window.CursorBlink || time.Since(ww.lastInput) < blinkInterval {
		return true
	}
	return time.Now().UnixMilli()/blinkInterval.Milliseconds()%2 == 0
}

// updateTitle sets the window title from the program's title.
func (ww *win) updateTitle() {
	t := ww.opt.Title
	if ww.opt.TitleFunc != nil {
		t = ww.opt.TitleFunc(ww.scr.Title)
	}
	if t != ww.title {
		ww.title = t
		ww.gw().Option(app.Title(t))
	}
}

// fontPt is the font size in points: the session's, or this window's.
func (ww *win) fontPt() float64 {
	if fs, ok := ww.term.(FontSizer); ok {
		if pt := fs.FontSize(); pt > 0 {
			return pt
		}
	}
	return ww.fontSize.Get()
}

// changeFont grows or shrinks the font by delta points, or resets it.
func (ww *win) changeFont(delta float64, reset bool) {
	if fs, ok := ww.term.(FontSizer); ok {
		if reset {
			fs.ResetFontSize()
		} else {
			fs.SetFontSize(ww.fontPt() + delta)
		}
		return
	}
	if reset {
		ww.fontSize.Reset()
	} else {
		ww.fontSize.Set(ww.fontSize.Get() + delta)
	}
}
