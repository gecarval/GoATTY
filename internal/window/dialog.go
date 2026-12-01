package window

import (
	"image"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/gecarval/GoaTTY/internal/grid"
)

// A dialog is a question in a box over the middle of the window, like
// btop's menus: a rounded border with the title in it, the question, and
// Yes / No buttons. y, n and Esc answer; ←/→/Tab pick a button and Enter
// presses it; a click on a button presses it.

// DialogState is an open yes/no question.
type DialogState struct {
	Title    string
	Question string
	answer   func(bool)
	Sel      int // 0 Yes, 1 No (the default)
	// Where the buttons were drawn, in window pixels, for clicks.
	yesRect, noRect image.Rectangle
}

// Wrap breaks text into lines of at most width runes, at spaces.
func Wrap(text string, width int) []string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			switch {
			case line == "":
				line = w
			case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) <= width:
				line += " " + w
			default:
				out = append(out, line)
				line = w
			}
		}
		out = append(out, line)
	}
	return out
}

// put writes s into row y of s from column x in style c; it returns the
// column after it.
func put(scr *grid.Screen, x, y int, s string, c grid.Cell) int {
	for _, r := range s {
		cell := c
		cell.Text = string(r)
		scr.Set(x, y, cell)
		x++
	}
	return x
}

// DialogScreen lays the dialog out as cells, which the painter draws like
// any terminal: borders come out cell-exact through the box-drawing code.
func DialogScreen(q *DialogState, maxCols int) (*grid.Screen, int, int, int) {
	inner := min(max(44, utf8.RuneCountInString(q.Title)+8), maxCols-4)
	body := Wrap(q.Question, inner-4)
	for _, l := range body {
		inner = max(inner, min(utf8.RuneCountInString(l)+4, maxCols-4))
	}
	w, h := inner+2, len(body)+6
	scr := grid.NewScreen(w, h)
	bg := grid.Indexed(0)
	accent := grid.Cell{FG: grid.Indexed(3), BG: bg}
	plain := grid.Cell{BG: bg}
	for i := range scr.Cells {
		scr.Cells[i] = plain
	}
	// Border with the title in the top edge, a key hint in the bottom one.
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
	title := accent
	title.Attr = grid.Bold
	// btop frames titles as ┐title┌ and hints as ┘hint└.
	x := put(scr, 2, 0, "┐", accent)
	x = put(scr, x, 0, q.Title, title)
	put(scr, x, 0, "┌", accent)
	hint := grid.Cell{FG: grid.Indexed(8), BG: bg}
	x = put(scr, 2, h-1, "┘", accent)
	x = put(scr, x, h-1, "y yes · n no · ←→ enter", hint)
	put(scr, x, h-1, "└", accent)

	for i, l := range body {
		put(scr, 2, 2+i, l, plain)
	}
	// Buttons, centred: the chosen one filled with the accent colour.
	yes, no := "  Yes  ", "  No  "
	gap := 4
	bx := (w - (len(yes) + gap + len(no))) / 2
	by := h - 3
	btn := func(x int, label string, chosen bool) {
		c := grid.Cell{FG: grid.Indexed(3), BG: bg, Attr: grid.Bold}
		if chosen {
			c = grid.Cell{FG: bg, BG: grid.Indexed(3), Attr: grid.Bold}
		}
		put(scr, x, by, label, c)
	}
	btn(bx, yes, q.Sel == 0)
	btn(bx+len(yes)+gap, no, q.Sel == 1)
	return scr, bx, bx + len(yes) + gap, by
}

// Draw draws the dialog in the middle of the window and remembers where
// its buttons are, for clicks.
func (q *DialogState) Draw(ww *Win, ops *op.Ops, size image.Point) {
	cw, ch := ww.Painter.M.CellW, ww.Painter.M.CellH
	scr, yesX, noX, by := DialogScreen(q, max(size.X/cw, 20))
	origin := ww.drawOverlay(ops, size, scr, false)
	q.yesRect = image.Rect(origin.X+yesX*cw, origin.Y+by*ch, origin.X+(yesX+7)*cw, origin.Y+(by+1)*ch)
	q.noRect = image.Rect(origin.X+noX*cw, origin.Y+by*ch, origin.X+(noX+6)*cw, origin.Y+(by+1)*ch)
}

// onKey: y, n and Esc answer; ←/→/Tab move between the buttons; Enter and
// Space press the chosen one.
func (q *DialogState) onKey(ww *Win, e key.Event) {
	if isModifierKey(e.Name) {
		return
	}
	plain := e.Modifiers&^key.ModShift == 0
	switch {
	case e.Name == "Y" && plain:
		q.answerWith(ww, true)
	case e.Name == "N" && plain, e.Name == key.NameEscape:
		q.answerWith(ww, false)
	case e.Name == key.NameLeftArrow, e.Name == key.NameRightArrow, e.Name == key.NameTab:
		q.Sel = 1 - q.Sel
		ww.redraw.Kick()
	case e.Name == key.NameReturn, e.Name == key.NameEnter, e.Name == key.NameSpace:
		q.answerWith(ww, q.Sel == 0)
	}
}

// onText ignores typing: the dialog answers to keys only.
func (q *DialogState) onText(*Win, string) {}

// onPointer presses the button under a click.
func (q *DialogState) onPointer(ww *Win, e pointer.Event) {
	if e.Kind != pointer.Press {
		return
	}
	pt := image.Pt(int(e.Position.X), int(e.Position.Y))
	switch {
	case pt.In(q.yesRect):
		q.answerWith(ww, true)
	case pt.In(q.noRect):
		q.answerWith(ww, false)
	}
}

func (q *DialogState) closed() {}

// answerWith closes the dialog and hands the answer to its caller, off the
// window's loop.
func (q *DialogState) answerWith(ww *Win, yes bool) {
	ww.dismiss(q)
	if q.answer != nil {
		go q.answer(yes)
	}
}
