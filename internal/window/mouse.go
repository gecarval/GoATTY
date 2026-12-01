package window

import (
	"image"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/gecarval/GoATTY/internal/input"
)

// The mouse belongs to the program when it asked for mouse reporting and
// Shift isn't held (vim, htop). Otherwise it selects text, scrolls the
// scrollback, pastes the primary selection on a middle click and opens
// the context menu on a right click (context.go).

const (
	// doubleClick is the longest gap between the clicks of a double click.
	doubleClick = 400 * time.Millisecond
	// pxPerLine turns wheel pixels into lines: a notch is ~100 px in Gio,
	// three lines.
	pxPerLine = 33
)

// pointerAt is where a pointer event lands on the grid.
type pointerAt struct {
	x, y int       // the cell; y is -1 above the grid, Rows below it
	row  int       // y clamped to the screen
	abs  input.Pos // the cell in scrollback coordinates
	mods input.Mod
}

// onPointer handles the mouse over the grid.
func (ww *Win) onPointer(gtx contextLike, e pointer.Event) {
	x, y := ww.cellAt(e.Position)
	row := min(max(y, 0), ww.scr.Rows-1)
	at := pointerAt{x: x, y: y, row: row, mods: inputMods(e.Modifiers),
		abs: input.Pos{Line: ww.scr.History - ww.scr.Scroll + row, Col: x}}
	if e.Kind == pointer.Press {
		gtx.execute(key.FocusCmd{Tag: ww.tag})
	}
	if e.Kind == pointer.Scroll {
		ww.onWheel(e, at)
		return
	}
	if ww.scr.Modes.Mouse && !e.Modifiers.Contain(key.ModShift) {
		ww.toProgram(e, at)
		return
	}
	ww.onSelect(gtx, e, at)
}

// toProgram forwards a press, drag, release or move to the program.
func (ww *Win) toProgram(e pointer.Event, at pointerAt) {
	m := input.Mouse{X: at.x, Y: at.row, Mod: at.mods}
	switch e.Kind {
	case pointer.Press:
		ww.mouse.pressed = pointerButton(e.Buttons)
		m.Kind, m.Button = input.MousePress, ww.mouse.pressed
	case pointer.Drag:
		m.Kind, m.Button = input.MouseMotion, ww.mouse.pressed
	case pointer.Release:
		m.Kind, m.Button = input.MouseRelease, ww.mouse.pressed
		ww.mouse.pressed = input.ButtonNone
	case pointer.Move:
		m.Kind = input.MouseMotion
	default:
		return
	}
	ww.term.Mouse(m)
}

// onSelect selects with the left button (one, two or three clicks: by
// character, word or line), scrolls while dragging past the grid, pastes
// the primary selection on a middle click and opens the context menu on a
// right click.
func (ww *Win) onSelect(gtx contextLike, e pointer.Event, at pointerAt) {
	switch e.Kind {
	case pointer.Press:
		btn := pointerButton(e.Buttons)
		ww.mouse.pressed = btn
		switch btn {
		case input.ButtonLeft:
			ww.startSelection(gtx, at)
		case input.ButtonRight:
			ww.mouse.pressed = input.ButtonNone
			ww.openContextMenu(image.Pt(int(e.Position.X), int(e.Position.Y)))
		case input.ButtonMiddle:
			go func() {
				if text, err := readPrimary(); err == nil && text != "" {
					ww.term.Paste(text)
				}
			}()
		}
	case pointer.Drag:
		if !ww.sel.dragging {
			return
		}
		switch {
		case at.y < 0:
			ww.term.ScrollBy(1)
		case at.y >= ww.scr.Rows:
			ww.term.ScrollBy(-1)
		}
		if at.abs != ww.sel.Head || ww.sel.Mode != selChar {
			ww.sel.Head = at.abs
			ww.sel.Active = true
			ww.redraw.Kick()
		}
	case pointer.Release:
		if ww.sel.dragging {
			ww.sel.dragging = false
			if ww.sel.Active {
				ww.afterSelect(gtx)
			}
		}
		ww.mouse.pressed = input.ButtonNone
	}
}

// startSelection begins a selection, counting repeated clicks on one cell.
func (ww *Win) startSelection(gtx contextLike, at pointerAt) {
	now := time.Now()
	cell := image.Pt(at.x, at.row)
	if now.Sub(ww.mouse.lastClick) < doubleClick && ww.mouse.clickPos == cell {
		ww.mouse.clicks = ww.mouse.clicks%3 + 1
	} else {
		ww.mouse.clicks = 1
	}
	ww.mouse.lastClick, ww.mouse.clickPos = now, cell
	ww.sel = Selection{
		Active:   ww.mouse.clicks > 1,
		dragging: true,
		Mode:     selMode(ww.mouse.clicks - 1),
		Anchor:   at.abs,
		Head:     at.abs,
	}
	if ww.mouse.clicks > 1 {
		ww.afterSelect(gtx)
	}
}

// onWheel scrolls: the program's wheel when it reports the mouse, arrows
// for a full-screen program that doesn't (xterm's alternate scroll mode),
// else the scrollback.
func (ww *Win) onWheel(e pointer.Event, at pointerAt) {
	ww.mouse.scrollAcc += e.Scroll.Y
	lines := int(ww.mouse.scrollAcc / pxPerLine)
	if lines == 0 {
		return
	}
	ww.mouse.scrollAcc -= float32(lines) * pxPerLine
	switch {
	case ww.scr.Modes.Mouse && !e.Modifiers.Contain(key.ModShift):
		btn := input.ButtonWheelDown
		if lines < 0 {
			btn = input.ButtonWheelUp
		}
		for range abs(lines) {
			ww.term.Mouse(input.Mouse{Kind: input.MouseWheel, X: at.x, Y: at.row, Button: btn, Mod: at.mods})
		}
	case ww.scr.Modes.AltScreen:
		code := keyDown
		if lines < 0 {
			code = keyUp
		}
		for range abs(lines) {
			ww.term.Key(input.Key{Code: code})
		}
	default:
		ww.term.ScrollBy(-lines)
	}
}

// afterSelect copies a finished selection when copy on select is on.
func (ww *Win) afterSelect(gtx contextLike) {
	if ww.cfg.Clipboard.CopyOnSelect {
		ww.copySelection(gtx)
	}
}

// cellAt converts a pointer position to a cell, clamped to the screen's
// columns; y is -1 above the grid.
func (ww *Win) cellAt(p f32.Point) (x, y int) {
	x = (int(p.X) - ww.Pad) / ww.Painter.M.CellW
	y = (int(p.Y) - ww.top) / ww.Painter.M.CellH
	if int(p.Y) < ww.top {
		y = -1
	}
	return min(max(x, 0), ww.scr.Cols-1), min(y, ww.scr.Rows)
}

// pointerButton is the button a press used.
func pointerButton(b pointer.Buttons) input.Button {
	switch {
	case b.Contain(pointer.ButtonPrimary):
		return input.ButtonLeft
	case b.Contain(pointer.ButtonTertiary):
		return input.ButtonMiddle
	case b.Contain(pointer.ButtonSecondary):
		return input.ButtonRight
	}
	return input.ButtonNone
}
