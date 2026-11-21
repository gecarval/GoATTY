package agents

import (
	"os"
	"path/filepath"
	"testing"
)

var commands = map[string]string{"claude": "claude", "agy": "agy", "pi": "pi", "codex": "codex", "opencode": "opencode"}

func TestDetect(t *testing.T) {
	cases := []struct {
		comm string
		args []string
		want string
	}{
		{"claude", []string{"/opt/claude-code/bin/claude"}, "claude"},
		{"agy", nil, "agy"},
		{"node", []string{"node", "/home/u/.nvm/versions/node/v24/lib/node_modules/.bin/pi"}, "pi"},
		{"node", []string{"node", "/usr/lib/node_modules/@scope/pi-coding-agent/dist/cli.js", "--continue"}, "pi"},
		{"node", []string{"node", "server.js"}, ""},
		{"zsh", []string{"-zsh"}, ""},
		{"nvim", []string{"nvim", "main.go"}, ""},
		{"codex-x86_64-un", nil, "codex"}, // versioned binary, comm cut to 15
		{"codex", nil, "codex"},
	}
	for _, c := range cases {
		if got := Detect(c.comm, c.args, commands); got != c.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", c.comm, c.args, got, c.want)
		}
	}
}

func TestScreenState(t *testing.T) {
	if s := ScreenState("claude", []string{"✻ Thinking… (12s · ↓ 1.2k tokens · esc to interrupt)"}); s != Working {
		t.Errorf("working: %s", s)
	}
	if s := ScreenState("claude", []string{"Do you want to proceed?", "❯ 1. Yes", "  2. No"}); s != Blocked {
		t.Errorf("blocked: %s", s)
	}
	if s := ScreenState("claude", []string{"> ", "? for shortcuts"}); s != Idle {
		t.Errorf("idle: %s", s)
	}
	if s := ScreenState("mystery", nil); s != Unknown {
		t.Errorf("unknown agent: %s", s)
	}
}

func TestClaudeLastTurn(t *testing.T) {
	log := `{"type":"user","message":{"role":"user","content":"first question"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"old answer"}]}}
{"type":"user","message":{"role":"user","content":"add tests for pane.Resize"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hmm"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"I'll read the file."},{"type":"tool_use","name":"Read"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"package pane"}]}}
{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"subagent noise"}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Done: 3 tests added."}]}}
`
	path := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(path, []byte(log), 0o600)
	p, a, err := ClaudeLastTurn(path)
	if err != nil {
		t.Fatal(err)
	}
	if p != "add tests for pane.Resize" || a != "I'll read the file.\n\nDone: 3 tests added." {
		t.Fatalf("prompt %q answer %q", p, a)
	}
}
