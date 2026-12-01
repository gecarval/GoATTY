package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packaging/register-mcp.sh adds GoATTY's MCP server to Claude Code on
// make install. These tests run it against a fake `claude` that keeps its
// registrations in a file and logs every call.

const url = "http://127.0.0.1:7777/mcp"

type mcpEnv struct {
	bin, state, log string
}

// newMCPEnv returns a fake system with Claude Code installed, with "goatty"
// already registered when registered is true.
func newMCPEnv(t *testing.T, registered bool) *mcpEnv {
	root := t.TempDir()
	e := &mcpEnv{bin: filepath.Join(root, "bin"), state: filepath.Join(root, "state"), log: filepath.Join(root, "log")}
	if err := os.Mkdir(e.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if registered {
		if err := os.WriteFile(e.state, []byte("goatty\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fakeTool(t, e.bin, "claude", `echo "$*" >> "`+e.log+`"
case "$1 $2" in
"mcp get") grep -qx "$3" "`+e.state+`" 2>/dev/null ;;
"mcp add") echo goatty >> "`+e.state+`" ;;
"mcp remove") : > "`+e.state+`" ;;
esac`)
	return e
}

func (e *mcpEnv) run(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("sh", append([]string{"../../packaging/register-mcp.sh"}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+e.bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("register-mcp.sh %v failed: %v\n%s", args, err, out)
	}
	return string(out)
}

// calls returns the claude invocations that change something.
func (e *mcpEnv) calls() []string {
	b, _ := os.ReadFile(e.log)
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.HasPrefix(l, "mcp add") || strings.HasPrefix(l, "mcp remove") {
			out = append(out, l)
		}
	}
	return out
}

func TestRegisterMCP(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "mcp.key")
	if err := os.WriteFile(tokenFile, []byte("s3cret"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		registered bool
		args       []string
		want       []string // claude calls that change something
		say        string
	}{
		{
			name: "adds it for every project",
			args: []string{"add", url},
			want: []string{"mcp add --scope user --transport http goatty " + url},
			say:  "added GoATTY's MCP server",
		},
		{
			name:       "keeps an existing registration",
			registered: true,
			args:       []string{"add", url},
			say:        "already has a 'goatty' MCP server",
		},
		{
			name: "sends the token as a header",
			args: []string{"add", url, tokenFile},
			want: []string{"mcp add --scope user --transport http -H Authorization: Bearer s3cret goatty " + url},
		},
		{
			name: "unreadable token file: doesn't register",
			args: []string{"add", url, "/nonexistent/mcp.key"},
			say:  "can't read the token file",
		},
		{
			name:       "uninstall removes it",
			registered: true,
			args:       []string{"remove", url},
			want:       []string{"mcp remove goatty --scope user"},
		},
		{
			name: "uninstall with nothing registered does nothing",
			args: []string{"remove", url},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newMCPEnv(t, tt.registered)
			out := e.run(t, tt.args...)
			got := e.calls()
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("claude calls:\n%q\nwant:\n%q\noutput: %s", got, tt.want, out)
			}
			if tt.say != "" && !strings.Contains(out, tt.say) {
				t.Errorf("output lacks %q:\n%s", tt.say, out)
			}
		})
	}
}

// Installing twice registers once.
func TestRegisterMCPTwice(t *testing.T) {
	e := newMCPEnv(t, false)
	e.run(t, "add", url)
	e.run(t, "add", url)
	if got := e.calls(); len(got) != 1 {
		t.Fatalf("claude calls = %q, want one add", got)
	}
}

// Without Claude Code, or as root, the install still succeeds and says so.
func TestRegisterMCPSkips(t *testing.T) {
	t.Run("no claude", func(t *testing.T) {
		bin := t.TempDir()
		for _, tool := range []string{"id", "cat"} {
			p, err := exec.LookPath(tool)
			if err != nil {
				t.Skipf("needs %s", tool)
			}
			if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("/bin/sh", "../../packaging/register-mcp.sh", "add", url)
		cmd.Env = []string{"PATH=" + bin}
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "Claude Code isn't installed") {
			t.Fatalf("err %v, output:\n%s", err, out)
		}
	})
	t.Run("root", func(t *testing.T) {
		e := newMCPEnv(t, false)
		fakeTool(t, e.bin, "id", `echo 0`)
		out := e.run(t, "add", url)
		if len(e.calls()) != 0 || !strings.Contains(out, "running as root") {
			t.Fatalf("calls %q, output:\n%s", e.calls(), out)
		}
	})
}

// fakeTool writes an executable shell script named name into dir.
func fakeTool(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
