package window

import (
	"strings"
	"testing"
)

func sessionMenu() *menuState {
	m := &Menu{Title: "Sessions", Filter: true, Items: []MenuItem{
		{Mark: "★", Label: "api-work", Detail: "claude working"},
		{Mark: "◆", Label: "  A2 · ui-builder", Disabled: true},
		{Mark: "●", Label: "notes", Detail: "nvim"},
		{Mark: "+", Label: "new session"},
	}}
	ms := &menuState{m: m}
	ms.fix()
	return ms
}

func TestMenuSkipsDisabledRows(t *testing.T) {
	ms := sessionMenu()
	ms.move(+1)
	if ms.sel != 2 {
		t.Fatalf("down from api-work landed on %d, want notes (2)", ms.sel)
	}
	ms.move(-1)
	if ms.sel != 0 {
		t.Fatalf("up landed on %d", ms.sel)
	}
}

func TestMenuFilter(t *testing.T) {
	ms := sessionMenu()
	ms.filter = "not"
	ms.fix()
	if ms.sel != 2 || len(ms.visible()) != 1 {
		t.Fatalf("filter: sel %d visible %v", ms.sel, ms.visible())
	}
}

func TestMenuScreen(t *testing.T) {
	ms := sessionMenu()
	scr, y0 := menuScreen(ms, 100, 30)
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
	m := &Menu{Title: "many"}
	for range 50 {
		m.Items = append(m.Items, MenuItem{Label: "x"})
	}
	ms := &menuState{m: m}
	ms.fix()
	for range 40 {
		ms.move(+1)
	}
	scr, _ := menuScreen(ms, 80, 20)
	if scr.Rows > 20 || ms.top == 0 {
		t.Fatalf("rows %d top %d", scr.Rows, ms.top)
	}
}
