package server_test

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoATTY/internal/client"
	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/protocol"
	"github.com/gecarval/GoATTY/internal/server"
)

// startServer runs a server on a temporary socket for one test.
func startServer(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sock := filepath.Join(dir, "goatty.sock")
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	t.Setenv("PS1", "$ ")
	ctx, cancel := context.WithCancel(context.Background())
	srv := server.New(server.Options{
		Config: cfg, Socket: sock, StateDir: filepath.Join(dir, "state"),
		Logger: log.New(io.Discard, "", 0),
	})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(sock); err == nil {
			return sock
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("server did not start")
	return ""
}

func dial(t *testing.T, sock string) *protocol.Client {
	t.Helper()
	c, err := protocol.Dial(sock, "window")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second) // generous: make check runs every package at once under -race
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func screenText(s *grid.Screen) string {
	var b strings.Builder
	for y := range s.Rows {
		for _, c := range s.Row(y) {
			if c.Text == "" {
				b.WriteByte(' ')
			} else {
				b.WriteString(c.Text)
			}
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func typeLine(r *client.Remote, s string) {
	for _, ch := range s {
		r.Key(input.Key{Code: ch, Text: string(ch)})
	}
	r.Key(input.Key{Code: uv.KeyEnter})
}

func TestSocketIsPrivate(t *testing.T) {
	sock := startServer(t)
	fi, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestAttachTypeDetachReattach(t *testing.T) {
	sock := startServer(t)
	c1 := dial(t, sock)
	var info protocol.SessionInfo
	if err := c1.Call(protocol.TypeCreateSession, protocol.CreateSession{}, &info); err != nil {
		t.Fatal(err)
	}
	if info.Name != "A1" || info.Letter != "A" {
		t.Fatalf("first session %+v, want A1", info)
	}

	r1, err := client.Attach(c1, "A1", "", 40, 10)
	if err != nil {
		t.Fatal(err)
	}
	typeLine(r1, "echo $$ > pid; echo hi-$GOATTY_SESSION_NAME")
	waitFor(t, "the echo", func() bool { return strings.Contains(screenText(r1.Screen()), "hi-A1") })
	if s := r1.Screen(); s.Cols != 40 || s.Rows != 10 {
		t.Fatalf("grid %dx%d, want 40x10", s.Cols, s.Rows)
	}

	// Close the window (detach); the session keeps running.
	r1.Close()
	c1.Close()

	c2 := dial(t, sock)
	var list protocol.Sessions
	if err := c2.Call(protocol.TypeListSessions, nil, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].Clients != 0 {
		t.Fatalf("after detach: %+v", list.Sessions)
	}
	r2, err := client.Attach(c2, "A1", "", 40, 10)
	if err != nil {
		t.Fatal(err)
	}
	// The screen comes back as it was.
	waitFor(t, "the restored screen", func() bool { return strings.Contains(screenText(r2.Screen()), "hi-A1") })
	typeLine(r2, "echo again-$$")
	waitFor(t, "same shell", func() bool { return strings.Contains(screenText(r2.Screen()), "again-") })
}

func TestSecondSessionAndKill(t *testing.T) {
	sock := startServer(t)
	c := dial(t, sock)
	var a, b protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{}, &a)
	if err := c.Call(protocol.TypeCreateSession, protocol.CreateSession{}, &b); err != nil {
		t.Fatal(err)
	}
	if b.Name != "B1" {
		t.Fatalf("second session %s, want B1", b.Name)
	}
	if err := c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "B1"}, nil); err == nil {
		t.Fatal("a duplicate name was accepted")
	}
	if err := c.Call(protocol.TypeKillSession, protocol.KillSession{Session: "A1"}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "A1 gone", func() bool {
		var l protocol.Sessions
		c.Call(protocol.TypeListSessions, nil, &l)
		return len(l.Sessions) == 1 && l.Sessions[0].Name == "B1"
	})
}

func TestSmallestWindowWins(t *testing.T) {
	sock := startServer(t)
	big := dial(t, sock)
	big.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "shared"}, nil)
	rb, err := client.Attach(big, "shared", "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "100x30", func() bool { s := rb.Screen(); return s.Cols == 100 && s.Rows == 30 })

	small := dial(t, sock)
	rs, err := client.Attach(small, "shared", "", 60, 20)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both at 60x20", func() bool {
		a, b := rb.Screen(), rs.Screen()
		return a.Cols == 60 && a.Rows == 20 && b.Cols == 60 && b.Rows == 20
	})
	waitFor(t, "two windows counted", func() bool { return rb.Info().Clients == 2 })

	// Typing in either window reaches the same shell.
	typeLine(rs, "echo from-small")
	waitFor(t, "mirror", func() bool { return strings.Contains(screenText(rb.Screen()), "from-small") })

	// Font size belongs to the session.
	rs.SetFontSize(15)
	waitFor(t, "shared font", func() bool { return rb.FontSize() == 15 })

	rs.Close()
	small.Close()
	waitFor(t, "grow back to 100x30", func() bool { s := rb.Screen(); return s.Cols == 100 && s.Rows == 30 })
}

