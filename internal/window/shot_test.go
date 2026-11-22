//go:build headless

package window

import (
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/op"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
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
	pt0 := painter{shaper: newShaper(), faces: newFaces(resolveFamily(cmpOr(os.Getenv("GOATTY_SHOT_FONT"), cfg0.Font.Family)), cfg0.Font.Emoji)}
	m0 := measure(pt0.shaper, pt0.faces.regular, float32(cfg0.Font.Size*96/72))
	p, err := pane.New(pane.Options{Command: []string{"bash", "--norc", "-i"}, Env: []string{"PS1=\\u@goatty:\\w\\$ "}, Cols: 90, Rows: 20,
		CellW: m0.cellW, CellH: m0.cellH})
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
	pt := painter{shaper: newShaper(), faces: newFaces(resolveFamily(cmpOr(os.Getenv("GOATTY_SHOT_FONT"), cfg.Font.Family)), cfg.Font.Emoji), theme: newTheme(cfg.Colors)}
	pt.m = measure(pt.shaper, pt.faces.regular, float32(cfg.Font.Size*96/72))
	w, h := s.Cols*pt.m.cellW+16, s.Rows*pt.m.cellH+16+3*pt.m.cellH
	hw, err := headless.NewWindow(w, h)
	if err != nil {
		t.Skip("no headless GPU:", err)
	}
	defer hw.Release()
	var ops op.Ops
	fillRect(&ops, image.Rect(0, 0, w, h), pt.theme.bg)
	sel := selRange{a: inputPos(s, 0, 0), b: inputPos(s, 0, 8), ok: true}
	top := 8
	if os.Getenv("GOATTY_SHOT_TABS") != "" {
		ww := &win{painter: pt, pad: 8}
		ww.drawTabs(&ops, image.Pt(w, h), []Tab{{Title: "★ B1", State: "working"}, {Title: "◆ B2 · ui-builder", Active: true, State: "done"}, {Title: "◆ B3 · go-tester", State: "blocked"}})
		top = 8 + tabBarHeight(pt.m.cellH)
	}
	pt.draw(&ops, s, image.Pt(8, top), sel, true, true)
	pt.drawPictures(&ops, s, image.Pt(8, 8), NewLocal(p))
	if os.Getenv("GOATTY_SHOT_MENU") != "" {
		ww := &win{painter: pt}
		ww.menu = sessionMenuForShot()
		ww.drawMenu(&ops, image.Pt(w, h))
	}
	if os.Getenv("GOATTY_SHOT_PROMPT") != "" {
		ww := &win{painter: pt, prompt: &promptState{p: &Prompt{Title: "New session", Label: "Name this session:", Default: "C1"}}}
		ww.drawPrompt(&ops, image.Pt(w, h))
	}
	if q := os.Getenv("GOATTY_SHOT_DIALOG"); q != "" {
		ww := &win{painter: pt, asking: &pendingAsk{title: "Orchestrator", question: q, sel: 1}}
		ww.drawDialog(&ops, image.Pt(w, h))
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
	t.Logf("cell %dx%d, saved %s", pt.m.cellW, pt.m.cellH, out)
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

func sessionMenuForShot() *menuState {
	m := &Menu{Title: "Which session do you want to resume?", Hint: "enter open · ↑↓ move · ctrl+x kill · esc close", Filter: true, Items: []MenuItem{
		{Mark: "★", Label: "B1", Detail: "claude idle  just now"},
		{Mark: "◆", Label: "  B2 · ui-builder", Detail: "claude blocked", Disabled: true},
		{Mark: "●", Label: "C1", Detail: "zsh  1 min ago"},
		{Mark: "●", Label: "A1", Detail: "nvim  14 min ago", Alert: true},
		{Mark: "+", Label: "new session"},
	}, Sel: 2}
	ms := &menuState{m: m, sel: m.Sel}
	ms.fix()
	return ms
}
