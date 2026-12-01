package emu_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

func TestCellsFromPrintf(t *testing.T) {
	v := emu.New(20, 4, 100)
	defer v.Close()
	// What `printf '\e[1;31mred\e[0m 名\n'` prints, with the PTY's \r.
	v.Write([]byte("\x1b[1;31mred\x1b[0m 名\r\n$ "))
	s := v.Screen(0)

	r := s.At(0, 0)
	if r.Text != "r" || r.Attr&grid.Bold == 0 {
		t.Fatalf("cell 0,0 = %+v, want bold r", r)
	}
	if i, ok := r.FG.Index(); !ok || i != 1 {
		t.Fatalf("cell 0,0 fg = %v, want palette 1", r.FG)
	}
	if c := s.At(3, 0); c.Text != "" || !c.FG.IsDefault() {
		t.Fatalf("cell 3,0 = %+v, want a plain blank", c)
	}
	if w := s.At(4, 0); w.Text != "名" || !w.Wide || !s.At(5, 0).Cont {
		t.Fatalf("wide char: %+v %+v", w, s.At(5, 0))
	}
	if s.Cursor.X != 2 || s.Cursor.Y != 1 || !s.Cursor.Visible {
		t.Fatalf("cursor = %+v, want 2,1 visible", s.Cursor)
	}
}

