package window

import (
	"image"
	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/gecarval/GoATTY/internal/grid"
)

// Prompt asks for a line of text.
type Prompt struct {
	Title   string
	Label   string
	Default string // shown greyed; Enter on an empty field takes it
	// Check returns why a value can't be used, or "".
	Check    func(v string) string
	OnDone   func(v string)
	OnCancel func()
}

// PromptState is an open prompt.
type PromptState struct {
	P     *Prompt
	value []rune
	err   string
}

// ShowPrompt opens a prompt over the window. Any goroutine.
func (w *Window) ShowPrompt(p *Prompt) {
	w.ww.post(func(ww *Win) { ww.push(&PromptState{P: p}) })
}

// Draw draws the prompt: the label, the field with the typed text (or the
// default, greyed), and the last error.
func (ps *PromptState) Draw(ww *Win, ops *op.Ops, size image.Point) {
	cw := ww.Painter.M.CellW
	w := min(max(utf8.RuneCountInString(ps.P.Label)+28, 50), max(size.X/cw-4, 24))
	scr := boxScreen(w, 7, ps.P.Title, "enter ok · esc cancel")
	bg := grid.Indexed(0)
	x := put(scr, 2, 2, ps.P.Label+" ", grid.Cell{BG: bg})
	field := grid.Cell{BG: grid.Indexed(8), FG: grid.Indexed(15)}
	for fx := x; fx < w-2; fx++ {
		scr.Set(fx, 2, field)
	}
	if len(ps.value) == 0 {
		put(scr, x+1, 2, ps.P.Default, grid.Cell{BG: grid.Indexed(8), FG: grid.Indexed(7), Attr: grid.Italic})
	} else {
		put(scr, x+1, 2, string(ps.value), field)
	}
	if ps.err != "" {
		put(scr, 2, 4, ps.err, grid.Cell{FG: grid.Indexed(1), BG: bg})
	}
	scr.Cursor = grid.Cursor{X: x + 1 + len(ps.value), Y: 2, Visible: true, Shape: grid.CursorBar}
	ww.drawOverlay(ops, size, scr, true)
}

// onKey: Backspace edits, Enter submits (the default when empty) once Check
// accepts the value, Esc cancels.
func (ps *PromptState) onKey(ww *Win, e key.Event) {
	switch e.Name {
	case key.NameEscape:
		ww.dismiss(ps)
		if ps.P.OnCancel != nil {
			go ps.P.OnCancel()
		}
	case key.NameDeleteBackward:
		if len(ps.value) > 0 {
			ps.value = ps.value[:len(ps.value)-1]
		}
		ps.err = ""
	case key.NameReturn, key.NameEnter:
		ps.submit(ww)
	}
	ww.redraw.Kick()
}

// submit closes the prompt with its value, unless Check refuses it.
func (ps *PromptState) submit(ww *Win) {
	v := strings.TrimSpace(string(ps.value))
	if v == "" {
		v = ps.P.Default
	}
	if ps.P.Check != nil {
		if msg := ps.P.Check(v); msg != "" {
			ps.err = msg
			return
		}
	}
	ww.dismiss(ps)
	if ps.P.OnDone != nil {
		go ps.P.OnDone(v)
	}
}

// onText adds typed text to the field.
func (ps *PromptState) onText(ww *Win, text string) {
	ps.value = append(ps.value, []rune(text)...)
	ps.err = ""
	ww.redraw.Kick()
}

// onPointer ignores the mouse: a prompt is typed into.
func (ps *PromptState) onPointer(*Win, pointer.Event) {}

func (ps *PromptState) closed() {}
