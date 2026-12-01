package window_test

import (
	"github.com/gecarval/GoaTTY/internal/window"
	"strings"
	"testing"
)

func sessionMenu() *window.MenuState {
	m := &window.Menu{Title: "Sessions", Filter: true, Items: []window.MenuItem{
		{Mark: "★", Label: "api-work", Detail: "claude working"},
		{Mark: "◆", Label: "  A2 · ui-builder", Disabled: true},
		{Mark: "●", Label: "notes", Detail: "nvim"},
		{Mark: "+", Label: "new session"},
	}}
	ms := &window.MenuState{M: m}
	ms.Fix()
	return ms
}

func TestMenuSkipsDisabledRows(t *testing.T) {
	ms := sessionMenu()
	ms.Move(+1)
	if ms.Sel != 2 {
		t.Fatalf("down from api-work landed on %d, want notes (2)", ms.Sel)
	}
	ms.Move(-1)
	if ms.Sel != 0 {
		t.Fatalf("up landed on %d", ms.Sel)
	}
}

func TestMenuFilter(t *testing.T) {
	ms := sessionMenu()
	ms.Filter = "not"
	ms.Fix()
	if ms.Sel != 2 || len(ms.Visible()) != 1 {
		t.Fatalf("filter: sel %d visible %v", ms.Sel, ms.Visible())
	}
}

func TestMenuScreen(t *testing.T) {
	ms := sessionMenu()
	scr, y0 := window.MenuScreen(ms, 100, 30)
	row := func(y int) string {
		var b strings.Builder
		for _, c := range scr.Row(y) {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	if !strings.Contains(row(0), "┐Sessions┌") || !strings.Contains(row(1), "type to filter") {
		t.Fatalf("header %q / %q", row(0), row(1))
	}
	if !strings.Contains(row(y0), "★ api-work") || !strings.Contains(row(y0), "claude working") {
		t.Fatalf("first row %q", row(y0))
	}
	if scr.At(2, y0).BG == scr.At(2, y0+2).BG {
		t.Fatal("the chosen row isn't filled")
	}
}

func TestLongMenuScrolls(t *testing.T) {
	m := &window.Menu{Title: "many"}
	for range 50 {
		m.Items = append(m.Items, window.MenuItem{Label: "x"})
	}
	ms := &window.MenuState{M: m}
	ms.Fix()
	for range 40 {
		ms.Move(+1)
	}
	scr, _ := window.MenuScreen(ms, 80, 20)
	if scr.Rows > 20 || ms.Top == 0 {
		t.Fatalf("rows %d top %d", scr.Rows, ms.Top)
	}
}
