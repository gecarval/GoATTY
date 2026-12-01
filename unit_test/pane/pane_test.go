package pane_test

import (
	"github.com/gecarval/GoaTTY/internal/pane"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// waitFor polls cond until it holds or the time runs out.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestShellRunsLs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "goat-marker.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := pane.New(pane.Options{
		Command: []string{"/bin/sh"},
		Dir:     dir,
		Env:     []string{"PS1=$ ", "GOATTY_SESSION=test"},
		Cols:    80, Rows: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()

	if err := p.Write([]byte("ls; echo \"S=$GOATTY_SESSION T=$TERM\"\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ls output", func() bool {
		s := p.String()
		return strings.Contains(s, "goat-marker.txt") && strings.Contains(s, "S=test T=xterm-256color")
	})
}

func TestResizeReachesProgram(t *testing.T) {
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh"}, Env: []string{"PS1=$ "}, Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	if err := p.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	p.Write([]byte("stty size\n"))
	waitFor(t, "stty size", func() bool { return strings.Contains(p.String(), "30 100") })
	if c, r := p.Size(); c != 100 || r != 30 {
		t.Fatalf("size = %dx%d", c, r)
	}
}

func TestExitCodeAndDone(t *testing.T) {
	exited := make(chan int, 1)
	p, err := pane.New(pane.Options{
		Command: []string{"/bin/sh"}, Env: []string{"PS1=$ "}, Cols: 40, Rows: 5,
		OnExit: func(code int) { exited <- code },
	})
	if err != nil {
		t.Fatal(err)
	}
	p.Write([]byte("exit 3\n"))
	select {
	case code := <-exited:
		if code != 3 || p.ExitCode() != 3 {
			t.Fatalf("exit code %d / %d, want 3", code, p.ExitCode())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("program did not exit")
	}
	<-p.Done()
	if err := p.Write([]byte("x")); err != pane.ErrExited {
		t.Fatalf("write after exit: %v", err)
	}
}

func TestCloseHangsUp(t *testing.T) {
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh", "-c", "sleep 30"}, Cols: 10, Rows: 2})
	if err != nil {
		t.Fatal(err)
	}
	p.Close()
	select {
	case <-p.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGHUP did not end the program")
	}
}

func TestForeground(t *testing.T) {
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh"}, Env: []string{"PS1=$ "}, Cols: 80, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	waitFor(t, "the shell in front", func() bool {
		pr, err := p.Foreground()
		return err == nil && p.IsShell(pr)
	})
	p.Write([]byte("sleep 5\n"))
	waitFor(t, "sleep in front", func() bool {
		pr, err := p.Foreground()
		return err == nil && pr.Comm == "sleep" && len(pr.Args) == 2 && pr.Args[1] == "5" && !p.IsShell(pr)
	})
}
