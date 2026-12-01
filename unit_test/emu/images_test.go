package emu_test

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/input"
)

func pngBytes(w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		img.SetNRGBA(i%w, i/w, color.NRGBA{B: 255, A: 255})
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func countImg(v *emu.VT) (int, uint32) {
	n, id := 0, uint32(0)
	for _, c := range v.Screen(0).Cells {
		if c.Img != 0 {
			n++
			id = c.Img
		}
	}
	return n, id
}

func TestKittyChunkedWithoutID(t *testing.T) {
	v := emu.New(40, 12, 0)
	v.SetCellSize(10, 20)
	b64 := base64.StdEncoding.EncodeToString(pngBytes(30, 50))
	mid := len(b64) / 2 / 4 * 4
	v.Write([]byte("\x1b_Ga=T,f=100,m=1;" + b64[:mid] + "\x1b\\"))
	v.Write([]byte("\x1b_Gm=0;" + b64[mid:] + "\x1b\\"))
	n, id := countImg(v)
	pic := v.Picture(id)
	if pic == nil || pic.Cols != 3 || pic.Rows != 3 || n != 9 {
		t.Fatalf("cells %d, picture %+v", n, pic)
	}
	if got := v.Text(posAt(v, 0, 0), posAt(v, 0, 5)); got != "" {
		t.Fatalf("image cells copy as text: %q", got)
	}
	// Delete everything: the cells go blank.
	v.Write([]byte("\x1b_Ga=d\x1b\\"))
	if n, _ := countImg(v); n != 0 {
		t.Fatalf("%d image cells after delete", n)
	}
}

func TestKittyPlaceColumns(t *testing.T) {
	v := emu.New(40, 12, 0)
	v.SetCellSize(10, 20)
	v.Write([]byte("\x1b_Ga=t,f=100,i=42,q=2;" + base64.StdEncoding.EncodeToString(pngBytes(100, 100)) + "\x1b\\"))
	v.Write([]byte("\x1b_Ga=p,i=42,c=6,q=2\x1b\\"))
	n, _ := countImg(v)
	if n != 6*3 { // 6 columns of 10 px = 60 px wide, so 60 px tall = 3 rows
		t.Fatalf("cells %d", n)
	}
}

func posAt(v *emu.VT, y, x int) input.Pos { return input.Pos{Line: v.HistoryLen() + y, Col: x} }
