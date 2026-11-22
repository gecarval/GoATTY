package server_test

import (
	"context"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/server"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

type scribeEnv struct {
	srv   *server.Server
	sock  string
	state string
	bin   string
	mu    sync.Mutex
	notes []string
}

func (e *scribeEnv) notifications() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.notes...)
}

// newScribeEnv runs a server whose sessions use zsh with shell integration,
// in an empty home, with a bin folder first in PATH for fake agents.
func newScribeEnv(t *testing.T) *scribeEnv {
	t.Helper()
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not installed")
	}
	dir := t.TempDir()
	home := filepath.Join(dir, "home")
	bin := filepath.Join(dir, "bin")
	os.MkdirAll(home, 0o700)
	os.MkdirAll(bin, 0o700)
	t.Setenv("HOME", home)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("PROMPT", "$ ")
	cfg := config.Default()
	cfg.Shell = zsh
	e := &scribeEnv{state: filepath.Join(dir, "state"), sock: filepath.Join(dir, "s.sock"), bin: bin}
	e.srv = server.New(server.Options{Config: cfg, Socket: e.sock, StateDir: e.state, Logger: log.New(io.Discard, "", 0),
		Notify: func(title, body string) {
			e.mu.Lock()
			e.notes = append(e.notes, title+": "+body)
			e.mu.Unlock()
		}})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.srv.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	waitFor(t, "socket", func() bool { _, err := os.Stat(e.sock); return err == nil })
	return e
}

func entries(t *testing.T, path string) []transcript.Entry {
	es, _ := transcript.ReadFile(path)
	return es
}

func TestShellCommandBecomesEntry(t *testing.T) {
	e := newScribeEnv(t)
	c := dial(t, e.sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "work", Cwd: os.Getenv("HOME")}, nil)
	r, err := client.Attach(c, "work", "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(os.Getenv("HOME"), "marker.txt"), []byte("x"), 0o600)
	path := filepath.Join(e.state, "sessions", "work", "transcript.log")
	waitFor(t, "prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
	typeLine(r, "ls -la")
	typeLine(r, " echo hidden-by-space")
	typeLine(r, "false")
	waitFor(t, "two entries", func() bool { return len(entries(t, path)) >= 2 })
	es := entries(t, path)
	if es[0].Prompt != "ls -la" || es[0].By != "user" || es[0].Exit == nil || *es[0].Exit != 0 ||
		!strings.Contains(es[0].Result, "marker.txt") || es[0].Cwd != "~" {
		t.Fatalf("ls entry: %+v", es[0])
	}
	if es[1].Prompt != "false" || *es[1].Exit != 1 {
		t.Fatalf("false entry: %+v", es[1])
	}
	for _, x := range es {
		if strings.Contains(x.Prompt, "hidden-by-space") {
			t.Fatal("a command starting with a space was recorded")
		}
	}
	fi, _ := os.Stat(filepath.Dir(path))
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("session folder mode %v", fi.Mode().Perm())
	}
}

// TestSecretsNeverReachDisk is task 6.9's check.
func TestSecretsNeverReachDisk(t *testing.T) {
	e := newScribeEnv(t)
	c := dial(t, e.sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "sec"}, nil)
	r, err := client.Attach(c, "sec", "", 120, 30)
	if err != nil {
		t.Fatal(err)
	}
	tok := "ghp_" + "R8mQ2xLp7KdV4nZt9" + "WcY1hBs6FjU3eGa5oNi"
	waitFor(t, "prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
	path := filepath.Join(e.state, "sessions", "sec", "transcript.log")
	// One command at a time, as a person types: text typed ahead while a
	// command runs is echoed in pieces no rule can recognise.
	for i, cmd := range []string{
		"export GITHUB_TOKEN=" + tok + "; echo $GITHUB_TOKEN",
		`echo curl -H "Authorization: Bearer abcdef123456" https://x`,
		"echo git clone https://user:pa55word99@example.com/r.git",
	} {
		typeLine(r, cmd)
		waitFor(t, "the entry", func() bool { return len(entries(t, path)) >= i+1 })
	}
	var pane string
	pane, err = e.srv.ReadPane(context.Background(), "sec", "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{tok, "abcdef123456", "pa55word99"} {
		if strings.Contains(pane, secret) {
			t.Errorf("read_pane shows %q:\n%s", secret, pane)
		}
		filepath.WalkDir(e.state, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				b, _ := os.ReadFile(p)
				if strings.Contains(string(b), secret) {
					t.Errorf("%s holds %q", p, secret)
				}
			}
			return nil
		})
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "«redacted:") {
		t.Fatalf("nothing marked redacted:\n%s", data)
	}
}

