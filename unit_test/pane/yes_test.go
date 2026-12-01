package pane_test

import (
	"github.com/gecarval/GoaTTY/internal/pane"
	"testing"
	"time"
)

// TestYesKeepsScreenResponsive is task 1.5's check without a window: while
// `yes` floods the PTY, reading the screen for a frame stays fast.
func TestYesKeepsScreenResponsive(t *testing.T) {
	p, err := pane.New(pane.Options{Command: []string{"yes"}, Cols: 120, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	time.Sleep(200 * time.Millisecond)
	worst := time.Duration(0)
	for range 60 {
		start := time.Now()
		_ = p.Screen(0)
		worst = max(worst, time.Since(start))
		time.Sleep(16 * time.Millisecond)
	}
	if worst > 100*time.Millisecond {
		t.Fatalf("a frame's screen read took %v under yes", worst)
	}
	t.Logf("worst screen read under yes: %v", worst)
}