func TestRepliesGoBack(t *testing.T) {
	v := emu.New(10, 5, 0)
	v.Write([]byte("ab\x1b[6n")) // ask for the cursor position
	got := make(chan string, 1)
	go func() {
		buf := make([]byte, 64)
		n, _ := v.Responses().Read(buf)
		got <- string(buf[:n])
	}()
	select {
	case s := <-got:
		if s != "\x1b[1;3R" {
			t.Fatalf("reply = %q, want ESC[1;3R", s)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reply")
	}
	v.Close()
}

func TestScrollbackAndText(t *testing.T) {
	v := emu.New(10, 3, 100)
	defer v.Close()
	for _, l := range []string{"one", "two", "three", "four", "five"} {
		v.Write([]byte(l + "\r\n"))
	}
	if h := v.HistoryLen(); h != 3 {
		t.Fatalf("history = %d, want 3", h)
	}
	s := v.Screen(2)
	if s.At(0, 0).Text != "t" || s.At(1, 0).Text != "w" { // "two"
		t.Fatalf("scrolled row 0 = %q", rowText(s, 0))
	}
	if got := v.Text(input.Pos{Line: 0}, input.Pos{Line: 1, Col: 9}); got != "one\ntwo" {
		t.Fatalf("Text = %q", got)
	}
}

func TestTextJoinsSoftWraps(t *testing.T) {
	v := emu.New(10, 4, 100)
	defer v.Close()
	v.Write([]byte("echo abcdefghijkl  \r\nok"))
	h := v.HistoryLen()
	got := v.Text(input.Pos{Line: h}, input.Pos{Line: h + 2, Col: 9})
	if got != "echo abcdefghijkl\nok" {
		t.Fatalf("Text = %q", got)
	}
}

func TestPaste(t *testing.T) {
	v := emu.New(10, 2, 0)
	defer v.Close()
	if got := v.Paste("a\x1b[201~b\n"); bytes.Contains(got, []byte{0x1b}) {
		t.Fatalf("escape survived: %q", got)
	}
	v.Write([]byte("\x1b[?2004h"))
	got := string(v.Paste("x\x1b[201~; echo injected\n"))
	if !strings.HasPrefix(got, "\x1b[200~") || !strings.HasSuffix(got, "\x1b[201~") ||
		strings.Count(got, "\x1b") != 2 {
		t.Fatalf("bracketed paste = %q", got)
	}
}

func TestEncodeKey(t *testing.T) {
	v := emu.New(10, 2, 0)
	defer v.Close()
	cases := []struct {
		name string
		k    input.Key
		want string
	}{
		{"enter", input.Key{Code: uv.KeyEnter}, "\r"},
		{"tab", input.Key{Code: uv.KeyTab}, "\t"},
		{"shift+tab", input.Key{Code: uv.KeyTab, Mod: uv.ModShift}, "\x1b[Z"},
		{"ctrl+a", input.Key{Code: 'a', Mod: uv.ModCtrl}, "\x01"},
		{"ctrl+c", input.Key{Code: 'c', Mod: uv.ModCtrl}, "\x03"},
		{"ctrl+v", input.Key{Code: 'v', Mod: uv.ModCtrl}, "\x16"},
		{"alt+b", input.Key{Code: 'b', Mod: uv.ModAlt}, "\x1bb"},
		{"text", input.Key{Code: 'é', Text: "é"}, "é"},
		{"up", input.Key{Code: uv.KeyUp}, "\x1b[A"},
		{"ctrl+left", input.Key{Code: uv.KeyLeft, Mod: uv.ModCtrl}, "\x1b[1;5D"},
		{"delete", input.Key{Code: uv.KeyDelete}, "\x1b[3~"},
		{"insert", input.Key{Code: uv.KeyInsert}, "\x1b[2~"},
		{"shift+insert", input.Key{Code: uv.KeyInsert, Mod: uv.ModShift}, "\x1b[2;2~"},
		{"f1", input.Key{Code: uv.KeyF1}, "\x1bOP"},
		{"f5", input.Key{Code: uv.KeyF5}, "\x1b[15~"},
		{"backspace", input.Key{Code: uv.KeyBackspace}, "\x7f"},
		{"home", input.Key{Code: uv.KeyHome}, "\x1b[H"},
	}
	for _, c := range cases {
		if got := v.EncodeKey(c.k); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	v.Write([]byte("\x1b[?1h")) // application cursor keys (vim, less)
	if got := v.EncodeKey(input.Key{Code: uv.KeyUp}); got != "\x1bOA" {
		t.Errorf("app-mode up: %q", got)
	}
	v.Write([]byte("\x1b[>1u")) // kitty keyboard protocol, disambiguate
	if got := v.EncodeKey(input.Key{Code: uv.KeyEscape}); got != "\x1b[27u" {
		t.Errorf("kitty escape: %q", got)
	}
}

func TestMouse(t *testing.T) {
	v := emu.New(10, 5, 0)
	defer v.Close()
	m := input.Mouse{Kind: input.MousePress, X: 2, Y: 3, Button: input.ButtonLeft}
	if got := v.EncodeMouse(m); got != "" {
		t.Fatalf("mouse without mouse mode: %q", got)
	}
	v.Write([]byte("\x1b[?1000h\x1b[?1006h"))
	if !v.Modes().Mouse {
		t.Fatal("mouse mode not reported")
	}
	if got := v.EncodeMouse(m); got != "\x1b[<0;3;4M" {
		t.Fatalf("SGR press = %q", got)
	}
}

func rowText(s *grid.Screen, y int) string {
	var b strings.Builder
	for _, c := range s.Row(y) {
		b.WriteString(c.Text)
	}
	return b.String()
}

func TestLinesKeepColours(t *testing.T) {
	v := emu.New(20, 3, 100)
	defer v.Close()
	v.Write([]byte("\x1b[1;31mred\x1b[0m plain\r\n"))
	plain, styled, _ := v.Lines()
	if plain[0] != "red plain" {
		t.Fatalf("plain %q", plain[0])
	}
	w := emu.New(20, 3, 100)
	defer w.Close()
	w.Write([]byte(styled[0]))
	c := w.Screen(0).At(0, 0)
	if c.Text != "r" || c.Attr&grid.Bold == 0 {
		t.Fatalf("replayed cell %+v from %q", c, styled[0])
	}
	if i, ok := c.FG.Index(); !ok || i != 1 {
		t.Fatalf("colour lost: %+v", c)
	}
}
