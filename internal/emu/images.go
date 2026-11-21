package emu

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"sync"

	"tuios.dev/vt"
)

// Images: the kitty graphics protocol and sixel (task R.7). The emulator
// decodes a picture, keeps its pixels, and vt marks the cells it covers;
// the markers travel with the text (so the picture scrolls with it) and the
// window draws each picture over its cells.

// maxImageBytes caps the pixels kept per terminal; the oldest go first.
const maxImageBytes = 64 << 20

// Picture is a decoded image and the cells it covers.
type Picture struct {
	Img        image.Image
	Cols, Rows int
}

// imageStore keeps one terminal's pictures.
type imageStore struct {
	mu     sync.Mutex
	byID   map[uint32]*Picture
	order  []uint32
	bytes  int
	upload map[uint32]*bytes.Buffer // kitty chunks still arriving (m=1)
	first  map[uint32]*vt.KittyCommand
	next   uint32
	guest  map[uint32]uint32 // a program's kitty image id → ours
	anon   uint32            // an upload without an id whose chunks still arrive
}

// alloc returns a new picture id. Marker cells can only hold ids up to
// vt.SixelMaxID, so ids wrap around (the oldest pictures are long gone by
// then). Call with mu held.
func (st *imageStore) alloc() uint32 {
	st.next = st.next%vt.SixelMaxID + 1
	return st.next
}

// ours maps a program's kitty image id to a picture id.
func (st *imageStore) ours(guest uint32) uint32 {
	st.mu.Lock()
	defer st.mu.Unlock()
	if guest == 0 {
		return st.alloc()
	}
	if id, ok := st.guest[guest]; ok {
		return id
	}
	id := st.alloc()
	st.guest[guest] = id
	return id
}

func newImageStore() *imageStore {
	return &imageStore{byID: map[uint32]*Picture{}, upload: map[uint32]*bytes.Buffer{},
		first: map[uint32]*vt.KittyCommand{}, guest: map[uint32]uint32{}}
}

func (st *imageStore) put(id uint32, p *Picture) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if old, ok := st.byID[id]; ok {
		st.bytes -= size(old.Img)
	} else {
		st.order = append(st.order, id)
	}
	st.byID[id] = p
	st.bytes += size(p.Img)
	for st.bytes > maxImageBytes && len(st.order) > 1 {
		gone := st.order[0]
		st.order = st.order[1:]
		if g, ok := st.byID[gone]; ok {
			st.bytes -= size(g.Img)
			delete(st.byID, gone)
		}
	}
}

func (st *imageStore) get(id uint32) *Picture {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.byID[id]
}

func (st *imageStore) drop(id uint32) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if p, ok := st.byID[id]; ok {
		st.bytes -= size(p.Img)
		delete(st.byID, id)
	}
}

func size(img image.Image) int {
	b := img.Bounds()
	return b.Dx() * b.Dy() * 4
}

// cellSize returns the emulator's cell size in pixels.
func (v *VT) cellSize() (int, int) {
	if cs, ok := v.t.(interface{ CellSize() (int, int) }); ok {
		w, h := cs.CellSize()
		if w > 0 && h > 0 {
			return w, h
		}
	}
	return vt.FallbackCellWidth, 2 * vt.FallbackCellWidth
}

// SetCellSize tells the emulator the window's cell size in pixels, for
// pictures and size reports.
func (v *VT) SetCellSize(w, h int) {
	if w > 0 && h > 0 {
		v.t.SetCellSize(w, h)
	}
}

// Picture returns a picture by id, or nil.
func (v *VT) Picture(id uint32) *Picture { return v.images.get(id) }

// setupImages installs the kitty and sixel handlers.
func (v *VT) setupImages() {
	v.images = newImageStore()
	v.t.SetSixelAdvertised(func() bool { return true })
	v.t.SetSixelPassthroughFunc(func(cmd *vt.SixelCommand, _, _ int) uint32 {
		si := vt.DecodeSixel(cmd)
		if si == nil {
			return 0
		}
		cw, ch := v.cellSize()
		rows, cols := vt.SixelCells(cmd, cw, ch)
		v.images.mu.Lock()
		id := v.images.alloc()
		v.images.mu.Unlock()
		v.images.put(id, &Picture{Img: sixelToRGBA(si), Cols: cols, Rows: rows})
		return id
	})
	v.t.SetKittyPassthroughFunc(v.kitty)
}

func sixelToRGBA(si *vt.SixelImage) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, si.Width, si.Height))
	for i, p := range si.Pix {
		if p == 0 || int(p-1) >= len(si.Palette) {
			continue
		}
		c := si.Palette[p-1]
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = c.R, c.G, c.B, 0xff
	}
	return img
}

// reply answers a kitty command unless it asked to be quiet.
func (v *VT) reply(cmd *vt.KittyCommand, ok bool, msg string) {
	if cmd.Quiet >= 2 || ok && cmd.Quiet >= 1 || cmd.ImageID == 0 {
		return
	}
	if ok {
		msg = "OK"
	}
	v.t.WriteResponse(vt.BuildKittyResponse(ok, cmd.ImageID, msg))
}