// writeAgent puts a fake agent script in PATH.
func writeAgent(t *testing.T, e *scribeEnv, name, script string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.bin, name), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestAgentTurnFromHooks(t *testing.T) {
	e := newScribeEnv(t)
	// A fake claude that waits; the test plays its hooks.
	writeAgent(t, e, "claude", "printf 'fake claude\\n> '; sleep 30\n")
	logPath := filepath.Join(t.TempDir(), "conv.jsonl")
	os.WriteFile(logPath, []byte(`{"type":"user","message":{"role":"user","content":"add a test"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Added TestResize, all green."}]}}
`), 0o600)

	c := dial(t, e.sock)
	var info protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "ag"}, &info)
	r, _ := client.Attach(c, "ag", "", 100, 30)
	waitFor(t, "prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
	typeLine(r, "claude")
	waitFor(t, "agent detected", func() bool {
		l, _ := e.srv.ListSessions(context.Background())
		return len(l) == 1 && l[0].Agent == "claude"
	})

	pane := paneOf(t, e, "ag")
	hook := dial(t, e.sock)
	report := func(st, prompt string) {
		if err := hook.Call(protocol.TypeReportState, protocol.ReportState{PaneID: pane, State: st, Agent: "claude",
			AgentSession: "conv-1", Transcript: logPath, Prompt: prompt}, nil); err != nil {
			t.Fatal(err)
		}
	}
	report("working", "add a test")
	report("done", "")
	path := filepath.Join(e.state, "sessions", "ag", "transcript.log")
	waitFor(t, "the agent entry", func() bool {
		for _, x := range entries(t, path) {
			if x.Kind == "agent" {
				return true
			}
		}
		return false
	})
	var turn transcript.Entry
	for _, x := range entries(t, path) {
		if x.Kind == "agent" {
			turn = x
		}
	}
	if turn.Prompt != "add a test" || turn.Result != "Added TestResize, all green." || turn.AgentSession != "conv-1" || turn.Agent != "claude" {
		t.Fatalf("agent entry %+v", turn)
	}
	// Done notifies once (no window is focused in a test).
	waitFor(t, "one notification", func() bool { return len(e.notifications()) == 1 })
	if n := e.notifications()[0]; !strings.Contains(n, "ag · claude") || !strings.Contains(n, "finished") {
		t.Fatalf("notification %q", n)
	}
}

func TestAgentInHelperIsKilled(t *testing.T) {
	e := newScribeEnv(t)
	writeAgent(t, e, "claude", "sleep 30\n")
	c := dial(t, e.sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "h"}, nil)
	r, _ := client.Attach(c, "h", "", 100, 30)
	if err := r.Action("open_helper_pane"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "helper", func() bool { return strings.Contains(screenText(r.Screen()), "ctrl+shift+w closes") })
	time.Sleep(300 * time.Millisecond)
	typeLine(r, "claude")
	waitFor(t, "the refusal", func() bool {
		return strings.Contains(screenText(r.Screen()), "agents can't run in helper panes")
	})
}

// paneOf returns a session's main pane id through its environment.
func paneOf(t *testing.T, e *scribeEnv, name string) string {
	t.Helper()
	c, err := e.srv.ResolveCaller(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return c.PaneID
}
