package pane_test

import (
	"github.com/gecarval/GoaTTY/internal/pane"
	"strings"
	"testing"
)

func TestScreenReadableAfterExit(t *testing.T) {
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh", "-c", "echo last-words; exit 4"}, Cols: 40, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	<-p.Done()
	if !strings.Contains(p.String(), "last-words") || p.ExitCode() != 4 {
		t.Fatalf("after exit: %q code %d", p.String(), p.ExitCode())
	}
}
