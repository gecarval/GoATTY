package pane_test

import (
	"strings"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/ui"
)

func TestProgramShowsPageAndQuits(t *testing.T) {
	p := pane.NewProgram(ui.NewSimplePage("This app is under construction"), 60, 10, nil)
	defer p.Close()
	waitFor(t, "the page", func() bool { return strings.Contains(p.String(), "under construction") })

	if err := p.Key(input.Key{Code: 'c', Mod: uv.ModCtrl}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("ctrl+c did not quit; screen:\n%s", p.String())
	}
}
