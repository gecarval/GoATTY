package server_test

import (
	"strings"
	"testing"
	"time"

	"github.com/gecarval/GoATTY/internal/pane"
	"github.com/gecarval/GoATTY/internal/server"
)

func shellPane(t *testing.T, text string) *pane.Pane {
	t.Helper()
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh", "-c", "printf '" + text + "'; sleep 30"}, Cols: 10, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	return p
}

func screenRows(l *server.Layout) []string {
	s := l.Screen(0)
	var out []string
	for y := range s.Rows {
		var b strings.Builder
		for _, c := range s.Row(y) {
			if c.Text == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Text)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

func TestHelperLayouts(t *testing.T) {
	for _, tc := range []struct {
		split      string
		cols, rows int
		right      bool
	}{{"down", 60, 20, false}, {"right", 120, 20, true}, {"auto", 150, 30, true}, {"auto", 80, 30, false}} {
		main, help := shellPane(t, "MAIN"), shellPane(t, "HELP")
		l := server.NewLayout(main, tc.cols, tc.rows)
		l.Split = tc.split
		l.AddHelper(&server.Helper{Pane: help, Command: "sudo true", Reason: "test"})
		time.Sleep(300 * time.Millisecond)
		rows := screenRows(l)
		t.Logf("%s %dx%d:\n%s", tc.split, tc.cols, tc.rows, strings.Join(rows, "\n"))
		rs := l.Regions()
		if got := rs[1].X0 > 0; got != tc.right {
			t.Fatalf("%s: helper beside = %v", tc.split, got)
		}
		joined := strings.Join(rows, "\n")
		if !strings.Contains(joined, "MAIN") || !strings.Contains(joined, "HELP") || !strings.Contains(joined, "sudo true · test") {
			t.Fatalf("%s: missing parts", tc.split)
		}
		if !tc.right && rows[rs[0].H] != "" {
			t.Fatalf("no blank margin under the terminal: %q", rows[rs[0].H])
		}
		// The cursor sits in the focused helper.
		s := l.Screen(0)
		if s.Cursor.X < rs[1].X0 || s.Cursor.Y < rs[1].Y0 {
			t.Fatalf("%s: cursor %+v outside the helper %+v", tc.split, s.Cursor, rs[1])
		}
	}
}

func TestTwoHelpersStack(t *testing.T) {
	for _, split := range []string{"down", "right"} {
		main := shellPane(t, "MAIN")
		l := server.NewLayout(main, 120, 40)
		l.Split = split
		l.AddHelper(&server.Helper{Pane: shellPane(t, "ONE"), Command: "one"})
		l.AddHelper(&server.Helper{Pane: shellPane(t, "TWO"), Command: "two"})
		time.Sleep(300 * time.Millisecond)
		joined := strings.Join(screenRows(l), "\n")
		for _, want := range []string{"MAIN", "ONE", "TWO", "one", "two"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("%s: %q missing:\n%s", split, want, joined)
			}
		}
	}
}
