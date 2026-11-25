package window

import (
	"image"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/gecarval/GoaTTY/internal/grid"
)

// Menus and prompts are overlays (overlay.go), drawn as btop draws
// its menus: a box over the dimmed window, the title in the rounded
// border, the chosen row filled with the accent colour, a key hint in the
// bottom edge. GoaTTY's session switcher, help, name prompt and skill
// checklist are all built from them.

// MenuItem is one row of a menu.
type MenuItem struct {
	Key      string // what the item stands for (a session id), for the callbacks
	Mark     string // a short mark before the label: "★", "◆", "●"
	Label    string
	Detail   string // right-aligned, dim
	Disabled bool   // listed, not selectable (a specialist under its orchestrator)
	Checked  bool   // for a Multi menu
	Alert    bool   // drawn in the accent colour (an agent that needs you)
}

// Menu is a list to pick from.
type Menu struct {
	Title  string
	Hint   string // in the bottom edge
	Items  []MenuItem
	Filter bool // typing filters the rows by label
	Multi  bool // space checks rows; Enter confirms
	// Sel is the row chosen at first.
	Sel int
	// OnPick runs with the item picked (Enter or a click); OnDone with the
	// checked items of a Multi menu; OnCancel on Esc. They run on their own
	// goroutine after the menu closed.
	OnPick   func(it MenuItem)
	OnDone   func(checked []MenuItem)
	OnCancel func()
	// OnKill, when set, runs on Ctrl+X with the chosen item and returns the
	// new rows (nil keeps them); the menu stays open.
	OnKill func(it MenuItem) []MenuItem
	// Live, when set, gives fresh rows; the window asks every second while
	// the menu is open, so states shown stay current.
	Live func() []MenuItem
}

// menuState is an open menu.
type menuState struct {
	m      *Menu
	fresh  atomic.Pointer[[]MenuItem] // rows from Live, applied on the next frame
	stop   chan struct{}
	sel    int // index into Items
	filter string
	top    int // first visible row, for scrolling
	rows   []image.Rectangle
	vis    []int // the visible items' indexes, in order
}

// ShowMenu opens a menu over the window. Any goroutine.
func (w *Window) ShowMenu(m *Menu) {
	w.ww.post(func(ww *win) { ww.openMenu(m) })
}

func (ms *menuState) visible() []int {
	var out []int
	f := strings.ToLower(ms.filter)
	for i, it := range ms.m.Items {
		if f == "" || strings.Contains(strings.ToLower(it.Label), f) || it.Label == "" {
			out = append(out, i)
		}
	}
	return out
}

// move picks the next selectable row in dir.
func (ms *menuState) move(dir int) {
	vis := ms.visible()
	pos := -1
	for i, v := range vis {
		if v == ms.sel {
			pos = i
		}
	}
	for i := pos + dir; i >= 0 && i < len(vis); i += dir {
		if !ms.m.Items[vis[i]].Disabled {
			ms.sel = vis[i]
			return
		}
	}
}

// fix keeps the selection on a visible, selectable row.
func (ms *menuState) fix() {
	vis := ms.visible()
	for _, v := range vis {
		if v == ms.sel && !ms.m.Items[v].Disabled {
			return
		}
	}
	for _, v := range vis {
		if !ms.m.Items[v].Disabled {
			ms.sel = v
			return
		}
	}
	ms.sel = -1
}