func TestTypingSendsFewCells(t *testing.T) {
	sock := startServer(t)
	c := dial(t, sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{}, nil)

	var maxCells, last int
	frames := 0
	raw := make(chan protocol.Frame, 64)
	r, err := client.Attach(c, "A1", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
	time.Sleep(100 * time.Millisecond)
	// Watch frames from here on.
	c.OnEvent(func(m protocol.Msg) {
		if m.Type == protocol.TypeFrame {
			var f protocol.Frame
			m.Decode(&f)
			raw <- f
		}
	})
	r.Key(input.Key{Code: 'x', Text: "x"})
	timeout := time.After(time.Second)
loop:
	for {
		select {
		case f := <-raw:
			frames++
			last = f.CellCount()
			maxCells = max(maxCells, last)
		case <-timeout:
			break loop
		}
	}
	if frames == 0 || maxCells > 4 {
		t.Fatalf("typing one character sent %d frames, the biggest with %d cells", frames, maxCells)
	}
}

// ctrlD ends a program reading from the terminal.
var ctrlD = input.Key{Code: 'd', Mod: uv.ModCtrl}

// TestShutdownLeavesNoOrphans is task R.2: stopping the server hangs up
// every terminal, background jobs included.
func TestShutdownLeavesNoOrphans(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "s.sock")
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	t.Setenv("PS1", "$ ")
	ctx, cancel := context.WithCancel(context.Background())
	srv := server.New(server.Options{Config: cfg, Socket: sock, StateDir: filepath.Join(dir, "state"),
		ConfigDir: filepath.Join(dir, "cfg"), Logger: log.New(io.Discard, "", 0)})
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	waitFor(t, "socket", func() bool { _, err := os.Stat(sock); return err == nil })
	c := dial(t, sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "x"}, nil)
	pids := filepath.Join(dir, "pids")
	if err := srv.SendText(context.Background(), "agent", "x", "", "echo $$ > "+pids+"; sleep 301 & echo $! >> "+pids+"; sleep 302", true); err != nil {
		t.Fatal(err)
	}
	var list []int
	waitFor(t, "pids", func() bool {
		b, _ := os.ReadFile(pids)
		list = nil
		for _, f := range strings.Fields(string(b)) {
			n, _ := strconv.Atoi(f)
			list = append(list, n)
		}
		return len(list) == 2
	})
	cancel()
	<-done
	if _, err := os.Stat(sock); err == nil {
		t.Fatal("the socket is still there")
	}
	waitFor(t, "every process gone", func() bool {
		for _, pid := range list {
			if syscall.Kill(pid, 0) == nil {
				return false
			}
		}
		return true
	})
}

// TestStatusFollowsEveryChange: a state that changes while a frame goes out
// still reaches the window (the window used to keep a stale state).
func TestStatusFollowsEveryChange(t *testing.T) {
	sock := startServer(t)
	c := dial(t, sock)
	var info protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "s"}, &info)
	r, err := client.Attach(c, "s", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	hook := dial(t, sock)
	var l protocol.Sessions
	hook.Call(protocol.TypeListSessions, nil, &l)
	pane := ""
	// The pane id comes from the session's environment.
	typeLine(r, "echo PANE=$GOATTY_PANE_ID")
	waitFor(t, "pane id", func() bool {
		for _, line := range strings.Split(screenText(r.Screen()), "\n") {
			if i := strings.Index(line, "PANE=p-"); i >= 0 {
				pane = strings.TrimSpace(line[i+5:])
				return true
			}
		}
		return false
	})
	states := []string{"working", "blocked", "working", "idle", "working", "done"}
	for i := 0; i < 20; i++ {
		for _, st := range states {
			hook.Call(protocol.TypeReportState, protocol.ReportState{PaneID: pane, State: st, Agent: "claude"}, nil)
		}
	}
	waitFor(t, "the last state in the window", func() bool { return r.Info().State == "done" })
}

// TestSwitchSwapsWindows: window 1 shows C1, window 2 shows A1; window 1
// switches to A1, so window 2 now shows C1.
func TestSwitchSwapsWindows(t *testing.T) {
	sock := startServer(t)
	c1, c2 := dial(t, sock), dial(t, sock)
	c1.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "A1"}, nil)
	c1.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "C1"}, nil)
	w1, err := client.Attach(c1, "C1", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	w2, err := client.Attach(c2, "A1", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	_ = w1
	n1, err := client.Switch(c1, "A1")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the swap", func() bool { return n1.Info().Name == "A1" && w2.Info().Name == "C1" })
}
