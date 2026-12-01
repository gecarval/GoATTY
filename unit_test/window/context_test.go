package window_test

import (
	"strings"
	"testing"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/window"
)

func TestBindingLabel(t *testing.T) {
	for in, want := range map[string]string{
		"ctrl+shift+c": "Ctrl+Shift+C", "ctrl+shift+=": "Ctrl+Shift+=",
		"ctrl+shift+page_up": "Ctrl+Shift+PageUp", "ctrl+shift+f1": "Ctrl+Shift+F1",
	} {
		b, err := config.Default().Binding(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := window.BindingLabel(b); got != want {
			t.Errorf("%s: got %q, want %q", in, got, want)
		}
	}
	if window.BindingLabel(config.Binding{}) != "" {
		t.Error("a binding that is off should have no label")
	}
}

func TestContextItems(t *testing.T) {
	keys := config.Default().Bindings()
	items := window.ContextItems(false, false, keys)
	if items[0].Key != "copy" || !items[0].Disabled || items[1].Key != "paste" || items[1].Disabled {
		t.Fatalf("copy should be disabled without a selection, paste enabled: %+v", items[:2])
	}
	if items[1].Detail != "Ctrl+Shift+V" {
		t.Fatalf("paste shortcut %q", items[1].Detail)
	}
	for _, it := range items {
		if it.Key == "session_picker" {
			t.Fatal("session rows need a server")
		}
	}
	items = window.ContextItems(true, true, keys)
	if items[0].Disabled {
		t.Fatal("copy should be enabled with a selection")
	}
	found := false
	for _, it := range items {
		found = found || it.Key == "session_picker"
	}
	if !found {
		t.Fatal("no session row with a server")
	}
}

func TestContextScreen(t *testing.T) {
	items := window.ContextItems(true, true, config.Default().Bindings())
	scr := window.ContextScreen(items, 1)
	row := func(y int) string {
		var b strings.Builder
		for _, c := range scr.Row(y) {
			b.WriteString(c.Text)
		}
		return b.String()
	}
	if scr.Rows != len(items)+2 || !strings.HasPrefix(row(0), "╭") {
		t.Fatalf("box %dx%d, top %q", scr.Cols, scr.Rows, row(0))
	}
	if !strings.Contains(row(1), "Copy") || !strings.Contains(row(2), "Paste") || !strings.Contains(row(2), "Ctrl+Shift+V") {
		t.Fatalf("rows %q / %q", row(1), row(2))
	}
	if !strings.HasPrefix(row(3), "├") {
		t.Fatalf("separator %q", row(3))
	}
	if scr.At(2, 2).BG == scr.At(2, 1).BG {
		t.Fatal("the chosen row isn't filled")
	}
}
