package grid_test

import (
	"encoding/json"
	"github.com/gecarval/GoaTTY/internal/grid"
	"reflect"
	"testing"
)

func TestColorKinds(t *testing.T) {
	if !grid.Default.IsDefault() {
		t.Fatal("Default is not default")
	}
	if i, ok := grid.Indexed(9).Index(); !ok || i != 9 {
		t.Fatalf("Indexed(9).Index() = %d, %v", i, ok)
	}
	if r, g, b, ok := grid.RGB(1, 2, 3).RGB(); !ok || r != 1 || g != 2 || b != 3 {
		t.Fatalf("RGB = %d %d %d %v", r, g, b, ok)
	}
	if _, ok := grid.RGB(0, 0, 0).Index(); ok {
		t.Fatal("black RGB reads as indexed")
	}
	if grid.RGB(0, 0, 0).IsDefault() {
		t.Fatal("black RGB reads as default")
	}
}

func TestDiffFullThenSmall(t *testing.T) {
	a := grid.NewScreen(10, 3)
	f, changed := grid.Diff(nil, a)
	if !changed || !f.Full || f.CellCount() != 30 {
		t.Fatalf("first frame: full=%v cells=%d", f.Full, f.CellCount())
	}

	b := a.Clone()
	b.Set(4, 1, grid.Cell{Text: "x"})
	b.Cursor.X = 5
	f, changed = grid.Diff(a, b)
	if !changed || f.Full || f.CellCount() != 1 {
		t.Fatalf("one-cell change: full=%v cells=%d", f.Full, f.CellCount())
	}

	if _, changed := grid.Diff(b, b.Clone()); changed {
		t.Fatal("identical screens reported a change")
	}
}

func TestDiffMergesCloseCells(t *testing.T) {
	a := grid.NewScreen(20, 1)
	b := a.Clone()
	b.Set(1, 0, grid.Cell{Text: "a"})
	b.Set(3, 0, grid.Cell{Text: "b"}) // gap of one: same span
	b.Set(15, 0, grid.Cell{Text: "c"})
	f, _ := grid.Diff(a, b)
	if len(f.Spans) != 2 {
		t.Fatalf("spans = %d, want 2: %+v", len(f.Spans), f.Spans)
	}
}

func TestApplyRoundTripThroughJSON(t *testing.T) {
	a := grid.NewScreen(8, 2)
	b := a.Clone()
	b.Set(0, 0, grid.Cell{Text: "名", Wide: true, FG: grid.Indexed(1), Attr: grid.Bold})
	b.Set(1, 0, grid.Cell{Cont: true})
	b.Set(7, 1, grid.Cell{Text: "z", BG: grid.RGB(10, 20, 30)})
	b.Wrapped[0] = true
	b.Title = "hi"
	b.Cursor = grid.Cursor{X: 3, Y: 1, Visible: true, Shape: grid.CursorBar}

	client := grid.NewScreen(1, 1)
	for _, step := range []struct{ old, cur *grid.Screen }{{nil, a}, {a, b}} {
		f, _ := grid.Diff(step.old, step.cur)
		data, err := json.Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		var back grid.Frame
		if err := json.Unmarshal(data, &back); err != nil {
			t.Fatal(err)
		}
		client.Apply(back)
	}
	if !reflect.DeepEqual(client, b) {
		t.Fatalf("client screen differs:\n got %+v\nwant %+v", client, b)
	}
}

func TestResizeGivesFullFrame(t *testing.T) {
	f, _ := grid.Diff(grid.NewScreen(4, 4), grid.NewScreen(5, 4))
	if !f.Full {
		t.Fatal("resize did not give a full frame")
	}
}
