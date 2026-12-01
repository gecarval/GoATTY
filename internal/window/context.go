package window

import (
	"image"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/grid"
)

// The context menu opens where the right button is pressed, as Ghostty's
// does (task U.1). Programs that report the mouse get the right button
// instead, unless Shift is held, like every other click. Each row is a
// shortcut action, so the menu does exactly what its keys do.

// contextMenu is the open right-click menu, an overlay.
type contextMenu struct {
	items []MenuItem // Key is the action; an empty Label is a separator
	sel   int        // the chosen row, or -1
	at    image.Point
	box   image.Rectangle // where it was drawn, in pixels
	armed bool            // a press or drag inside since it opened
}

// contextActions are the rows after Copy and Paste that need the server.
var contextActions = []struct{ action, label string }{
	{"session_picker", "Switch session…"},
	{"open_helper_pane", "Open helper pane"},
	{"make_orchestrator", "Make orchestrator"},
}

// ContextItems lists the context menu's rows. Copy is disabled without a
// selection; the session rows show only when a server handles them.
func ContextItems(hasSel, withServer bool, keys map[string]config.Binding) []MenuItem {
	row := func(action, label string) MenuItem {
		return MenuItem{Key: action, Label: label, Detail: BindingLabel(keys[action])}
	}
	items := []MenuItem{row("copy", "Copy"), row("paste", "Paste")}
	items[0].Disabled = !hasSel
	if withServer {
		items = append(items, MenuItem{Disabled: true})
		for _, a := range contextActions {
			items = append(items, row(a.action, a.label))
		}
	}
	items = append(items, MenuItem{Disabled: true}, row("help", "Help"))
	return items
}

