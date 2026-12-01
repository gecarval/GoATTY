package cli_test

import (
	"github.com/gecarval/GoATTY/internal/cli"
	"sync/atomic"
	"testing"
	"time"
)

// A specialist's title used to ask the server for the session list on
// every frame, on the window's loop: a slow server froze the window.
// nameCache must answer at once and look names up in the background.

func TestNameCacheNeverBlocks(t *testing.T) {
	var n cli.NameCache
	release := make(chan struct{})
	var lookups atomic.Int32
	changed := make(chan struct{}, 4)
	lookup := func(string) (string, bool) {
		lookups.Add(1)
		<-release // a server that doesn't answer yet
		return "orch", true
	}
	start := time.Now()
	for range 100 { // a hundred frames while the server is stuck
		if got := n.Get("s-1", lookup, func() { changed <- struct{}{} }); got != "" {
			t.Fatalf("name before the lookup ended: %q", got)
		}
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Fatalf("get waited on the lookup: %v", d)
	}
	if got := lookups.Load(); got > 1 {
		t.Fatalf("lookups while one was running = %d, want at most 1", got)
	}

	close(release)
	select {
	case <-changed:
	case <-time.After(2 * time.Second):
		t.Fatal("no redraw asked after the name arrived")
	}
	if got := n.Get("s-1", lookup, func() {}); got != "orch" {
		t.Fatalf("cached name = %q, want orch", got)
	}
}

func TestNameCacheTable(t *testing.T) {
	tests := []struct {
		name    string
		found   bool
		want    string
		redraws int
	}{
		{"known session", true, "orch", 1},
		{"unknown session", false, "", 0},
		{"empty name", true, "", 0}, // nothing changed: no redraw
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var n cli.NameCache
			done := make(chan struct{})
			var redraws atomic.Int32
			lookup := func(string) (string, bool) {
				defer close(done)
				return tt.want, tt.found
			}
			n.Get("id", lookup, func() { redraws.Add(1) })
			<-done
			// The lookup's goroutine stores the result after returning.
			deadline := time.Now().Add(2 * time.Second)
			for {
				n.Mu.Lock()
				busy := n.Asking["id"]
				n.Mu.Unlock()
				if !busy || time.Now().After(deadline) {
					break
				}
				time.Sleep(time.Millisecond)
			}
			if got := n.Get("id", func(string) (string, bool) { return tt.want, tt.found }, func() {}); got != tt.want {
				t.Fatalf("get = %q, want %q", got, tt.want)
			}
			for int(redraws.Load()) < tt.redraws && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond) // changed runs just after the store
			}
			if got := int(redraws.Load()); got != tt.redraws {
				t.Fatalf("redraws = %d, want %d", got, tt.redraws)
			}
		})
	}
}
