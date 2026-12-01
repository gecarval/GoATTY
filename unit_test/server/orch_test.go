package server_test

import (
	"context"
	"io"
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
)

type orchEnv struct {
	srv    *server.Server
	sock   string
	mu     sync.Mutex
	wins   [][]string
	notes_ []string
	start  func() // starts the server on the same state (a reboot)
	stop   func()
}

func (e *orchEnv) notes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.notes_...)
}

func (e *orchEnv) windows() [][]string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([][]string(nil), e.wins...)
}

func newOrchEnv(t *testing.T, maxSpecialists int) *orchEnv {
	return newOrchEnvWith(t, func(c *config.Config) { c.Orchestration.MaxSpecialists = maxSpecialists })
}

func newOrchEnvWith(t *testing.T, tune func(*config.Config)) *orchEnv {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	cfgDir := filepath.Join(dir, "config")
	os.MkdirAll(bin, 0o700)
	os.MkdirAll(filepath.Join(cfgDir, "skills", "bubbletea"), 0o700)
	os.MkdirAll(filepath.Join(cfgDir, "skills", "go-race"), 0o700)
	os.WriteFile(filepath.Join(cfgDir, "skills", "bubbletea", "SKILL.md"), []byte("---\nname: bubbletea\ndescription: views\n---\nUse tea.\n"), 0o600)
	os.WriteFile(filepath.Join(cfgDir, "skills", "go-race", "SKILL.md"), []byte("---\nname: go-race\ndescription: races\n---\n-race\n"), 0o600)
	os.WriteFile(filepath.Join(cfgDir, "skills.yaml"), []byte("bubbletea: [tui]\ngo-race: [unit]\n"), 0o600)
	// A fake agent: says it's ready and echoes what it gets.
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\necho fake-agent-ready\nwhile read -r line; do echo \"got: $line\"; done\n"), 0o700)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("PS1", "$ ")
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	cfg.Specialists.Show = "window" // these tests watch the windows opened
	tune(cfg)
	e := &orchEnv{sock: filepath.Join(dir, "s.sock")}
	e.start = func() {
		e.srv = server.New(server.Options{Config: cfg, Socket: e.sock, StateDir: filepath.Join(dir, "state"),
			ConfigDir: cfgDir, Logger: log.New(io.Discard, "", 0), Notify: func(title, body string) {
				e.mu.Lock()
				e.notes_ = append(e.notes_, title+": "+body)
				e.mu.Unlock()
			},
			OpenWindow: func(ws int, argv []string) error {
				e.mu.Lock()
				e.wins = append(e.wins, argv)
				e.mu.Unlock()
				return nil
			}})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { e.srv.Serve(ctx); close(done) }()
		e.stop = func() { cancel(); <-done }
		waitFor(t, "socket", func() bool { _, err := os.Stat(e.sock); return err == nil })
	}
	e.start()
	t.Cleanup(func() { e.stop() })
	return e
}

// startOrchestrator makes a session running the fake agent and promotes it.
func startOrchestrator(t *testing.T, e *orchEnv, name string) (*client.Remote, protocol.SessionInfo) {
	t.Helper()
	c := dial(t, e.sock)
	var info protocol.SessionInfo
	if err := c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: name}, &info); err != nil {
		t.Fatal(err)
	}
	r, err := client.Attach(c, name, "", 100, 30)
	if err != nil {
		t.Fatal(err)
	}
	asked := make(chan protocol.SessionEvent, 4)
	r.OnSessionEvent(func(ev protocol.SessionEvent) { asked <- ev })
	waitFor(t, "prompt", func() bool { return strings.Contains(screenText(r.Screen()), "$") })
	typeLine(r, "claude")
	waitFor(t, "agent", func() bool { return r.Info().Agent == "claude" })
	// Task 7.1: launching an agent asks whether it's an orchestrator.
	select {
	case ev := <-asked:
		want := "claude started in " + name + ". Make it an orchestrator? [y/N]"
		if ev.Kind != "ask" || ev.Message != want || ev.Action != "orchestrator_yes" {
			t.Fatalf("launch question %+v", ev)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no launch question")
	}
	// Ctrl+Shift+O asks to confirm first.
	if err := r.Action("make_orchestrator"); err == nil || !strings.HasPrefix(err.Error(), "confirm:orchestrator_yes:") {
		t.Fatalf("promote without confirming: %v", err)
	}
	if err := r.Action("orchestrator_yes"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "orchestrator", func() bool { return r.Info().Kind == "orchestrator" })
	return r, info
}

