package window

import (
	"image"
	"image/color"

	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

// theme holds the resolved colours.
type theme struct {
	fg, bg, cursor, selection color.NRGBA
	palette                   [256]color.NRGBA
}

func newTheme(c config.Colors) theme {
	var t theme
	t.fg, _ = config.ParseColor(c.Foreground)
	t.bg, _ = config.ParseColor(c.Background)
	t.cursor, _ = config.ParseColor(c.Cursor)
	t.selection, _ = config.ParseColor(c.Selection)
	for i := 0; i < 16 && i < len(c.Palette); i++ {
		t.palette[i], _ = config.ParseColor(c.Palette[i])
	}
	// 16-231: the 6×6×6 cube; 232-255: greys (xterm's values).
	level := func(n int) uint8 {
		if n == 0 {
			return 0
		}
		return uint8(55 + n*40)
	}
	for i := 16; i < 232; i++ {
		n := i - 16
		t.palette[i] = color.NRGBA{R: level(n / 36), G: level(n / 6 % 6), B: level(n % 6), A: 0xff}
	}
	for i := 232; i < 256; i++ {
		v := uint8(8 + (i-232)*10)
		t.palette[i] = color.NRGBA{R: v, G: v, B: v, A: 0xff}
	}
	return t
}

// color resolves a cell colour; def is the default for its role.
func (t *theme) color(c grid.Color, def color.NRGBA) color.NRGBA {
	if i, ok := c.Index(); ok {
		return t.palette[i]
	}
	if r, g, b, ok := c.RGB(); ok {
		return color.NRGBA{R: r, G: g, B: b, A: 0xff}
	}
	return def
}

// cellColors returns a cell's text and background colours after reverse
// video, faint and selection.
func (t *theme) cellColors(c grid.Cell, selected bool) (fg, bg color.NRGBA, bgSet bool) {
	fg = t.color(c.FG, t.fg)
	bg = t.color(c.BG, t.bg)
	bgSet = !c.BG.IsDefault()
	if c.Attr&grid.Reverse != 0 {
		fg, bg, bgSet = bg, fg, true
	}
	if selected {
		bg, bgSet = t.selection, true
	}
	if c.Attr&grid.Faint != 0 {
		fg.A = 0x99
	}
	return fg, bg, bgSet
}

// painter draws a grid.Screen.
type painter struct {
	shaper *text.Shaper
	faces  faces
	m      metrics
	theme  theme
	glyphs []text.Glyph // reused between runs
	// noLigatures shapes every cell on its own, so -> and != never join.
	noLigatures bool
	pics        map[uint32]picOp
}

func fillRect(ops *op.Ops, r image.Rectangle, c color.NRGBA) {
	paint.FillShape(ops, c, clip.Rect(r).Op())
}

// selection is a normalised selection range in absolute lines, or empty.
type selRange struct {
	a, b input.Pos
	ok   bool
}

func (s selRange) contains(line, col int) bool {
	if !s.ok {
		return false
	}
	p := input.Pos{Line: line, Col: col}
	return !p.Before(s.a) && !s.b.Before(p)
}

// draw paints the screen with its top-left cell at origin.
func (p *painter) draw(ops *op.Ops, s *grid.Screen, origin image.Point, sel selRange, cursorOn, focused bool) {
	cw, ch := p.m.cellW, p.m.cellH
	top := s.History - s.Scroll // absolute line of row 0

	for y := range s.Rows {
		row := s.Row(y)
		y0 := origin.Y + y*ch
		// Backgrounds, merged into runs of one colour.
		start, runBG, inRun := 0, color.NRGBA{}, false
		for x := 0; x <= s.Cols; x++ {
			var bg color.NRGBA
			set := false
			if x < s.Cols {
				_, bg, set = p.theme.cellColors(row[x], sel.contains(top+y, x))
			}
			if inRun && (!set || bg != runBG) {
				fillRect(ops, image.Rect(origin.X+start*cw, y0, origin.X+x*cw, y0+ch), runBG)
				inRun = false
			}
			if set && !inRun {
				start, runBG, inRun = x, bg, true
			}
		}
		p.drawText(ops, row, origin, y0, top+y, sel)
	}

	if s.Cursor.Visible {
		p.drawCursor(ops, s, origin, cursorOn, focused)
	}
}

// runStyle is what must stay the same along one shaped run of text.
type runStyle struct {
	fg           color.NRGBA
	bold, italic bool
}

// drawText shapes each row in runs of one style and puts every glyph on its
// cell's column, so fallback fonts and ligatures stay on the grid.
func (p *painter) drawText(ops *op.Ops, row []grid.Cell, origin image.Point, y0, line int, sel selRange) {
	var (
		buf   []rune
		cols  []int
		style runStyle
	)
	flush := func() {
		if len(buf) > 0 {
			p.drawRun(ops, string(buf), cols, style, origin.X, y0)
		}
		buf, cols = buf[:0], cols[:0]
	}
	for x, c := range row {
		if c.Cont {
			continue
		}
		fg, _, _ := p.theme.cellColors(c, sel.contains(line, x))
		st := runStyle{fg: fg, bold: c.Attr&grid.Bold != 0, italic: c.Attr&grid.Italic != 0}
		txt := c.Text
		if txt == "" || c.Attr&grid.Conceal != 0 {
			txt = " "
		}
		if rs := []rune(txt); len(rs) == 1 && cellDrawn(rs[0]) {
			w := p.m.cellW
			if c.Wide {
				w *= 2
			}
			drawCellGlyph(ops, rs[0], origin.X+x*p.m.cellW, y0, w, p.m.cellH, fg)
			txt = " " // keep the run's columns; the shape is drawn
		}
		if st != style || p.noLigatures {
			flush()
			style = st
		}
		for _, r := range txt {
			buf = append(buf, r)
			cols = append(cols, x)
		}
		p.drawDecorations(ops, c, fg, origin.X+x*p.m.cellW, y0)
	}
	flush()
}

// drawRun shapes one run and paints it.
func (p *painter) drawRun(ops *op.Ops, s string, cols []int, st runStyle, x0, y0 int) {
	allSpace := true
	for _, r := range s {
		if r != ' ' {
			allSpace = false
			break
		}
	}
	if allSpace {
		return
	}
	p.shaper.LayoutString(text.Parameters{
		Font:     p.faces.pick(st.bold, st.italic),
		PxPerEm:  p.m.pxPerEm,
		MaxWidth: 1 << 24,
		MaxLines: 1,
	}, s)
	gs := p.glyphs[:0]
	runeIdx, clusterStart := 0, 0
	for g, ok := p.shaper.NextGlyph(); ok; g, ok = p.shaper.NextGlyph() {
		gs = append(gs, g)
		if g.Flags&text.FlagClusterBreak == 0 {
			continue
		}
		col := cols[min(runeIdx, len(cols)-1)]
		base := gs[clusterStart].X
		for i := clusterStart; i < len(gs); i++ {
			gs[i].X = fixed.I(col*p.m.cellW) + gs[i].X - base
		}
		runeIdx += int(g.Runes)
		clusterStart = len(gs)
	}
	p.glyphs = gs
	if len(gs) == 0 {
		return
	}
	off := op.Offset(image.Pt(x0+gs[0].X.Round(), y0+p.m.baseline)).Push(ops)
	outline := clip.Outline{Path: p.shaper.Shape(gs)}.Op().Push(ops)
	paint.ColorOp{Color: st.fg}.Add(ops)
	paint.PaintOp{}.Add(ops)
	outline.Pop()
	if call := p.shaper.Bitmaps(gs); call != (op.CallOp{}) {
		call.Add(ops)
	}
	off.Pop()
}

// drawDecorations draws underlines and strike-through for one cell.
func (p *painter) drawDecorations(ops *op.Ops, c grid.Cell, fg color.NRGBA, x, y0 int) {
	if c.Attr&(grid.AnyUnderline|grid.Strike) == 0 {
		return
	}
	w := p.m.cellW
	if c.Wide {
		w *= 2
	}
	thick := max(p.m.cellH/16, 1)
	ul := fg
	if !c.UL.IsDefault() {
		ul = p.theme.color(c.UL, fg)
	}
	under := y0 + p.m.baseline + max(thick, (p.m.cellH-p.m.baseline)/3)
	switch {
	case c.Attr&grid.DoubleUnderline != 0:
		fillRect(ops, image.Rect(x, under, x+w, under+thick), ul)
		fillRect(ops, image.Rect(x, under+2*thick, x+w, under+3*thick), ul)
	case c.Attr&grid.CurlyUnderline != 0:
		for i := 0; i < w; i += 2 {
			dy := 0
			if (i/2)%2 == 1 {
				dy = thick
			}
			fillRect(ops, image.Rect(x+i, under+dy, x+i+2, under+dy+thick), ul)
		}
	case c.Attr&(grid.DottedUnderline|grid.DashedUnderline) != 0:
		step := 2
		if c.Attr&grid.DashedUnderline != 0 {
			step = 4
		}
		for i := 0; i < w; i += 2 * step {
			fillRect(ops, image.Rect(x+i, under, x+min(i+step, w), under+thick), ul)
		}
	case c.Attr&grid.Underline != 0:
		fillRect(ops, image.Rect(x, under, x+w, under+thick), ul)
	}
	if c.Attr&grid.Strike != 0 {
		mid := y0 + p.m.cellH/2
		fillRect(ops, image.Rect(x, mid, x+w, mid+thick), fg)
	}
}

// drawCursor draws the cursor in its shape; an unfocused window shows a
// hollow block.
func (p *painter) drawCursor(ops *op.Ops, s *grid.Screen, origin image.Point, on, focused bool) {
	if !on && focused {
		return
	}
	c := s.Cursor
	if c.Y < 0 || c.Y >= s.Rows || c.X < 0 || c.X >= s.Cols {
		return
	}
	cw, ch := p.m.cellW, p.m.cellH
	x0, y0 := origin.X+c.X*cw, origin.Y+c.Y*ch
	if s.At(c.X, c.Y).Wide {
		cw *= 2
	}
	thick := max(ch/12, 1)
	col := p.theme.cursor
	if !focused {
		fillRect(ops, image.Rect(x0, y0, x0+cw, y0+thick), col)
		fillRect(ops, image.Rect(x0, y0+ch-thick, x0+cw, y0+ch), col)
		fillRect(ops, image.Rect(x0, y0, x0+thick, y0+ch), col)
		fillRect(ops, image.Rect(x0+cw-thick, y0, x0+cw, y0+ch), col)
		return
	}
	switch c.Shape {
	case grid.CursorBar:
		fillRect(ops, image.Rect(x0, y0, x0+max(thick, 2), y0+ch), col)
	case grid.CursorUnderline:
		fillRect(ops, image.Rect(x0, y0+ch-max(thick, 2), x0+cw, y0+ch), col)
	default:
		fillRect(ops, image.Rect(x0, y0, x0+cw, y0+ch), col)
		// Redraw the character under the block in the background colour.
		cell := s.At(c.X, c.Y)
		if cell.Text != "" {
			p.drawRun(ops, cell.Text, make([]int, len([]rune(cell.Text))),
				runStyle{fg: p.theme.bg, bold: cell.Attr&grid.Bold != 0, italic: cell.Attr&grid.Italic != 0},
				x0, y0)
		}
	}
}
