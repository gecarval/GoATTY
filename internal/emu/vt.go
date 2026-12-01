package emu

import (
	"image/color"
	"io"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
)

// VT is the Emulator backed by tuios.dev/vt.
type VT struct {
	t      vt.Terminal
	title  string
	images *imageStore
}

var _ Emulator = (*VT)(nil)

// New returns an emulator of cols×rows cells keeping scrollback lines of
// history (0 = the library's default).
func New(cols, rows, scrollback int) *VT {
	if scrollback <= 0 {
		scrollback = vt.DefaultScrollbackSize
	}
	v := &VT{t: vt.NewWithScrollback(max(cols, 1), max(rows, 1), scrollback)}
	v.SetCallbacks(Callbacks{})
	v.setupImages()
	return v
}

// Write feeds the emulator what the program printed.
func (v *VT) Write(p []byte) (int, error) { return v.t.Write(p) }

// Responses returns the replies for the program.
func (v *VT) Responses() io.Reader { return v.t }

// Resize sets the size in cells.
func (v *VT) Resize(cols, rows int) { v.t.Resize(max(cols, 1), max(rows, 1)) }

// Size returns the size in cells.
func (v *VT) Size() (int, int) { return v.t.Width(), v.t.Height() }

// HistoryLen is the number of scrollback lines.
func (v *VT) HistoryLen() int { return v.t.ScrollbackLen() }

// TailText returns the last n rows of the screen that have text.
func (v *VT) TailText(n int) []string { return v.t.TailText(n) }

// String returns the screen as plain text.
func (v *VT) String() string { return v.t.String() }

// Close stops the emulator.
func (v *VT) Close() error { return v.t.Close() }

// Modes returns the modes a window acts on.
func (v *VT) Modes() grid.Modes {
	return grid.Modes{
		Mouse:          v.t.HasMouseMode(),
		AltScreen:      v.t.IsAltScreen(),
		BracketedPaste: v.t.BracketedPasteEnabled(),
	}
}

// SetCallbacks sets the callbacks; nil fields are ignored.
func (v *VT) SetCallbacks(cb Callbacks) {
	v.t.SetCallbacks(vt.Callbacks{
		Title: func(s string) {
			v.title = s
			if cb.Title != nil {
				cb.Title(s)
			}
		},
		WorkingDirectory: func(dir string) {
			if cb.Cwd != nil {
				cb.Cwd(dir)
			}
		},
		Bell: func() {
			if cb.Bell != nil {
				cb.Bell()
			}
		},
		Notify: func(title, body string) {
			if cb.Notify != nil {
				cb.Notify(title, body)
			}
		},
		ClipboardSet: func(sel, text string) {
			if cb.Clipboard != nil {
				cb.Clipboard(sel, text)
			}
		},
		PrivateOSC: func(n int, data []byte) {
			if cb.Private != nil {
				cb.Private(n, data)
			}
		},
		SemanticMark: func(m vt.SemanticMarker) {
			if cb.Mark != nil {
				cb.Mark(byte(m.Type), m.AbsLine, m.CapturedText, m.ExitCode)
			}
		},
	})
}

// EncodeKey returns the bytes for a key press.
func (v *VT) EncodeKey(k input.Key) string {
	return encodeKey(k, keyModes{
		kittyFlags:      v.t.KittyKeyboardFlags(),
		modifyOtherKeys: v.t.ModifyOtherKeys(),
		appCursor:       v.t.ApplicationCursorKeys(),
	})
}

// EncodeMouse returns the bytes for a mouse event, or "" when the program
// doesn't report the mouse.
func (v *VT) EncodeMouse(m input.Mouse) string {
	if !v.t.HasMouseMode() {
		return ""
	}
	um := uv.Mouse{X: m.X, Y: m.Y, Button: m.Button, Mod: m.Mod}
	var ev vt.Mouse
	switch m.Kind {
	case input.MousePress:
		ev = uv.MouseClickEvent(um)
	case input.MouseRelease:
		ev = uv.MouseReleaseEvent(um)
	case input.MouseMotion:
		ev = uv.MouseMotionEvent(um)
	case input.MouseWheel:
		ev = uv.MouseWheelEvent(um)
	default:
		return ""
	}
	return v.t.EncodeMouseEvent(ev)
}

