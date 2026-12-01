package window_test

import (
	"strings"

	"gioui.org/app"
	"gioui.org/op"
	"sync/atomic"
	"testing"
	"time"

	"gioui.org/io/key"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/window"
)

func TestKeyFor(t *testing.T) {
	cases := []struct {
		name string
		e    key.Event
		want input.Key
		ok   bool
	}{
		{"plain letter is text", key.Event{Name: "A"}, input.Key{}, false},
		{"shift letter is text", key.Event{Name: "A", Modifiers: key.ModShift}, input.Key{}, false},
		{"ctrl+a", key.Event{Name: "A", Modifiers: key.ModCtrl}, input.Key{Code: 'a', Mod: uv.ModCtrl}, true},
		{"ctrl+c", key.Event{Name: "C", Modifiers: key.ModCtrl}, input.Key{Code: 'c', Mod: uv.ModCtrl}, true},
		{"alt+.", key.Event{Name: ".", Modifiers: key.ModAlt}, input.Key{Code: '.', Mod: uv.ModAlt}, true},
		{"tab", key.Event{Name: key.NameTab}, input.Key{Code: uv.KeyTab}, true},
		{"enter", key.Event{Name: key.NameReturn}, input.Key{Code: uv.KeyEnter}, true},
		{"up", key.Event{Name: key.NameUpArrow}, input.Key{Code: uv.KeyUp}, true},
		{"insert", key.Event{Name: key.NameInsert}, input.Key{Code: uv.KeyInsert}, true},
		{"shift+insert", key.Event{Name: key.NameInsert, Modifiers: key.ModShift}, input.Key{Code: uv.KeyInsert, Mod: uv.ModShift}, true},
		{"delete", key.Event{Name: key.NameDeleteForward}, input.Key{Code: uv.KeyDelete}, true},
		{"page down", key.Event{Name: key.NamePageDown}, input.Key{Code: uv.KeyPgDown}, true},
		{"space is text", key.Event{Name: key.NameSpace}, input.Key{}, false},
		{"ctrl+space", key.Event{Name: key.NameSpace, Modifiers: key.ModCtrl}, input.Key{Code: uv.KeySpace, Mod: uv.ModCtrl}, true},
		{"shift alone", key.Event{Name: key.NameShift, Modifiers: key.ModShift}, input.Key{}, false},
	}
	for _, c := range cases {
		got, ok := window.KeyFor(c.e)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v, want %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestShortcutOf(t *testing.T) {
	cfg := config.Default()
	b := cfg.Bindings()
	cs := key.ModCtrl | key.ModShift
	for name, e := range map[string]key.Event{
		"copy":           {Name: "C", Modifiers: cs},
		"paste":          {Name: "V", Modifiers: cs},
		"font_bigger":    {Name: "+", Modifiers: cs},
		"font_smaller":   {Name: "_", Modifiers: cs},
		"next_pane":      {Name: "}", Modifiers: cs},
		"scroll_page_up": {Name: key.NamePageUp, Modifiers: cs},
		"help":           {Name: key.NameF1, Modifiers: cs},
	} {
		if got := window.ShortcutOf(e); got != b[name] {
			t.Errorf("%s: %+v, want %+v", name, got, b[name])
		}
	}
	ins := config.Binding{Key: "insert", Mods: config.Shift}
	if got := window.ShortcutOf(key.Event{Name: key.NameInsert, Modifiers: key.ModShift}); got != ins {
		t.Errorf("shift+insert: %+v, want %+v", got, ins)
	}
	if got := window.ShortcutOf(key.Event{Name: "V", Modifiers: key.ModCtrl}); got == b["paste"] {
		t.Error("ctrl+v matched paste: it belongs to the program")
	}
}

func screenWith(lines ...string) *grid.Screen {
	cols := 0
	for _, l := range lines {
		cols = max(cols, len(l))
	}
	s := grid.NewScreen(cols, len(lines))
	for y, l := range lines {
		for x, r := range l {
			s.Set(x, y, grid.Cell{Text: string(r)})
		}
	}
	return s
}

func TestWordAndLineSelection(t *testing.T) {
	s := screenWith("ls /usr/bin x", "abcdefghijkl", "mn          ")
	s.Wrapped[1] = true
	sel := window.Selection{Active: true, Mode: window.SelWord, Anchor: input.Pos{Line: 0, Col: 6}, Head: input.Pos{Line: 0, Col: 6}}
	r := sel.RangeOn(s)
	if r.A.Col != 3 || r.B.Col != 10 {
		t.Fatalf("word = %d..%d, want 3..10 (/usr/bin)", r.A.Col, r.B.Col)
	}
	sel = window.Selection{Active: true, Mode: window.SelLine, Anchor: input.Pos{Line: 2, Col: 1}, Head: input.Pos{Line: 2, Col: 1}}
	r = sel.RangeOn(s)
	if r.A != (input.Pos{Line: 1, Col: 0}) || r.B.Line != 2 {
		t.Fatalf("wrapped line = %+v..%+v, want rows 1-2", r.A, r.B)
	}
}

func TestThrottle(t *testing.T) {
	var n atomic.Int32
	th := window.NewThrottle(50*time.Millisecond, func() { n.Add(1) })
	for range 100 {
		th.Kick()
	}
	time.Sleep(120 * time.Millisecond)
	if got := n.Load(); got != 2 {
		t.Fatalf("ran %d times, want 2 (one now, one after the burst)", got)
	}
}

func TestReopenLimit(t *testing.T) {
	var r window.ReopenLimit
	now := time.Now()
	for i := range 5 {
		if !r.Allow(now.Add(time.Duration(i) * time.Second)) {
			t.Fatalf("reopen %d refused", i+1)
		}
	}
	if r.Allow(now.Add(10 * time.Second)) {
		t.Fatal("a sixth reopen within a minute was allowed")
	}
	if !r.Allow(now.Add(2 * time.Minute)) {
		t.Fatal("a reopen a minute later was refused")
	}
}

// TestPresentSurvivesDeviceLost: Gio panics when Vulkan loses the device
// (window.log showed "vulkan: vkQueueSubmit: error -4"); present turns that
// into an error the window recovers from.
func TestPresentSurvivesDeviceLost(t *testing.T) {
	e := app.FrameEvent{Frame: func(*op.Ops) { panic("vulkan: vkQueueSubmit: error -4") }}
	var ops op.Ops
	err := window.Present(e, &ops)
	if err == nil || !strings.Contains(err.Error(), "error -4") {
		t.Fatalf("err = %v", err)
	}
	ok := app.FrameEvent{Frame: func(*op.Ops) {}}
	if err := window.Present(ok, &ops); err != nil {
		t.Fatal(err)
	}
}
