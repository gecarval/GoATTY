package server_test

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/server"
)

// helperEnv runs a server that logs to a file in its state folder.
func helperEnv(t *testing.T) (*server.Server, string, string, *[]string) {
	t.Helper()
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	os.MkdirAll(state, 0o700)
	logf, _ := os.Create(filepath.Join(state, "server.log"))
	t.Cleanup(func() { logf.Close() })
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	t.Setenv("PS1", "$ ")
	var notes []string
	srv := server.New(server.Options{Config: cfg, Socket: filepath.Join(dir, "s.sock"), StateDir: state,
		Logger: log.New(logf, "", 0), Notify: func(title, body string) { notes = append(notes, title+": "+body) }})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { srv.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	sock := filepath.Join(dir, "s.sock")
	waitFor(t, "socket", func() bool { _, err := os.Stat(sock); return err == nil })
	return srv, sock, state, &notes
}

func TestOpenInputPaneNeverStoresWhatWasTyped(t *testing.T) {
	srv, sock, state, notes := helperEnv(t)
	c := dial(t, sock)
	var info protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "agent"}, &info)
	r, err := client.Attach(c, "agent", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}

	type res struct {
		out server.InputResult
		err error
	}
	got := make(chan res, 1)
	go func() {
		out, err := srv.OpenInputPane(context.Background(), info.ID,
			`printf 'password: '; read -r pw; [ "$pw" = "$(printf hun; printf ter2)" ] && echo granted`, "test the helper")
		got <- res{out, err}
	}()

	// The window shows the helper under the session, with its title.
	waitFor(t, "the helper pane", func() bool { return strings.Contains(screenText(r.Screen()), "password:") })
	if !strings.Contains(screenText(r.Screen()), "printf 'password: '") {
		t.Fatalf("no helper title:\n%s", screenText(r.Screen()))
	}
	typeLine(r, "hunter2") // the helper has focus

	select {
	case x := <-got:
		if x.err != nil || x.out.ExitCode != 0 || !strings.Contains(x.out.LastLines, "granted") {
			t.Fatalf("result %+v %v", x.out, x.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("open_input_pane did not return")
	}
	// The pane closed: the session's own terminal fills the window again.
	waitFor(t, "helper gone", func() bool { return !hasRule(screenText(r.Screen())) })
	if len(*notes) != 1 || !strings.Contains((*notes)[0], "test the helper") {
		t.Fatalf("notifications %q", *notes)
	}

	// Task 5.3: the password is nowhere in the state folder.
	filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			if strings.Contains(string(b), "hunter2") {
				t.Errorf("%s holds the typed password", p)
			}
		}
		return nil
	})
}

func TestHelperRefusesAgents(t *testing.T) {
	srv, sock, _, _ := helperEnv(t)
	c := dial(t, sock)
	var info protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{}, &info)
	for _, cmd := range []string{"claude", "sudo -E codex --yolo", "FOO=1 pi", "/usr/bin/opencode"} {
		_, err := srv.OpenInputPane(context.Background(), info.ID, cmd, "")
		if err == nil || err.Error() != "agents can't run in helper panes" {
			t.Errorf("%q: %v", cmd, err)
		}
	}
}

func TestHelperShortcuts(t *testing.T) {
	_, sock, _, _ := helperEnv(t)
	c := dial(t, sock)
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "s"}, nil)
	r, err := client.Attach(c, "s", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Action("open_helper_pane"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "manual helper", func() bool { return hasRule(screenText(r.Screen())) })
	typeLine(r, "echo in-helper")
	waitFor(t, "typed in helper", func() bool { return strings.Contains(screenText(r.Screen()), "in-helper") })
	if err := r.Action("previous_pane"); err != nil { // back to the main pane
		t.Fatal(err)
	}
	if err := r.Action("close_helper_pane"); err == nil {
		t.Fatal("closing with the main pane focused should fail")
	}
	r.Action("next_pane")
	if err := r.Action("close_helper_pane"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "helper closed", func() bool { return !hasRule(screenText(r.Screen())) })
}

// TestHelperLimit: with max_helpers = 1 (the default) an agent's request is
// refused while a helper is open, and yours focuses the open one.
func TestHelperLimit(t *testing.T) {
	srv, sock, _, _ := helperEnv(t)
	c := dial(t, sock)
	var info protocol.SessionInfo
	c.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: "lim"}, &info)
	r, err := client.Attach(c, "lim", "", 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Action("open_helper_pane"); err != nil {
		t.Fatal(err)
	}
	if err := r.Action("open_helper_pane"); err != nil {
		t.Fatalf("a second Ctrl+Shift+Enter should focus the open one: %v", err)
	}
	_, err = srv.OpenInputPane(context.Background(), info.ID, "true", "")
	if err == nil || !strings.Contains(err.Error(), "max_helpers") {
		t.Fatalf("agent's second helper: %v", err)
	}
}

// hasRule reports whether a screen shows a helper's rule: a row that starts
// with ── and holds nothing but rule and, for an agent's helper, its title.
func hasRule(screen string) bool {
	lines := strings.Split(screen, "\n")
	for _, l := range lines {
		if strings.HasPrefix(l, "────") && strings.HasSuffix(strings.TrimRight(l, " "), "──") {
			return true
		}
	}
	// Beside the terminal: a rule column, the same column on every row.
	col := -1
	for _, l := range lines {
		rs := []rune(l)
		i := -1
		for j, r := range rs {
			if r == '│' {
				i = j
			}
		}
		switch {
		case l == "":
		case i < 0 || col >= 0 && i != col:
			return false
		default:
			col = i
		}
	}
	return col > 0
}