// Paste returns pasted text ready for the program.
func (v *VT) Paste(text string) []byte {
	text = vt.SanitizePaste(text)
	if v.t.BracketedPasteEnabled() {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	return []byte(text)
}

// Screen returns the viewport scrolled back scroll lines.
func (v *VT) Screen(scroll int) *grid.Screen {
	cols, rows := v.Size()
	hist := v.t.ScrollbackLen()
	if v.t.IsAltScreen() {
		scroll = 0 // a full-screen program owns the screen; no scrollback
	}
	scroll = min(max(scroll, 0), hist)

	s := grid.NewScreen(cols, rows)
	s.Scroll, s.History, s.Title = scroll, hist, v.title
	s.Modes = v.Modes()
	top := hist - scroll // the absolute line at row 0
	for y := range rows {
		line := top + y
		if line < hist {
			fillRow(s.Row(y), v.t.ScrollbackLine(line))
			s.Wrapped[y], _ = v.t.ScrollbackSoftWrapped(line)
			continue
		}
		sy := line - hist
		row := s.Row(y)
		for x := 0; x < cols; x++ {
			c := v.t.CellAt(x, sy)
			if c == nil {
				continue
			}
			row[x] = convertCell(c)
			if c.Width == 2 && x+1 < cols {
				row[x+1] = grid.Cell{Cont: true, BG: row[x].BG}
				x++
			}
		}
		s.Wrapped[y], _ = v.t.RowSoftWrapped(sy)
	}

	pos := v.t.CursorPosition()
	shape, steady := v.t.CursorStyle()
	s.Cursor = grid.Cursor{
		X:       pos.X,
		Y:       pos.Y + scroll,
		Visible: !v.t.IsCursorHidden() && pos.Y+scroll < rows,
		Shape:   cursorShape(shape),
		Blink:   !steady,
	}
	return s
}

// fillRow copies a scrollback line into a row, cut or padded to its width.
func fillRow(row []grid.Cell, line uv.Line) {
	for x := 0; x < len(row) && x < len(line); x++ {
		row[x] = convertCell(&line[x])
		if line[x].Width == 2 && x+1 < len(row) {
			row[x+1] = grid.Cell{Cont: true, BG: row[x].BG}
			x++
		}
	}
}

func cursorShape(s vt.CursorStyle) grid.CursorShape {
	switch s {
	case vt.CursorUnderline:
		return grid.CursorUnderline
	case vt.CursorBar:
		return grid.CursorBar
	}
	return grid.CursorBlock
}

// convertCell turns an emulator cell into a grid cell.
func convertCell(c *uv.Cell) grid.Cell {
	if id, row, col, ok := vt.ParseSixelMarker(c.Content); ok {
		return grid.Cell{Img: id, IR: uint16(row), IC: uint16(col), BG: convertColor(c.Style.Bg)}
	}
	g := grid.Cell{
		FG:   convertColor(c.Style.Fg),
		BG:   convertColor(c.Style.Bg),
		UL:   convertColor(c.Style.UnderlineColor),
		Wide: c.Width == 2,
	}
	if c.Content != " " {
		g.Text = c.Content
	}
	a := c.Style.Attrs
	for _, m := range [...]struct {
		uv   uint8
		attr grid.Attr
	}{
		{uv.AttrBold, grid.Bold}, {uv.AttrFaint, grid.Faint},
		{uv.AttrItalic, grid.Italic}, {uv.AttrBlink, grid.Blink},
		{uv.AttrRapidBlink, grid.Blink}, {uv.AttrReverse, grid.Reverse},
		{uv.AttrConceal, grid.Conceal}, {uv.AttrStrikethrough, grid.Strike},
	} {
		if a&m.uv != 0 {
			g.Attr |= m.attr
		}
	}
	switch c.Style.Underline {
	case uv.UnderlineSingle:
		g.Attr |= grid.Underline
	case uv.UnderlineDouble:
		g.Attr |= grid.DoubleUnderline
	case uv.UnderlineCurly:
		g.Attr |= grid.CurlyUnderline
	case uv.UnderlineDotted:
		g.Attr |= grid.DottedUnderline
	case uv.UnderlineDashed:
		g.Attr |= grid.DashedUnderline
	}
	return g
}

// convertColor turns an emulator colour into a grid colour.
func convertColor(c color.Color) grid.Color {
	switch c := c.(type) {
	case nil:
		return grid.Default
	case ansi.BasicColor:
		return grid.Indexed(uint8(c))
	case ansi.IndexedColor:
		return grid.Indexed(uint8(c))
	}
	r, g, b, _ := c.RGBA()
	return grid.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// lineText returns absolute line n's cell texts (a wide character's second
// column is "") and whether the line soft-wraps into the next.
func (v *VT) lineText(n int) ([]string, bool) {
	hist := v.t.ScrollbackLen()
	if n < hist {
		line := v.t.ScrollbackLine(n)
		out := make([]string, len(line))
		for i, c := range line {
			out[i] = cellText(&c)
		}
		w, _ := v.t.ScrollbackSoftWrapped(n)
		return out, w
	}
	y := n - hist
	cols, rows := v.Size()
	if y >= rows {
		return nil, false
	}
	out := make([]string, cols)
	for x := range cols {
		if c := v.t.CellAt(x, y); c != nil {
			out[x] = cellText(c)
		}
	}
	w, _ := v.t.RowSoftWrapped(y)
	return out, w
}

func cellText(c *uv.Cell) string {
	if c.Content == "" && c.Width == 1 || vt.IsSixelMarker(c.Content) {
		return " "
	}
	return c.Content
}

// Text returns the text between a and b inclusive.
func (v *VT) Text(a, b input.Pos) string {
	if b.Before(a) {
		a, b = b, a
	}
	var sb strings.Builder
	for n := a.Line; n <= b.Line; n++ {
		cells, wrapped := v.lineText(n)
		from, to := 0, len(cells)
		if n == a.Line {
			from = min(max(a.Col, 0), len(cells))
		}
		if n == b.Line {
			to = min(max(b.Col+1, from), len(cells))
		}
		var line strings.Builder
		for _, t := range cells[from:to] {
			line.WriteString(t)
		}
		joined := wrapped && n != b.Line && to == len(cells)
		if joined {
			sb.WriteString(line.String())
			continue
		}
		sb.WriteString(strings.TrimRight(line.String(), " "))
		if n != b.Line {
			sb.WriteByte('\n')
		}
	}
	return sb.String()
}
