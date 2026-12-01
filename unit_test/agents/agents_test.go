package agents_test

import (
	"github.com/gecarval/GoATTY/internal/agents"
	"os"
	"path/filepath"
	"strings"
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
		if got := agents.Detect(c.comm, c.args, commands); got != c.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", c.comm, c.args, got, c.want)
		}
	}
}

func TestScreenState(t *testing.T) {
	if s := agents.ScreenState("claude", []string{"✻ Thinking… (12s · ↓ 1.2k tokens · esc to interrupt)"}); s != agents.Working {
		t.Errorf("working: %s", s)
	}
	if s := agents.ScreenState("claude", []string{"Do you want to proceed?", "❯ 1. Yes", "  2. No"}); s != agents.Blocked {
		t.Errorf("blocked: %s", s)
	}
	if s := agents.ScreenState("claude", []string{"> ", "? for shortcuts"}); s != agents.Idle {
		t.Errorf("idle: %s", s)
	}
	if s := agents.ScreenState("mystery", nil); s != agents.Unknown {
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
	p, a, err := agents.ClaudeLastTurn(path)
	if err != nil {
		t.Fatal(err)
	}
	if p != "add tests for pane.Resize" || a != "I'll read the file.\n\nDone: 3 tests added." {
		t.Fatalf("prompt %q answer %q", p, a)
	}
}

// TestAnswerTextIsNotBlocked is the screen from the bug report: Claude idle
// at its prompt, with "No, exit" and "Do you trust" in its own answer.
func TestAnswerTextIsNotBlocked(t *testing.T) {
	screen := []string{
		`- What failed: Claude Code in B2 opened on the "Do you trust /home/kazekura?" safety prompt.`,
		`  The cursor was on "No, exit", the session exited with code 1.`,
		`1. Open claude once in ~ yourself and choose "Yes, I trust this folder", or`,
		`✻ Crunched for 19s · done Saturday 10:30 PM`,
		`────────────────────────────────`,
		`❯ `,
		`────────────────────────────────`,
		`  ⏵⏵ auto mode on (shift+tab to cycle)`,
	}
	if s := agents.ScreenState("claude", screen); s != agents.Idle {
		t.Fatalf("state %s, want idle", s)
	}
	if q := agents.StartupPrompt(screen); q != "" {
		t.Fatalf("startup prompt %q", q)
	}
}

func TestTrustPromptIsStartup(t *testing.T) {
	screen := []string{"Do you trust the files in this folder?", "/home/kazekura", "", "❯ 1. Yes, I trust this folder", "  2. No, exit"}
	if q := agents.StartupPrompt(screen); q != "Do you trust the files in this folder?" {
		t.Fatalf("startup %q", q)
	}
	if agents.ScreenState("codex", []string{"Run rm -rf build? [y/N]"}) != agents.Blocked {
		t.Fatal("[y/N] not blocked")
	}
}

func TestIdleNotice(t *testing.T) {
	if !agents.IdleNotice("Claude is waiting for your input") || agents.IdleNotice("Claude needs your permission to use Bash") {
		t.Fatal("idle notice")
	}
}

// claudeTrust is Claude Code's folder trust dialog as it shows on screen.
var claudeTrust = []string{
	"Accessing workspace:",
	"",
	"/home/kazekura",
	"",
	"Quick safety check: Is this a project you created or one you trust? (Like your own code, a",
	"well-known open source project, or work from your team). If not, take a moment to review",
	"what's in this folder first.",
	"",
	"Claude Code'll be able to read, edit, and execute files here.",
	"",
	"Security guide",
	"",
	"❯ No, exit",
	"  Yes, I trust this folder",
	"",
	"Enter to confirm · Esc to cancel",
}

func TestTrustAnswer(t *testing.T) {
	if q := agents.StartupPrompt(claudeTrust); q == "" {
		t.Fatal("Claude Code's trust dialog not recognised")
	}
	if agents.ScreenState("claude", claudeTrust) != agents.Blocked {
		t.Fatal("the trust dialog is not blocked")
	}
	if k := strings.Join(agents.TrustAnswer(claudeTrust), " "); k != "down enter" {
		t.Fatalf("keys %q, want down enter (the cursor starts on No)", k)
	}
	yesFirst := []string{"Do you trust the files in this folder?", "❯ 1. Yes, I trust this folder", "  2. No, exit"}
	if k := strings.Join(agents.TrustAnswer(yesFirst), " "); k != "enter" {
		t.Fatalf("cursor on yes: %q", k)
	}
	if k := agents.TrustAnswer([]string{"Select login method:", "❯ 1. Claude account"}); k != nil {
		t.Fatalf("a login is no trust question: %q", k)
	}
	// Claude's input box with text typed is not a question.
	box := []string{"────", "❯ I trusted ~, spawn it again", "────", "  ⏵⏵ auto mode on (shift+tab to cycle)"}
	if agents.ScreenState("claude", box) != agents.Idle {
		t.Fatal("the input box read as a question")
	}
}
