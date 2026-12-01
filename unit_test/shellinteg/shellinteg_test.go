package shellinteg_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gecarval/GoATTY/internal/emu"
	"github.com/gecarval/GoATTY/internal/pane"
	"github.com/gecarval/GoATTY/internal/shellinteg"
)

type mark struct {
	kind byte
	cmd  string
	exit int
}

// runShell starts a shell with the integration and returns its pane and the
// marks it printed.
func runShell(t *testing.T, shell string) (*pane.Pane, func() []mark, func() []string) {
	t.Helper()
	path, err := exec.LookPath(shell)
	if err != nil {
		t.Skip(shell + " not installed")
	}
	home := t.TempDir() // an empty home: no personal startup files
	argv, env, err := shellinteg.Prepare(filepath.Join(home, ".goatty"), []string{path})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var marks []mark
	var cmds []string
	env = append(env, "HOME="+home, "PS1=$ ", "PROMPT=$ ")
	p, err := pane.New(pane.Options{
		Command: argv, Env: env, Dir: home, Cols: 100, Rows: 20,
		Callbacks: emu.Callbacks{
			Mark: func(kind byte, line int, cmd string, exit int) {
				mu.Lock()
				marks = append(marks, mark{kind, cmd, exit})
				mu.Unlock()
			},
			Private: func(n int, data []byte) {
				if n == shellinteg.Number {
					if c, ok := shellinteg.DecodeCommand(data); ok {
						mu.Lock()
						cmds = append(cmds, c)
						mu.Unlock()
					}
				}
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	return p, func() []mark {
			mu.Lock()
			defer mu.Unlock()
			return append([]mark(nil), marks...)
		}, func() []string {
			mu.Lock()
			defer mu.Unlock()
			return append([]string(nil), cmds...)
		}
}

// waitFor fails the test when cond stays false for 8 seconds, showing the
// shell's screen so a stuck startup (a question, an error) is visible.
func waitFor(t *testing.T, p *pane.Pane, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; the screen:\n%s", what, p.String())
}

func has(ms []mark, kind byte, pred func(mark) bool) bool {
	for _, m := range ms {
		if m.kind == kind && (pred == nil || pred(m)) {
			return true
		}
	}
	return false
}

func TestZshMarks(t *testing.T) {
	p, marks, cmds := runShell(t, "zsh")
	waitFor(t, p, "first prompt", func() bool { return has(marks(), 'A', nil) })
	p.Write([]byte("ls -la; false\n"))
	waitFor(t, p, "D with exit 1", func() bool {
		return has(marks(), 'D', func(m mark) bool { return m.exit == 1 })
	})
	if c := cmds(); len(c) == 0 || c[0] != "ls -la; false" {
		t.Fatalf("command line %q", c)
	}
	if !has(marks(), 'C', nil) {
		t.Fatal("no C mark")
	}
}

func TestBashMarks(t *testing.T) {
	p, marks, _ := runShell(t, "bash")
	waitFor(t, p, "first prompt", func() bool { return has(marks(), 'A', nil) })
	p.Write([]byte("ls -la\n"))
	waitFor(t, p, "C with the command", func() bool {
		return has(marks(), 'C', func(m mark) bool { return strings.Contains(m.cmd, "ls -la") })
	})
	waitFor(t, p, "D with exit 0", func() bool {
		return has(marks(), 'D', func(m mark) bool { return m.exit == 0 })
	})
}

func TestZshKeepsUserStartupFiles(t *testing.T) {
	if _, err := exec.LookPath("zsh"); err != nil {
		t.Skip("zsh not installed")
	}
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, ".zshrc"), []byte("export FROM_USER_ZSHRC=yes\n"), 0o600)
	argv, env, err := shellinteg.Prepare(filepath.Join(home, ".goatty"), []string{"zsh"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(argv[0], "-i", "-c", `print -r -- "rc=$FROM_USER_ZSHRC zd=${ZDOTDIR-unset} hooks=${precmd_functions[1]}"`)
	cmd.Env = append(os.Environ(), append(env, "HOME="+home)...)
	cmd.Env = append(cmd.Env, "ZDOTDIR="+filepath.Join(home, ".goatty", "zsh"))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "rc=yes zd=unset hooks=__goatty_precmd" {
		t.Fatalf("got %q", got)
	}
}
