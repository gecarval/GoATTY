package cli_test

import (
	"context"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/gecarval/GoATTY/internal/cli"
	"github.com/gecarval/GoATTY/internal/client"
	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/protocol"
	"github.com/gecarval/GoATTY/internal/server"
	"github.com/gecarval/GoATTY/internal/transcript"
)

// TestHelpMatchesDocs keeps `goatty --help` and DOCUMENTATION.md §4 equal.
func TestHelpMatchesDocs(t *testing.T) {
	doc, err := os.ReadFile("../../docs/DOCUMENTATION.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)### `goatty --help`\n\n```\n(.*?)```").FindSubmatch(doc)
	if m == nil {
		t.Fatal("no --help block in DOCUMENTATION.md")
	}
	if string(m[1]) != cli.Usage {
		t.Fatalf("--help differs from DOCUMENTATION.md §4:\n--- docs\n%s--- code\n%s", m[1], cli.Usage)
	}
}

func TestFormatTree(t *testing.T) {
	now := time.Now()
	got := cli.FormatTree([]protocol.SessionInfo{
		{Name: "api-work", Kind: "orchestrator", Agent: "claude", State: "working", LastTouched: now.Add(-2 * time.Minute),
			Subs: []protocol.SessionInfo{{Name: "A2", Specialist: "ui-builder", Agent: "codex", State: "idle"}}},
		{Name: "notes", Kind: "free", Command: "nvim", Clients: 1, LastTouched: now.Add(-time.Hour)},
	}, now)
	want := "★ api-work              claude   working   2 min ago\n" +
		"  ◆ A2 · ui-builder     codex    idle\n" +
		"● notes                 nvim               1 h ago\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestAttachArgs(t *testing.T) {
	if n, s, err := cli.AttachArgs([]string{"A1", "--sub", "A2"}); err != nil || n != "A1" || s != "A2" {
		t.Fatalf("%q %q %v", n, s, err)
	}
	if _, _, err := cli.AttachArgs(nil); err == nil {
		t.Fatal("attach without a name was accepted")
	}
}

// TestCLIAgainstServer runs ls and kill against a real server.
func TestCLIAgainstServer(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "s.sock")
	t.Setenv("GOATTY_SOCKET", sock)
	t.Setenv("XDG_CONFIG_HOME", dir)
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go server.New(server.Options{Config: cfg, Socket: sock, StateDir: dir, Logger: log.New(io.Discard, "", 0)}).Serve(ctx)
	var c *protocol.Client
	var err error
	for range 100 {
		if c, err = protocol.Dial(sock, "cli"); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "work"}, nil)

	out := captureStdout(t, func() {
		if err := cli.Run([]string{"ls"}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "work") {
		t.Fatalf("ls: %q", out)
	}
	if err := cli.Run([]string{"kill", "work"}); err != nil {
		t.Fatal(err)
	}
	if err := cli.Run([]string{"kill", "nope"}); err == nil {
		t.Fatal("killing a missing session succeeded")
	}
	if err := cli.Run([]string{"frobnicate"}); err == nil {
		t.Fatal("unknown command accepted")
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, _ := os.Pipe()
	old := os.Stdout
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b)
}

// TestConnectStartsServer is task 2.4: the first window after a boot starts
// the server in the background, and it outlives the window.
func TestConnectStartsServer(t *testing.T) {
	if testing.Short() {
		t.Skip("builds goatty")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "bin", "goatty")
	if out, err := exec.Command("go", "build", "-o", exe, "../../cmd/goatty").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	t.Setenv("GOATTY_SOCKET", filepath.Join(dir, "g.sock"))
	t.Setenv("GOATTY_STATE_DIR", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", dir)
	client.Executable = func() (string, error) { return exe, nil }

	c, err := client.Connect("window")
	if err != nil {
		logText, _ := os.ReadFile(filepath.Join(dir, "state", "server.log"))
		t.Fatalf("%v\nserver.log:\n%s", err, logText)
	}
	var h protocol.Hello
	if err := c.Call(protocol.TypeHello, protocol.Hello{Proto: protocol.Version}, &h); err != nil {
		t.Fatal(err)
	}
	c.Close()
	defer syscall.Kill(h.PID, syscall.SIGTERM)

	// The server is in its own session, so it survives its starter.
	sid, err := unix.Getsid(h.PID)
	if err != nil || sid != h.PID {
		t.Fatalf("server session %d (%v), want its own (%d)", sid, err, h.PID)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", "server.log")); err != nil {
		t.Fatalf("no server log: %v", err)
	}
}

func TestLogCommand(t *testing.T) {
	state := t.TempDir()
	t.Setenv("GOATTY_STATE_DIR", state)
	t.Setenv("XDG_CONFIG_HOME", state)
	w, err := transcript.Open(filepath.Join(state, "sessions", "api", "transcript.log"), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"go test ./...", "ls", "go vet"} {
		w.Append(transcript.Entry{By: "user", Prompt: p})
	}
	out := captureStdout(t, func() {
		if err := cli.Run([]string{"log", "api", "--grep", "^go", "--tail", "1"}); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Count(out, "<entry") != 1 || !strings.Contains(out, "<prompt>go vet</prompt>") {
		t.Fatalf("log output:\n%s", out)
	}
	if err := cli.Run([]string{"log", "nope"}); err == nil {
		t.Fatal("missing transcript gave no error")
	}
}
