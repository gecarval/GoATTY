package window

import (
	"image"

	"gioui.org/f32"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/gecarval/GoaTTY/internal/grid"
)

// picOp caches a picture's GPU image op.
type picOp struct {
	img image.Image
	op  paint.ImageOp
}

// DrawPictures draws every picture on the screen over the cells it covers
// (task R.7). A picture's cells carry their place in it, so one scrolled
// half off the top still draws from the right origin.
func (p *Painter) DrawPictures(ops *op.Ops, s *grid.Screen, origin image.Point, src PictureSource) {
	type place struct{ x, y, cols, rows int }
	places := map[uint32]*place{}
	for y := range s.Rows {
		for x, c := range s.Row(y) {
			if c.Img == 0 {
				continue
			}
			ox, oy := x-int(c.IC), y-int(c.IR)
			pl, ok := places[c.Img]
			if !ok {
				pl = &place{x: ox, y: oy}
				places[c.Img] = pl
			}
			pl.cols = max(pl.cols, int(c.IC)+1)
			pl.rows = max(pl.rows, int(c.IR)+1)
		}
	}
	if len(places) == 0 {
		return
	}
	if p.pics == nil {
		p.pics = map[uint32]picOp{}
	}
	cw, ch := p.M.CellW, p.M.CellH
	area := clip.Rect(image.Rect(origin.X, origin.Y, origin.X+s.Cols*cw, origin.Y+s.Rows*ch)).Push(ops)
	defer area.Pop()
	for id, pl := range places {
		img, cols, rows := src.Picture(id)
		if cols > 0 && rows > 0 {
			pl.cols, pl.rows = cols, rows
		}
		if img == nil {
			continue // a remote picture still on its way
		}
		po, ok := p.pics[id]
		if !ok || po.img != img {
			po = picOp{img: img, op: paint.NewImageOp(img)}
			p.pics[id] = po
		}
		b := img.Bounds()
		// The picture fills the cells it covers.
		w, h := float32(pl.cols*cw), float32(pl.rows*ch)
		sx, sy := w/float32(b.Dx()), h/float32(b.Dy())
		x0, y0 := float32(origin.X+pl.x*cw), float32(origin.Y+pl.y*ch)
		tr := op.Affine(f32.AffineId().Scale(f32.Pt(0, 0), f32.Pt(sx, sy)).Offset(f32.Pt(x0, y0))).Push(ops)
		po.op.Add(ops)
		paint.PaintOp{}.Add(ops)
		tr.Pop()
	}
	if len(p.pics) > 64 {
		clear(p.pics)
	}
}
