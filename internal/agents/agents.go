// Package agents knows the coding agents GoaTTY supports (VISION §3.8):
// recognising one in a terminal, reading its state from the screen when its
// integration is missing, and reading its answers from its own log.
package agents

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// States an agent can be in.
const (
	Working = "working"
	Idle    = "idle"
	Blocked = "blocked"
	Done    = "done"
	Unknown = "unknown"
)

// interpreters run an agent's launcher: the agent shows up in the command
// line, not in the process name.
var interpreters = map[string]bool{"node": true, "bun": true, "deno": true, "python3": true, "python": true}

// Detect returns the agent a foreground process is, from its name or (as a
// last resort, for interpreters) its command line; "" when it is none.
// commands maps agent names to the command each starts with.
func Detect(comm string, args []string, commands map[string]string) string {
	byName := map[string]string{}
	for agent, cmd := range commands {
		byName[agent] = agent
		if f := strings.Fields(cmd); len(f) > 0 {
			byName[filepath.Base(f[0])] = agent
		}
	}
	if a, ok := byName[comm]; ok {
		return a
	}
	// /proc comm is cut to 15 characters; versioned binaries ("claude-2.1")
	// still start with the name.
	for name, a := range byName {
		if strings.HasPrefix(comm, name+"-") || strings.HasPrefix(comm, name+".") {
			return a
		}
	}
	if !interpreters[comm] && !(len(args) > 0 && interpreters[filepath.Base(args[0])]) {
		return ""
	}
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		base := filepath.Base(arg)
		base = strings.TrimSuffix(strings.TrimSuffix(base, ".js"), ".mjs")
		if a, ok := byName[base]; ok {
			return a
		}
		// .../node_modules/@scope/pi-coding-agent/dist/cli.js
		for name, a := range byName {
			if strings.Contains(arg, "/node_modules/.bin/"+name) || strings.Contains(arg, "/"+name+"-coding-agent/") ||
				strings.Contains(arg, "/@anthropic-ai/claude-code/") && a == "claude" {
				return a
			}
		}
	}
	return ""
}

// choiceRe and ynRe recognise a question waiting for an answer: a numbered
// option under a cursor (❯ 1. Yes) or a [y/n] at the end of a line. Like
// herdr, GoaTTY only calls an agent blocked when it sees such a UI at the
// bottom of the screen; words such as "allow" in an answer don't count.
var (
	choiceRe = regexp.MustCompile(`^\s*[❯›>▶]\s*1[.)]\s+\S`)
	ynRe     = regexp.MustCompile(`(?i)[\[(]y/n[\])]\s*[:?]?\s*$`)
)

// hasChoice reports whether the lines show a question waiting for an answer.
func hasChoice(lines []string) bool {
	for _, l := range lines {
		if choiceRe.MatchString(l) || ynRe.MatchString(strings.TrimRight(l, " ")) {
			return true
		}
	}
	return false
}

// startupRe matches the questions agents ask before they take any work:
// trusting the folder, first-run setup, a login.
var startupRe = regexp.MustCompile(`(?i)do you trust|trust (this|the) (folder|directory|workspace|files|project)|` +
	`(security|safety) (check|warning)|choose (a|the) (theme|text style)|select login method|log ?in to continue`)

// StartupPrompt returns the line of a question an agent asks before it can
// start (a folder trust prompt, a login), or "" when there is none. lines
// are the bottom rows of the screen; the question must come with choices.
func StartupPrompt(lines []string) string {
	if !hasChoice(lines) {
		return ""
	}
	for _, l := range lines {
		if startupRe.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// trustRe is the folder trust question in particular.
var trustRe = regexp.MustCompile(`(?i)do you trust|trust (this|the) (folder|directory|workspace|files|project)`)

// TrustAnswer returns the keys that accept an agent's folder trust question
// on screen ("" when there is none): Enter when the cursor is already on the
// yes option, else 1, the first option, which is yes in every agent seen.
func TrustAnswer(lines []string) string {
	q := StartupPrompt(lines)
	if q == "" || !trustRe.MatchString(q) {
		return ""
	}
	for _, l := range lines {
		if choiceRe.MatchString(l) {
			if strings.Contains(strings.ToLower(l), "yes") || strings.Contains(strings.ToLower(l), "trust") {
				return "\r"
			}
			return "1"
		}
	}
	return "1"
}

// workingRe shows an agent busy with a turn, per agent.
var workingRe = map[string]*regexp.Regexp{
	"claude":   regexp.MustCompile(`(?i)esc to interrupt|\(\d+s · .*tokens`),
	"codex":    regexp.MustCompile(`(?i)esc to interrupt`),
	"agy":      regexp.MustCompile(`(?i)esc to (interrupt|cancel)`),
	"pi":       regexp.MustCompile(`(?i)esc to (interrupt|abort)`),
	"opencode": regexp.MustCompile(`(?i)esc to interrupt`),
}

// ScreenState guesses an agent's state from the bottom rows of its screen:
// blocked on a question, working, or idle. It is the fallback for agents
// whose integration isn't installed.
func ScreenState(agent string, lines []string) string {
	if hasChoice(lines) {
		return Blocked
	}
	re, ok := workingRe[agent]
	if !ok {
		return Unknown
	}
	if re.MatchString(strings.Join(lines, "\n")) {
		return Working
	}
	return Idle
}

// IdleNotice reports a hook notification that only says the agent waits for
// the next prompt (Claude Code sends one after a minute idle): that is idle,
// not blocked.
func IdleNotice(message string) bool {
	m := strings.ToLower(message)
	return strings.Contains(m, "waiting for your input") || strings.Contains(m, "waiting for input")
}

// claudeLine is one line of a Claude Code conversation log (JSONL).
type claudeLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	SessionID   string `json:"sessionId"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type claudeBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// ClaudeLastTurn reads a Claude Code conversation log and returns the last
// prompt the person sent and the assistant's text answer to it (every text
// block after the prompt, tool calls left out).
func ClaudeLastTurn(path string) (prompt, answer string, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var texts []string
	for sc.Scan() {
		var l claudeLine
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.IsSidechain {
			continue
		}
		switch l.Type {
		case "user":
			var s string
			if json.Unmarshal(l.Message.Content, &s) == nil {
				prompt, texts = s, nil
				continue
			}
			var blocks []claudeBlock
			if json.Unmarshal(l.Message.Content, &blocks) == nil && len(blocks) > 0 && blocks[0].Type == "text" {
				prompt, texts = blocks[0].Text, nil
			}
		case "assistant":
			var blocks []claudeBlock
			if json.Unmarshal(l.Message.Content, &blocks) == nil {
				for _, b := range blocks {
					if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
						texts = append(texts, b.Text)
					}
				}
			}
		}
	}
	return prompt, strings.Join(texts, "\n\n"), sc.Err()
}