// menuScreen lays a menu out as cells.
func menuScreen(ms *menuState, maxCols, maxRows int) (*grid.Screen, int) {
	m := ms.m
	vis := ms.visible()
	ms.vis = vis
	labelW, detailW := 0, 0
	for _, it := range m.Items {
		labelW = max(labelW, utf8.RuneCountInString(it.Mark)+1+utf8.RuneCountInString(it.Label))
		detailW = max(detailW, utf8.RuneCountInString(it.Detail))
	}
	check := 0
	if m.Multi {
		check = 4
	}
	inner := min(max(check+labelW+detailW+6, utf8.RuneCountInString(m.Title)+8, utf8.RuneCountInString(m.Hint)+6, 44), maxCols-4)
	w := inner + 2
	header := 1 // a blank row under the title, or the filter line
	if m.Filter {
		header = 2
	}
	listRows := min(max(len(vis), 1), max(maxRows-5-header, 3))
	h := listRows + 3 + header
	if ms.sel >= 0 {
		pos := 0
		for i, v := range vis {
			if v == ms.sel {
				pos = i
			}
		}
		if pos < ms.top {
			ms.top = pos
		}
		if pos >= ms.top+listRows {
			ms.top = pos - listRows + 1
		}
	}
	ms.top = min(ms.top, max(len(vis)-listRows, 0))

	scr := boxScreen(w, h, m.Title, m.Hint)
	bg := grid.Indexed(0)
	plain := grid.Cell{BG: bg}
	dim := grid.Cell{FG: grid.Indexed(8), BG: bg}
	accent := grid.Cell{FG: grid.Indexed(3), BG: bg}
	if m.Filter {
		if ms.filter == "" {
			put(scr, 2, 1, "type to filter", dim)
		} else {
			x := put(scr, 2, 1, "filter: ", dim)
			put(scr, x, 1, ms.filter, plain)
		}
	}
	y0 := 1 + header
	for row := 0; row < listRows; row++ {
		i := ms.top + row
		if i >= len(vis) {
			break
		}
		it := m.Items[vis[i]]
		style, dstyle := plain, dim
		if it.Disabled {
			style = dim
		}
		if it.Alert {
			style = accent
		}
		chosen := vis[i] == ms.sel
		if chosen {
			style = grid.Cell{FG: bg, BG: grid.Indexed(3), Attr: grid.Bold}
			dstyle = style
			for x := 1; x < w-1; x++ {
				scr.Set(x, y0+row, style)
			}
		}
		x := 2
		if m.Multi {
			box := "[ ] "
			if it.Checked {
				box = "[x] "
			}
			x = put(scr, x, y0+row, box, style)
		}
		if it.Mark != "" {
			x = put(scr, x, y0+row, it.Mark+" ", style)
		}
		label := []rune(it.Label)
		if room := w - 3 - x - utf8.RuneCountInString(it.Detail) - 1; len(label) > room && room > 1 {
			label = append(label[:room-1], '…') // the detail (a key, a state) always shows
		}
		put(scr, x, y0+row, string(label), style)
		if it.Detail != "" {
			put(scr, w-2-utf8.RuneCountInString(it.Detail), y0+row, it.Detail, dstyle)
		}
	}
	if len(vis) > listRows {
		put(scr, w-2, y0, "↑", dim)
		put(scr, w-2, y0+listRows-1, "↓", dim)
	}
	return scr, y0
}

// boxScreen is an empty box with a title in its top edge and a hint in its
// bottom edge, in the accent colour.
func boxScreen(w, h int, title, hint string) *grid.Screen {
	scr := grid.NewScreen(w, h)
	bg := grid.Indexed(0)
	for i := range scr.Cells {
		scr.Cells[i] = grid.Cell{BG: bg}
	}
	accent := grid.Cell{FG: grid.Indexed(3), BG: bg}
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
	bold := accent
	bold.Attr = grid.Bold
	x := put(scr, 2, 0, "┐", accent)
	x = put(scr, x, 0, title, bold)
	put(scr, x, 0, "┌", accent)
	if hint != "" {
		x = put(scr, 2, h-1, "┘", accent)
		x = put(scr, x, h-1, hint, grid.Cell{FG: grid.Indexed(8), BG: bg})
		put(scr, x, h-1, "└", accent)
	}
	return scr
}

// draw draws the menu, after taking any fresh rows from Live, and
// remembers where its rows are, for clicks.
func (ms *menuState) draw(ww *win, ops *op.Ops, size image.Point) {
	ms.applyFresh()
	cw, ch := ww.painter.m.cellW, ww.painter.m.cellH
	scr, y0 := menuScreen(ms, max(size.X/cw, 24), max(size.Y/ch, 10))
	origin := ww.drawOverlay(ops, size, scr, false)
	ms.rows = ms.rows[:0]
	for row := 0; ms.top+row < len(ms.vis) && y0+row < scr.Rows-1; row++ {
		y := origin.Y + (y0+row)*ch
		ms.rows = append(ms.rows, image.Rect(origin.X, y, origin.X+scr.Cols*cw, y+ch))
	}
}

