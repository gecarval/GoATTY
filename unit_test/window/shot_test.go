//go:build headless

package window_test

import (
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/op"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/pane"
	"github.com/gecarval/GoATTY/internal/window"
)

// TestScreenshot draws a real shell's screen offscreen and saves a PNG to
// $GOATTY_SHOT, to look at the renderer without opening a window:
//
//	GOATTY_SHOT=/tmp/shot.png go test -tags headless -run Screenshot ./internal/window
func TestScreenshot(t *testing.T) {
	out := os.Getenv("GOATTY_SHOT")
	if out == "" {
		t.Skip("set GOATTY_SHOT")
	}
	cmd := os.Getenv("GOATTY_SHOT_CMD")
	if cmd == "" {
		cmd = "ls --color=always /usr; printf '\\e[1mbold\\e[0m \\e[3mitalic\\e[0m \\e[4munder\\e[0m \\e[9mstrike\\e[0m \\e[7mreverse\\e[0m \\e[38;2;255;128;0mrgb\\e[0m 名前 🐐 -> != \\n'"
	}
	cfg0 := config.Default()
	pt0 := window.Painter{Shaper: window.NewShaper(), Faces: window.NewFaces(window.ResolveFamily(cmpOr(os.Getenv("GOATTY_SHOT_FONT"), cfg0.Font.Family)), cfg0.Font.Emoji)}
	m0 := window.Measure(pt0.Shaper, pt0.Faces.Regular, float32(cfg0.Font.Size*96/72))
	p, err := pane.New(pane.Options{Command: []string{"bash", "--norc", "-i"}, Env: []string{"PS1=\\u@goatty:\\w\\$ "}, Cols: 90, Rows: 20,
		CellW: m0.CellW, CellH: m0.CellH})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	time.Sleep(300 * time.Millisecond)
	p.Write([]byte(cmd + "\n"))
	time.Sleep(time.Second)
	s := p.Screen(0)
	if !strings.Contains(p.String(), "bin") {
		t.Logf("screen:\n%s", p.String())
	}

	cfg := config.Default()
	pt := window.Painter{Shaper: window.NewShaper(), Faces: window.NewFaces(window.ResolveFamily(cmpOr(os.Getenv("GOATTY_SHOT_FONT"), cfg.Font.Family)), cfg.Font.Emoji), Theme: window.NewTheme(cfg.Colors)}
	pt.M = window.Measure(pt.Shaper, pt.Faces.Regular, float32(cfg.Font.Size*96/72))
	w, h := s.Cols*pt.M.CellW+16, s.Rows*pt.M.CellH+16+3*pt.M.CellH
	hw, err := headless.NewWindow(w, h)
	if err != nil {
		t.Skip("no headless GPU:", err)
	}
	defer hw.Release()
	var ops op.Ops
	window.FillRect(&ops, image.Rect(0, 0, w, h), pt.Theme.Bg)
	sel := window.SelRange{A: inputPos(s, 0, 0), B: inputPos(s, 0, 8), OK: true}
	top := 8
	if os.Getenv("GOATTY_SHOT_TABS") != "" {
		ww := &window.Win{Painter: pt, Pad: 8}
		ww.DrawTabs(&ops, image.Pt(w, h), []window.Tab{{Title: "★ B1", State: "working"}, {Title: "◆ B2 · ui-builder", Active: true, State: "done"}, {Title: "◆ B3 · go-tester", State: "blocked"}})
		top = 8 + window.TabBarHeight(pt.M.CellH)
	}
	pt.Draw(&ops, s, image.Pt(8, top), sel, true, true)
	pt.DrawPictures(&ops, s, image.Pt(8, 8), window.NewLocal(p))
	// Overlays draw through a window with only a painter.
	ww := &window.Win{Painter: pt}
	if os.Getenv("GOATTY_SHOT_MENU") != "" {
		sessionMenuForShot().Draw(ww, &ops, image.Pt(w, h))
	}
	if os.Getenv("GOATTY_SHOT_CONTEXT") != "" {
		cs := window.ContextScreen(window.ContextItems(true, true, cfg.Bindings()), 1)
		pt.Draw(&ops, cs, image.Pt(w/3, 2*pt.M.CellH), window.SelRange{}, false, true)
	}
	if os.Getenv("GOATTY_SHOT_PROMPT") != "" {
		ps := &window.PromptState{P: &window.Prompt{Title: "New session", Label: "Name this session:", Default: "C1"}}
		ps.Draw(ww, &ops, image.Pt(w, h))
	}
	if q := os.Getenv("GOATTY_SHOT_DIALOG"); q != "" {
		(&window.DialogState{Title: "Orchestrator", Question: q, Sel: 1}).Draw(ww, &ops, image.Pt(w, h))
	}
	if err := hw.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if err := hw.Screenshot(img); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Create(out)
	defer f.Close()
	png.Encode(f, img)
	t.Logf("cell %dx%d, saved %s", pt.M.CellW, pt.M.CellH, out)
}

func inputPos(s *grid.Screen, y, x int) input.Pos {
	return input.Pos{Line: s.History - s.Scroll + y, Col: x}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func sessionMenuForShot() *window.MenuState {
	m := &window.Menu{Title: "Which session do you want to resume?", Hint: "enter open · ↑↓ move · ctrl+x kill · esc close", Filter: true, Items: []window.MenuItem{
		{Mark: "★", Label: "B1", Detail: "claude idle  just now"},
		{Mark: "◆", Label: "  B2 · ui-builder", Detail: "claude blocked", Disabled: true},
		{Mark: "●", Label: "C1", Detail: "zsh  1 min ago"},
		{Mark: "●", Label: "A1", Detail: "nvim  14 min ago", Alert: true},
		{Mark: "+", Label: "new session"},
	}, Sel: 2}
	ms := &window.MenuState{M: m, Sel: m.Sel}
	ms.Fix()
	return ms
}