func TestOrchestration(t *testing.T) {
	e := newOrchEnv(t, 1)
	ctx := context.Background()
	orchR, orch := startOrchestrator(t, e, "api")

	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "ui-builder", "build the picker", []string{"go-race"}); err == nil ||
		!strings.Contains(err.Error(), "allowed: bubbletea") {
		t.Fatalf("skill outside the subtag: %v", err)
	}
	res, err := e.srv.SpawnAgent(ctx, orch.ID, "ui-builder", "build the picker", []string{"bubbletea"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Sub != "A2" || !strings.HasSuffix(res.Transcript, filepath.Join("api", "subs", "A2", "transcript.log")) {
		t.Fatalf("spawn result %+v", res)
	}
	waitFor(t, "the specialist's window", func() bool { return len(e.windows()) > 0 })
	w := e.windows()
	if len(w) != 1 || strings.Join(w[0][1:], " ") != "attach api --sub A2" {
		t.Fatalf("window %q", w)
	}
	// The specialist got its agent and first prompt.
	waitFor(t, "first prompt", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 40)
		return strings.Contains(text, "got: Task: build the picker") && strings.Contains(text, "--session-id")
	})

	// Limits: one specialist per orchestrator here, but another orchestrator can spawn.
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "tests", nil); err == nil ||
		err.Error() != "max specialists reached for this orchestrator (1)" {
		t.Fatalf("limit: %v", err)
	}
	_, orch2 := startOrchestrator(t, e, "other")
	if _, err := e.srv.SpawnAgent(ctx, orch2.ID, "go-tester", "tests", nil); err != nil {
		t.Fatalf("second orchestrator: %v", err)
	}

	// The specialist's view.
	sub, err := e.srv.ResolveCaller(ctx, "A2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.srv.SpawnAgent(ctx, sub.SessionID, "go-tester", "x", nil); err != server.ErrSpecialistSpawn {
		t.Fatalf("specialist spawning: %v", err)
	}
	mine, _ := e.srv.ListSkills(ctx, sub.SessionID, "")
	if len(mine) != 1 || mine[0].Name != "bubbletea" {
		t.Fatalf("specialist's skills %+v", mine)
	}
	if _, err := e.srv.ReadSkill(ctx, sub.SessionID, "go-race"); err == nil {
		t.Fatal("specialist read a skill that isn't its own")
	}
	if _, err := e.srv.SearchSkills(ctx, sub.SessionID, "", "", ""); err == nil {
		t.Fatal("specialist searched skills")
	}

	// Report back: the orchestrator's agent gets it, the specialist stays.
	if err := e.srv.ReportResult(ctx, sub.SessionID, "picker built", "done"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "report at the orchestrator", func() bool {
		return strings.Contains(screenText(orchR.Screen()), "Specialist A2 (ui-builder) reported done: picker built")
	})
	subs, _ := e.srv.ListSubsessions(ctx, orch.ID)
	if len(subs) != 1 || subs[0].LastReport == nil || subs[0].LastReport.Summary != "picker built" || subs[0].State != "done" {
		t.Fatalf("subsessions %+v", subs)
	}
	if err := e.srv.SendTask(ctx, orch.ID, "A2", "add a footer"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "follow-up", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 10)
		return strings.Contains(text, "got: add a footer")
	})

	// The orchestrator's agent exits: its specialists end, the session is free.
	orchR.Key(ctrlD)
	waitFor(t, "specialists gone", func() bool {
		l, _ := e.srv.ListSessions(ctx)
		for _, s := range l {
			if s.Name == "api" {
				return len(s.Subs) == 0 && s.Kind == "free"
			}
		}
		return false
	})
}

