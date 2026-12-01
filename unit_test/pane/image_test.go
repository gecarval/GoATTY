package pane_test

import (
	"github.com/gecarval/GoaTTY/internal/pane"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func testPNG(t *testing.T) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for i := range 40 * 40 {
		img.SetNRGBA(i%40, i/40, color.NRGBA{R: 200, A: 255})
	}
	path := filepath.Join(t.TempDir(), "goat.png")
	f, _ := os.Create(path)
	png.Encode(f, img)
	f.Close()
	return path
}

// imageCells counts cells an image covers on the screen.
func imageCells(p *pane.Pane) (int, uint32) {
	s := p.Screen(0)
	n, id := 0, uint32(0)
	for _, c := range s.Cells {
		if c.Img != 0 {
			n++
			id = c.Img
		}
	}
	return n, id
}

func runImageCmd(t *testing.T, tool string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Skip(tool + " not installed")
	}
	t.Setenv("TERM", "xterm-256color")
	p, err := pane.New(pane.Options{Command: append([]string{tool}, args...), Cols: 40, Rows: 12, CellW: 10, CellH: 20})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	deadline := time.Now().Add(5 * time.Second)
	for {
		n, id := imageCells(p)
		if n > 0 && p.Picture(id) != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s drew no image; screen:\n%s", tool, p.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	n, id := imageCells(p)
	pic := p.Picture(id)
	// 40×40 px over 10×20 px cells: 4 columns, 2 rows.
	if pic.Cols != 4 || pic.Rows != 2 || n != 8 {
		t.Fatalf("%s: %d cells, picture %dx%d cells", tool, n, pic.Cols, pic.Rows)
	}
	if c := color.NRGBAModel.Convert(pic.Img.At(5, 5)).(color.NRGBA); c.R < 150 || c.G > 60 {
		t.Fatalf("%s: pixel %v", tool, c)
	}
}

func TestKittenIcat(t *testing.T) {
	runImageCmd(t, "kitten", "icat", "--transfer-mode=stream", "--align=left", "--hold", testPNG(t))
}

func TestSixel(t *testing.T) {
	if _, err := exec.LookPath("magick"); err != nil {
		t.Skip("magick not installed")
	}
	runImageCmd(t, "sh", "-c", "magick "+testPNG(t)+" sixel:- | cat; sleep 5")
}
