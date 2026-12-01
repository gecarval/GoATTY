package window_test

import (
	"github.com/gecarval/GoATTY/internal/window"
	"strings"
	"testing"
)

func TestWrap(t *testing.T) {
	got := window.Wrap("Make it an orchestrator? It may not know how to delegate.", 20)
	for _, l := range got {
		if len([]rune(l)) > 20 {
			t.Fatalf("line too long: %q", l)
		}
	}
	if strings.Join(got, " ") != "Make it an orchestrator? It may not know how to delegate." {
		t.Fatalf("words lost: %q", got)
	}
}

func TestDialogLayout(t *testing.T) {
	q := &window.DialogState{Title: "Orchestrator", Question: "Make D1 an orchestrator?", Sel: 1}
	scr, yesX, noX, by := window.DialogScreen(q, 80)
	row := func(y int) string {
		var b strings.Builder
		for _, c := range scr.Row(y) {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	if !strings.HasPrefix(row(0), "╭─┐Orchestrator┌") || !strings.HasSuffix(row(0), "╮") {
		t.Fatalf("top %q", row(0))
	}
	if !strings.Contains(row(by), "Yes") || !strings.Contains(row(by), "No") || yesX >= noX {
		t.Fatalf("buttons %q", row(by))
	}
	// No is chosen by default: drawn filled with the accent colour.
	if scr.At(noX+2, by).BG == scr.At(yesX+2, by).BG {
		t.Fatal("the chosen button looks like the other")
	}
}

func TestCellDrawn(t *testing.T) {
	for _, r := range "─│╭╯┏━║═▐▛█▜▌░⣿" {
		if !window.CellDrawn(r) {
			t.Errorf("%q should be drawn as a shape", r)
		}
	}
	for _, r := range "aé名╱" {
		if window.CellDrawn(r) {
			t.Errorf("%q should come from the font", r)
		}
	}
}
