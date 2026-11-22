package server

import (
	"strings"
	"testing"
	"time"

	"github.com/gecarval/GoaTTY/internal/pane"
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

func screenRows(l *layout) []string {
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
		l := newLayout(main, tc.cols, tc.rows)
		l.split = tc.split
		l.addHelper(&helper{pane: help, command: "sudo true", reason: "test"})
		time.Sleep(300 * time.Millisecond)
		rows := screenRows(l)
		t.Logf("%s %dx%d:\n%s", tc.split, tc.cols, tc.rows, strings.Join(rows, "\n"))
		rs := l.regions()
		if got := rs[1].x0 > 0; got != tc.right {
			t.Fatalf("%s: helper beside = %v", tc.split, got)
		}
		joined := strings.Join(rows, "\n")
		if !strings.Contains(joined, "MAIN") || !strings.Contains(joined, "HELP") || !strings.Contains(joined, "helper · sudo true · test") {
			t.Fatalf("%s: missing parts", tc.split)
		}
		if !tc.right && rows[rs[0].h] != "" {
			t.Fatalf("no blank margin under the terminal: %q", rows[rs[0].h])
		}
		// The cursor sits in the focused helper.
		s := l.Screen(0)
		if s.Cursor.X < rs[1].x0 || s.Cursor.Y < rs[1].y0 {
			t.Fatalf("%s: cursor %+v outside the helper %+v", tc.split, s.Cursor, rs[1])
		}
	}
}

func TestTwoHelpersStack(t *testing.T) {
	for _, split := range []string{"down", "right"} {
		main := shellPane(t, "MAIN")
		l := newLayout(main, 120, 40)
		l.split = split
		l.addHelper(&helper{pane: shellPane(t, "ONE"), command: "one"})
		l.addHelper(&helper{pane: shellPane(t, "TWO"), command: "two"})
		time.Sleep(300 * time.Millisecond)
		joined := strings.Join(screenRows(l), "\n")
		for _, want := range []string{"MAIN", "ONE", "TWO", "helper · one", "helper · two"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("%s: %q missing:\n%s", split, want, joined)
			}
		}
	}
}
