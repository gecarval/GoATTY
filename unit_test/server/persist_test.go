package server_test

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/server"
)

// TestColdResume stops a server and starts another on the same state, as a
// reboot would (tasks 8.1-8.5).
func TestColdResume(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	dir := t.TempDir()
	home, bin, state := filepath.Join(dir, "home"), filepath.Join(dir, "bin"), filepath.Join(dir, "state")
	work := filepath.Join(home, "work")
	os.MkdirAll(work, 0o700)
	os.MkdirAll(bin, 0o700)
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("PROMPT", "$ ")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// A fake editor and a fake agent that show how they were started.
	os.WriteFile(filepath.Join(bin, "nvim"), []byte("#!/bin/sh\necho \"editing $*\"\nsleep 300\n"), 0o700)
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho \"agent args: $*\"\nsleep 300\n"), 0o700)
	cfg := config.Default()
	cfg.Shell = zsh

	start := func() (*server.Server, string, context.CancelFunc, chan struct{}) {
		sock := filepath.Join(dir, "s.sock")
		srv := server.New(server.Options{Config: cfg, Socket: sock, StateDir: state, ConfigDir: filepath.Join(dir, "cfg"),
			Logger: log.New(io.Discard, "", 0), Notify: func(string, string) {}, OpenWindow: func(int, []string) error { return nil }})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { srv.Serve(ctx); close(done) }()
		waitFor(t, "socket", func() bool { _, err := os.Stat(sock); return err == nil })
		return srv, sock, cancel, done
	}

	srv, sock, stop, done := start()
	c := dial(t, sock)
	open := func(name string) *client.Remote {
		c2 := dial(t, sock)
		c2.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: name, Cwd: home}, nil)
		r, err := client.Attach(c2, name, "", 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, name+" prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
		return r
	}
	shell := open("shell")
	typeLine(shell, "cd "+work+"; echo before-reboot")
	typeLine(shell, "echo only-in-shell-history")
	typeLine(shell, `printf '\033[31mred-text\033[0m\n'`)
	top := open("top")
	typeLine(top, "sleep 300")
	ed := open("ed")
	typeLine(ed, "nvim main.go")
	ag := open("ag")
	typeLine(ag, "claude")
	waitFor(t, "programs in front", func() bool {
		l, _ := srv.ListSessions(context.Background())
		got := map[string]string{}
		for _, s := range l {
			got[s.Name] = s.Command
		}
		ok := got["top"] == "sleep" && got["ed"] == "nvim" && got["ag"] == "claude"
		if !ok {
			t.Logf("commands %v", got)
		}
		return ok
	})
	pane, _ := srv.ResolveCaller(context.Background(), "ag")
	if err := c.Call(protocol.TypeReportState, protocol.ReportState{PaneID: pane.PaneID, State: "idle", Agent: "claude", AgentSession: "conv-42"}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "before-reboot on screen", func() bool { return strings.Contains(screenText(shell.Screen()), "before-reboot") })
	waitFor(t, "session.json written", func() bool {
		_, err := os.Stat(filepath.Join(state, "sessions", "ag", "session.json"))
		return err == nil
	})
	stop()
	<-done
	if b, _ := os.ReadFile(filepath.Join(state, "sessions", "top", "session.json")); !strings.Contains(string(b), `"command_name": "sleep"`) {
		t.Fatalf("saved top: %s", b)
	}

	// "After the reboot".
	srv, sock, stop, done = start()
	defer func() { stop(); <-done }()
	l, err := srv.ListSessions(context.Background())
	if err != nil || len(l) != 4 {
		t.Fatalf("sessions after restart: %d %v", len(l), err)
	}
	for _, s := range l {
		if !s.Sleeping {
			t.Fatalf("%s is not sleeping", s.Name)
		}
	}
	attach := func(name string) *client.Remote {
		r, err := client.Attach(dial(t, sock), name, "", 100, 30)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	sh := attach("shell")
	waitFor(t, "old scrollback and the divider", func() bool {
		s := screenText(sh.Screen())
		return strings.Contains(s, "before-reboot") && strings.Contains(s, "── resumed ")
	})
	// The old scrollback keeps its colours.
	waitFor(t, "red text in red", func() bool {
		s := sh.Screen()
		for y := range s.Rows {
			row := s.Row(y)
			for x := 0; x+7 < len(row); x++ {
				if row[x].Text == "r" && row[x+1].Text == "e" && row[x+2].Text == "d" && row[x+3].Text == "-" {
					if i, ok := row[x].FG.Index(); ok && i == 1 {
						return true // the output, not the command line that printed it
					}
				}
			}
		}
		return false
	})
	typeLine(sh, "pwd")
	waitFor(t, "same folder", func() bool { return strings.Contains(screenText(sh.Screen()), "\n"+work) })
	tp := attach("top")
	waitFor(t, "not restarted note", func() bool {
		ok := strings.Contains(screenText(tp.Screen()), `"sleep" was running before the reboot; not restarted`)
		if !ok {
			b, _ := os.ReadFile(filepath.Join(state, "sessions", "top", "session.json"))
			t.Logf("screen:\n%s\nsession.json: %s", screenText(tp.Screen()), b)
		}
		return ok
	})
	e := attach("ed")
	waitFor(t, "editor relaunched", func() bool { return strings.Contains(screenText(e.Screen()), "editing main.go") })
	a := attach("ag")
	waitFor(t, "agent resumed", func() bool {
		return strings.Contains(screenText(a.Screen()), "agent args: --resume conv-42")
	})

	// Task 8.4: each session has its own history.
	h1, _ := os.ReadFile(filepath.Join(state, "sessions", "shell", "history"))
	h2, _ := os.ReadFile(filepath.Join(state, "sessions", "top", "history"))
	if !strings.Contains(string(h1), "only-in-shell-history") || strings.Contains(string(h2), "only-in-shell-history") {
		t.Fatalf("histories:\nshell: %q\ntop: %q", h1, h2)
	}
}