// onKey moves, filters, checks, kills and picks.
func (ms *menuState) onKey(ww *win, e key.Event) {
	m := ms.m
	ctrl := e.Modifiers.Contain(key.ModCtrl)
	switch {
	case e.Name == key.NameEscape:
		if ms.filter != "" {
			ms.filter = ""
			ms.fix()
			break
		}
		ww.dismiss(ms)
		if m.OnCancel != nil {
			go m.OnCancel()
		}
	case e.Name == key.NameUpArrow || ctrl && e.Name == "P" || e.Name == key.NameTab && e.Modifiers.Contain(key.ModShift):
		ms.move(-1)
	case e.Name == key.NameDownArrow || ctrl && e.Name == "N" || e.Name == key.NameTab:
		ms.move(+1)
	case e.Name == key.NamePageUp:
		ms.moveBy(-10)
	case e.Name == key.NamePageDown:
		ms.moveBy(+10)
	case ctrl && e.Name == "X" && m.OnKill != nil && ms.sel >= 0:
		if items := m.OnKill(m.Items[ms.sel]); items != nil {
			m.Items = items
			ms.fix()
		}
	case e.Name == key.NameSpace && m.Multi && ms.sel >= 0:
		m.Items[ms.sel].Checked = !m.Items[ms.sel].Checked
	case e.Name == key.NameDeleteBackward && ms.filter != "":
		rs := []rune(ms.filter)
		ms.filter = string(rs[:len(rs)-1])
		ms.fix()
	case e.Name == key.NameReturn || e.Name == key.NameEnter:
		ms.pick(ww, ms.sel)
	}
	ww.redraw.Kick()
}

// onText adds typed text to the filter.
func (ms *menuState) onText(ww *win, text string) {
	if !ms.m.Filter || ms.m.Multi && text == " " {
		return
	}
	ms.filter += text
	ms.fix()
	ww.redraw.Kick()
}

// onPointer picks (or checks) the row under a click and moves with the
// wheel.
func (ms *menuState) onPointer(ww *win, e pointer.Event) {
	switch e.Kind {
	case pointer.Press:
		ms.click(ww, image.Pt(int(e.Position.X), int(e.Position.Y)))
	case pointer.Scroll:
		if n := int(e.Scroll.Y / 33); n != 0 {
			ms.moveBy(n)
			ww.redraw.Kick()
		}
	}
}

// closed stops the Live refresh.
func (ms *menuState) closed() {
	if ms.stop != nil {
		close(ms.stop)
		ms.stop = nil
	}
}

// moveBy moves the selection n rows (negative: up).
func (ms *menuState) moveBy(n int) {
	dir := 1
	if n < 0 {
		dir, n = -1, -n
	}
	for range n {
		ms.move(dir)
	}
}

// click picks the row at pt, or toggles it in a Multi menu.
func (ms *menuState) click(ww *win, pt image.Point) {
	for row, r := range ms.rows {
		if !pt.In(r) || ms.top+row >= len(ms.vis) {
			continue
		}
		i := ms.vis[ms.top+row]
		if ms.m.Multi {
			ms.m.Items[i].Checked = !ms.m.Items[i].Checked
			ms.sel = i
			ww.redraw.Kick()
			return
		}
		ms.pick(ww, i)
		return
	}
}

// pick closes the menu with row i, or with the checked rows of a Multi
// menu. The callbacks run off the window's loop.
func (ms *menuState) pick(ww *win, i int) {
	m := ms.m
	if m.Multi {
		var checked []MenuItem
		for _, it := range m.Items {
			if it.Checked {
				checked = append(checked, it)
			}
		}
		ww.dismiss(ms)
		if m.OnDone != nil {
			go m.OnDone(checked)
		}
		return
	}
	if i < 0 || i >= len(m.Items) || m.Items[i].Disabled {
		return
	}
	ww.dismiss(ms)
	if m.OnPick != nil {
		it := m.Items[i]
		go m.OnPick(it)
	}
}

// openMenu shows m in place of any open menu and, when it has a Live
// source, refreshes its rows every second while it is open. Loop only.
func (ww *win) openMenu(m *Menu) {
	ww.dismissWhere(func(o overlay) bool { _, ok := o.(*menuState); return ok })
	ms := &menuState{m: m, sel: m.Sel}
	ms.fix()
	ww.push(ms)
	if m.Live == nil {
		return
	}
	ms.stop = make(chan struct{})
	go ms.refresh(ww, ms.stop)
}

// refresh asks Live for rows every second until stop closes.
func (ms *menuState) refresh(ww *win, stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			items := ms.m.Live()
			ms.fresh.Store(&items)
			ww.gw().Invalidate()
		}
	}
}

// applyFresh takes rows from Live, keeping the chosen row by its key.
func (ms *menuState) applyFresh() {
	p := ms.fresh.Swap(nil)
	if p == nil || len(*p) == 0 {
		return
	}
	key := ""
	if ms.sel >= 0 && ms.sel < len(ms.m.Items) {
		key = ms.m.Items[ms.sel].Key
	}
	ms.m.Items = *p
	for i, it := range ms.m.Items {
		if it.Key == key {
			ms.sel = i
		}
	}
	ms.fix()
}