// BindingLabel writes a shortcut the way menus show it: "Ctrl+Shift+C".
func BindingLabel(b config.Binding) string {
	if b.Off() {
		return ""
	}
	var parts []string
	for _, m := range []struct {
		mod  config.Mods
		name string
	}{{config.Ctrl, "Ctrl"}, {config.Shift, "Shift"}, {config.Alt, "Alt"}, {config.Super, "Super"}} {
		if b.Mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	k := b.Key
	switch k {
	case "equal":
		k = "="
	case "minus":
		k = "-"
	default:
		var sb strings.Builder
		for w := range strings.SplitSeq(k, "_") {
			if w != "" {
				sb.WriteString(strings.ToUpper(w[:1]))
				sb.WriteString(w[1:])
			}
		}
		k = sb.String()
	}
	return strings.Join(append(parts, k), "+")
}

// ContextScreen lays the menu out as cells: a rounded box, one row per
// item, separators as rules, the chosen row filled with the accent colour.
func ContextScreen(items []MenuItem, sel int) *grid.Screen {
	labelW, detailW := 0, 0
	for _, it := range items {
		labelW = max(labelW, utf8.RuneCountInString(it.Label))
		detailW = max(detailW, utf8.RuneCountInString(it.Detail))
	}
	w := labelW + detailW + 7 // "│ " label "   " detail " │"
	h := len(items) + 2
	bg := grid.Indexed(0)
	plain := grid.Cell{BG: bg}
	dim := grid.Cell{FG: grid.Indexed(8), BG: bg}
	accent := grid.Cell{FG: grid.Indexed(3), BG: bg}
	scr := grid.NewScreen(w, h)
	for i := range scr.Cells {
		scr.Cells[i] = plain
	}
	for x := 1; x < w-1; x++ {
		put(scr, x, 0, "─", accent)
		put(scr, x, h-1, "─", accent)
	}
	for y := 1; y < h-1; y++ {
		put(scr, 0, y, "│", accent)
		put(scr, w-1, y, "│", accent)
	}
	put(scr, 0, 0, "╭", accent)
	put(scr, w-1, 0, "╮", accent)
	put(scr, 0, h-1, "╰", accent)
	put(scr, w-1, h-1, "╯", accent)
	for i, it := range items {
		y := i + 1
		if it.Label == "" {
			put(scr, 0, y, "├", accent)
			put(scr, w-1, y, "┤", accent)
			for x := 1; x < w-1; x++ {
				put(scr, x, y, "─", dim)
			}
			continue
		}
		style, dstyle := plain, dim
		if it.Disabled {
			style = dim
		}
		if i == sel {
			style = grid.Cell{FG: bg, BG: grid.Indexed(3), Attr: grid.Bold}
			dstyle = style
			for x := 1; x < w-1; x++ {
				scr.Set(x, y, style)
			}
		}
		put(scr, 2, y, it.Label, style)
		if it.Detail != "" {
			put(scr, w-2-utf8.RuneCountInString(it.Detail), y, it.Detail, dstyle)
		}
	}
	return scr
}

// openContextMenu opens the menu with its corner at p. Loop only.
func (ww *Win) openContextMenu(p image.Point) {
	ww.dismissWhere(func(o overlay) bool { _, ok := o.(*contextMenu); return ok })
	hasSel := ww.sel.RangeOn(ww.scr).OK
	items := ContextItems(hasSel, ww.opt.OnAction != nil, ww.bindings)
	ww.push(&contextMenu{items: items, sel: -1, at: p})
}

// Draw draws the menu at the pointer, moved left or up to fit the window.
func (cm *contextMenu) Draw(ww *Win, ops *op.Ops, size image.Point) {
	p := &ww.Painter
	cw, ch := p.M.CellW, p.M.CellH
	scr := ContextScreen(cm.items, cm.sel)
	sz := image.Pt(scr.Cols*cw, scr.Rows*ch)
	o := image.Pt(min(cm.at.X, size.X-sz.X), min(cm.at.Y, size.Y-sz.Y))
	o = image.Pt(max(o.X, 0), max(o.Y, 0))
	cm.box = image.Rectangle{Min: o, Max: o.Add(sz)}

	shadow := p.Theme.Bg
	shadow.A = 0x90
	FillRect(ops, cm.box.Add(image.Pt(cw/2, ch/2)), shadow)
	saved := p.Theme.palette[0]
	p.Theme.palette[0] = blend(p.Theme.Bg, p.Theme.fg, 0.06)
	p.Draw(ops, scr, o, SelRange{}, false, true)
	p.Theme.palette[0] = saved
}

// rowAt is the selectable row under pt, or -1.
func (cm *contextMenu) rowAt(ww *Win, pt image.Point) int {
	if !pt.In(cm.box) {
		return -1
	}
	i := (pt.Y-cm.box.Min.Y)/ww.Painter.M.CellH - 1
	if i < 0 || i >= len(cm.items) || cm.items[i].Disabled {
		return -1
	}
	return i
}

// onPointer follows the pointer, picks on release over a row (a click, or
// a right-drag onto it) and closes on a press outside.
func (cm *contextMenu) onPointer(ww *Win, e pointer.Event) {
	pt := image.Pt(int(e.Position.X), int(e.Position.Y))
	i := cm.rowAt(ww, pt)
	switch e.Kind {
	case pointer.Move, pointer.Drag:
		if e.Kind == pointer.Drag && i >= 0 {
			cm.armed = true
		}
		if i != cm.sel {
			cm.sel = i
			ww.redraw.Kick()
		}
	case pointer.Press:
		if !pt.In(cm.box) {
			ww.dismiss(cm)
			return
		}
		cm.armed = true
	case pointer.Release:
		if cm.armed && i >= 0 {
			cm.pick(ww, i)
		}
	}
}

// onKey moves with the arrows, picks with Enter, closes with Esc.
func (cm *contextMenu) onKey(ww *Win, e key.Event) {
	switch e.Name {
	case key.NameEscape:
		ww.dismiss(cm)
	case key.NameUpArrow:
		cm.move(-1)
	case key.NameDownArrow, key.NameTab:
		cm.move(+1)
	case key.NameReturn, key.NameEnter:
		if cm.sel >= 0 {
			cm.pick(ww, cm.sel)
		}
	}
	ww.redraw.Kick()
}

// move picks the next selectable row in dir, wrapping around.
func (cm *contextMenu) move(dir int) {
	n := len(cm.items)
	i := cm.sel
	if i < 0 && dir < 0 {
		i = 0
	}
	for range n {
		i = ((i+dir)%n + n) % n
		if !cm.items[i].Disabled {
			cm.sel = i
			return
		}
	}
}

func (cm *contextMenu) onText(*Win, string) {}
func (cm *contextMenu) closed()             {}

// pick closes the menu and runs row i's action once the events are read,
// since copy and paste need the frame's context.
func (cm *contextMenu) pick(ww *Win, i int) {
	ww.dismiss(cm)
	ww.ctxAction = cm.items[i].Key
}