func TestSpecialistCantBePromoted(t *testing.T) {
	e := newOrchEnv(t, 0)
	_, orch := startOrchestrator(t, e, "api")
	if _, err := e.srv.SpawnAgent(context.Background(), orch.ID, "go-tester", "t", nil); err != nil {
		t.Fatal(err)
	}
	c := dial(t, e.sock)
	r, err := client.Attach(c, "api", "A2", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Action("make_orchestrator"); err == nil || err.Error() != "specialists can't become orchestrators" {
		t.Fatalf("promote specialist: %v", err)
	}
}

// TestSpecialistWaitsForStartupQuestion: the task is never typed into an
// agent's startup question (Claude Code's folder trust prompt); the person
// is notified and answers it, then the task goes in.
func TestSpecialistWaitsForStartupQuestion(t *testing.T) {
	e := newOrchEnvWith(t, func(c *config.Config) { c.Specialists.Trust = "ask" })
	ctx := context.Background()
	orchR, orch := startOrchestrator(t, e, "api")
	// From now on "claude" asks first, as Claude Code does in a new folder.
	bin := filepath.Dir(mustLook(t, "claude"))
	os.WriteFile(filepath.Join(bin, "claude"), []byte(`#!/bin/sh
printf 'Do you trust the files in this folder?\n> 1. Yes, proceed\n  2. No, exit\n'
read -r answer
[ "$answer" = 1 ] || { echo exiting; exit 1; }
echo fake-agent-ready
while read -r line; do echo "got: $line"; done
`), 0o700)

	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "write the tests", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the trust question", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 10)
		return strings.Contains(text, "Do you trust")
	})
	time.Sleep(2 * time.Second) // long enough that the old code typed the task
	if text, _ := e.srv.ReadPane(ctx, "api", "A2", 10); strings.Contains(text, "got:") || strings.Contains(text, "exiting") {
		t.Fatalf("the task went into the question:\n%s", text)
	}
	if n := e.notes(); len(n) == 0 || !strings.Contains(n[len(n)-1], "needs you before it can start") {
		t.Fatalf("notifications %q", n)
	}

	// The person answers in the specialist's window.
	if err := e.srv.SendText(ctx, "user", "api", "A2", "1", true); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task after the answer", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 30)
		return strings.Contains(text, "got: Task: write the tests")
	})
	_ = orchR
}

func TestSpecialistThatExitsIsReported(t *testing.T) {
	e := newOrchEnv(t, 0)
	ctx := context.Background()
	orchR, orch := startOrchestrator(t, e, "api")
	bin := filepath.Dir(mustLook(t, "claude"))
	os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\nsleep 1\nexit 1\n"), 0o700)
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "t", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the failure at the orchestrator", func() bool {
		return strings.Contains(screenText(orchR.Screen()), "Specialist A2 (go-tester) could not start: claude exited")
	})
}

func mustLook(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestSpecialistTrustAuto: with [specialists] trust = "auto" GoATTY accepts
// the folder trust question itself and the task goes in.
func TestSpecialistTrustAuto(t *testing.T) {
	e := newOrchEnv(t, 0)
	ctx := context.Background()
	_, orch := startOrchestrator(t, e, "api")
	bin := filepath.Dir(mustLook(t, "claude"))
	os.WriteFile(filepath.Join(bin, "claude"), []byte(`#!/bin/sh
printf 'Do you trust the files in this folder?\n> 1. Yes, I trust this folder\n  2. No, exit\n'
read -r answer
case "$answer" in ""|1) ;; *) echo exiting; exit 1 ;; esac
clear
echo fake-agent-ready
while read -r line; do echo "got: $line"; done
`), 0o700)
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "auto trusted", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task without asking", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 30)
		return strings.Contains(text, "got: Task: auto trusted")
	})
	for _, n := range e.notes() {
		if strings.Contains(n, "needs you before it can start") {
			t.Fatalf("asked anyway: %q", n)
		}
	}
}