// kitty handles one kitty graphics command.
func (v *VT) kitty(cmd *vt.KittyCommand, _ []byte) {
	if cmd.PayloadErr != nil {
		return
	}
	switch cmd.Action {
	case vt.KittyActionQuery:
		v.reply(cmd, true, "")
		return
	case vt.KittyActionDelete:
		switch cmd.Delete {
		case 'i', 'I':
			id := v.images.ours(cmd.ImageID)
			v.t.EraseImageMarkers(func(x uint32) bool { return x == id })
			if cmd.Delete == 'I' {
				v.images.drop(id)
			}
		default:
			v.t.EraseImageMarkers(func(uint32) bool { return true })
		}
		return
	}
	var id uint32
	v.images.mu.Lock()
	anon := v.images.anon
	v.images.mu.Unlock()
	if cmd.ImageID == 0 && anon != 0 {
		id = anon // the next chunk of an upload without an id
	} else {
		id = v.images.ours(cmd.ImageID)
	}
	transmit := cmd.Action == vt.KittyActionTransmit || cmd.Action == vt.KittyActionTransmitPlace || cmd.Action == 0
	if transmit {
		v.images.mu.Lock()
		buf := v.images.upload[id]
		if buf == nil {
			buf = &bytes.Buffer{}
			v.images.upload[id] = buf
			v.images.first[id] = cmd // the first chunk carries the keys
		}
		first := v.images.first[id]
		v.images.mu.Unlock()
		data := cmd.Data
		if len(data) == 0 && cmd.FilePath != "" && (cmd.Medium == 'f' || cmd.Medium == 't') {
			if b, err := readImageFile(cmd.FilePath, cmd.Offset, cmd.Size); err == nil {
				data = b
				if cmd.Medium == 't' && vt.KittyInTempDir(cmd.FilePath) {
					_ = os.Remove(cmd.FilePath)
				}
			}
		}
		if buf.Len()+len(data) > maxImageBytes {
			v.dropUpload(id)
			v.reply(cmd, false, "EFBIG:image too big")
			return
		}
		buf.Write(data)
		v.images.mu.Lock()
		if first.ImageID == 0 && cmd.More {
			v.images.anon = id
		} else if v.images.anon == id {
			v.images.anon = 0
		}
		v.images.mu.Unlock()
		if cmd.More {
			return // more chunks follow
		}
		v.dropUpload(id)
		img, err := decodeKitty(first, buf.Bytes())
		if err != nil {
			v.reply(first, false, "EBADF:"+err.Error())
			return
		}
		cmd = first
		cols, rows := v.cellsFor(cmd, img)
		v.images.put(id, &Picture{Img: img, Cols: cols, Rows: rows})
		if cmd.Action == vt.KittyActionTransmit {
			v.reply(cmd, true, "")
			return
		}
	}
	// Display (a=T after the upload, or a=p for an image sent before).
	p := v.images.get(id)
	if p == nil {
		v.reply(cmd, false, "ENOENT:no such image")
		return
	}
	cols, rows := p.Cols, p.Rows
	if cmd.Columns > 0 || cmd.Rows > 0 {
		cols, rows = v.cellsFor(cmd, p.Img)
		p.Cols, p.Rows = cols, rows
	}
	v.t.PlaceImageMarkers(rows, cols, id, cmd.CursorMove != 1)
	v.reply(cmd, true, "")
}

func (v *VT) dropUpload(id uint32) {
	v.images.mu.Lock()
	delete(v.images.upload, id)
	delete(v.images.first, id)
	v.images.mu.Unlock()
}

// cellsFor is how many cells a picture covers: the c and r keys, or its
// pixel size over the cell size.
func (v *VT) cellsFor(cmd *vt.KittyCommand, img image.Image) (cols, rows int) {
	cw, ch := v.cellSize()
	b := img.Bounds()
	cols, rows = cmd.Columns, cmd.Rows
	switch {
	case cols > 0 && rows == 0:
		rows = (b.Dy()*cols*cw/max(b.Dx(), 1) + ch - 1) / ch
	case rows > 0 && cols == 0:
		cols = (b.Dx()*rows*ch/max(b.Dy(), 1) + cw - 1) / cw
	case cols == 0 && rows == 0:
		cols, rows = (b.Dx()+cw-1)/cw, (b.Dy()+ch-1)/ch
	}
	return max(cols, 1), max(rows, 1)
}

// readImageFile reads an image a program left in a file (t=f or t=t).
func readImageFile(path string, off, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if off > 0 {
		if _, err := f.Seek(int64(off), io.SeekStart); err != nil {
			return nil, err
		}
	}
	var r io.Reader = f
	if n > 0 {
		r = io.LimitReader(f, int64(n))
	}
	return io.ReadAll(io.LimitReader(r, maxImageBytes))
}

// decodeKitty turns an upload into an image: PNG, or raw RGB/RGBA.
func decodeKitty(cmd *vt.KittyCommand, data []byte) (image.Image, error) {
	if cmd.Compression == vt.KittyCompressionZlib {
		zr, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if data, err = io.ReadAll(io.LimitReader(zr, maxImageBytes)); err != nil {
			return nil, err
		}
	}
	switch cmd.Format {
	case vt.KittyFormatPNG:
		return png.Decode(bytes.NewReader(data))
	case vt.KittyFormatRGB, vt.KittyFormatRGBA, 0:
		bpp := 4
		if cmd.Format == vt.KittyFormatRGB {
			bpp = 3
		}
		w, h := cmd.Width, cmd.Height
		if w <= 0 || h <= 0 || len(data) < w*h*bpp {
			return nil, errBadImage
		}
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := 0; i < w*h; i++ {
			a := uint8(0xff)
			if bpp == 4 {
				a = data[i*4+3]
			}
			img.SetNRGBA(i%w, i/w, color.NRGBA{R: data[i*bpp], G: data[i*bpp+1], B: data[i*bpp+2], A: a})
		}
		return img, nil
	}
	return nil, errBadImage
}

type imageErr string

func (e imageErr) Error() string { return string(e) }

const errBadImage = imageErr("unsupported image data")