// TestHiddenSpecialistShowsWhenItNeedsYou: with show = "hidden" no window
// opens, until the specialist asks something.
func TestHiddenSpecialistShowsWhenItNeedsYou(t *testing.T) {
	e := newOrchEnvWith(t, func(c *config.Config) { c.Specialists.Show = "hidden"; c.Specialists.Trust = "ask" })
	ctx := context.Background()
	_, orch := startOrchestrator(t, e, "api")
	bin := filepath.Dir(mustLook(t, "claude"))
	os.WriteFile(filepath.Join(bin, "claude"), []byte(`#!/bin/sh
sleep 2
printf 'Do you trust the files in this folder?\n> 1. Yes\n  2. No\n'
read -r a
`), 0o700)
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "t", nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if n := len(e.windows()); n != 0 {
		t.Fatalf("%d windows opened for a hidden specialist", n)
	}
	waitFor(t, "its window when it asks", func() bool { return len(e.windows()) == 1 })
}

// fakeClaudeTrust behaves like Claude Code's folder trust dialog: an arrow-key
// menu with the cursor on "No, exit", where Enter takes the chosen option.
const fakeClaudeTrust = `#!/usr/bin/env python3
import sys, termios, tty, os
fd = sys.stdin.fileno()
old = termios.tcgetattr(fd)
tty.setraw(fd)
opts = ["No, exit", "Yes, I trust this folder"]
sel = 0
def draw():
    out = "\x1b[2J\x1b[HAccessing workspace:\r\n\r\n/home/x\r\n\r\nQuick safety check: Is this a project you created or one you trust?\r\n\r\n"
    for i, o in enumerate(opts):
        out += ("❯ " if i == sel else "  ") + o + "\r\n"
    out += "\r\nEnter to confirm · Esc to cancel\r\n"
    os.write(1, out.encode())
draw()
buf = b""
while True:
    buf += os.read(fd, 16)
    if b"\x1b[B" in buf: sel = min(sel + 1, 1); buf = b""; draw()
    elif b"\x1b[A" in buf: sel = max(sel - 1, 0); buf = b""; draw()
    elif b"\r" in buf:
        break
termios.tcsetattr(fd, termios.TCSADRAIN, old)
if sel == 0:
    print("exiting"); sys.exit(1)
os.write(1, b"\x1b[2J\x1b[Hfake-agent-ready\n")
for line in sys.stdin:
    print("got: " + line.strip(), flush=True)
`

func TestSpecialistTrustsClaudeStyleDialog(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	e := newOrchEnv(t, 0)
	ctx := context.Background()
	_, orch := startOrchestrator(t, e, "api")
	bin := filepath.Dir(mustLook(t, "claude"))
	os.WriteFile(filepath.Join(bin, "claude"), []byte(fakeClaudeTrust), 0o700)
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "five lines", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the task after trusting", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 30)
		return strings.Contains(text, "got: Task: five lines")
	})
}

// TestOrchestratorKeepsSpecialistsAcrossRestart: after a reboot the
// orchestrator's agent is relaunched, and its specialists must not be ended
// in the moment before it runs again.
func TestOrchestratorKeepsSpecialistsAcrossRestart(t *testing.T) {
	e := newOrchEnvWith(t, func(c *config.Config) {
		// A slow relaunch, as with a shell that takes a moment to start.
		c.Agents["claude"] = config.AgentConfig{Command: "claude", Continue: "sleep 3; claude", Resume: "sleep 3; claude --resume {id}"}
	})
	ctx := context.Background()
	_, orch := startOrchestrator(t, e, "api")
	if _, err := e.srv.SpawnAgent(ctx, orch.ID, "go-tester", "t", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the specialist working", func() bool {
		text, _ := e.srv.ReadPane(ctx, "api", "A2", 30)
		return strings.Contains(text, "got: Task:")
	})
	time.Sleep(time.Second) // session.json written
	e.stop()
	e.start()
	if _, err := client.Attach(dial(t, e.sock), "api", "", 100, 30); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second) // several polls while the agent comes back
	l, _ := e.srv.ListSessions(ctx)
	if len(l) != 1 || len(l[0].Subs) != 1 || l[0].Kind != "orchestrator" {
		t.Fatalf("after the restart: %+v", l)
	}
}
