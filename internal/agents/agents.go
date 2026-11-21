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

// screenRule maps a screen pattern to a state.
type screenRule struct {
	re    *regexp.Regexp
	state string
}

// screenRules read an agent's state off its screen, first match wins. They
// are a fallback for agents whose integration isn't installed.
var screenRules = map[string][]screenRule{
	"claude": {
		{regexp.MustCompile(`Do you want to (proceed|make this edit|create|run)|❯ 1\. Yes|Allow .* to `), Blocked},
		{regexp.MustCompile(`(?i)esc to interrupt|\(\d+s · .*tokens`), Working},
	},
	"codex": {
		{regexp.MustCompile(`(?i)allow command\?|approve|\[y/n\]`), Blocked},
		{regexp.MustCompile(`(?i)esc to interrupt|working`), Working},
	},
	"agy": {
		{regexp.MustCompile(`(?i)allow|approve|\[y/n\]`), Blocked},
		{regexp.MustCompile(`(?i)esc to (interrupt|cancel)|thinking`), Working},
	},
	"pi": {
		{regexp.MustCompile(`(?i)\[y/n\]|approve`), Blocked},
		{regexp.MustCompile(`(?i)esc to (interrupt|abort)|working`), Working},
	},
	"opencode": {
		{regexp.MustCompile(`(?i)permission|approve|\[y/n\]`), Blocked},
		{regexp.MustCompile(`(?i)esc to interrupt|working`), Working},
	},
}

// startupRe matches the questions agents ask before they take any work:
// trusting the folder, first-run setup, a login. Every agent has some.
var startupRe = regexp.MustCompile(`(?i)do you trust|trust (this|the) (folder|directory|workspace|files|project)|` +
	`(security|safety) (check|warning)|yes, (i trust|proceed)|no, exit|choose (a|the) (theme|text style)|` +
	`select login method|log ?in to continue|press enter to continue`)

// StartupPrompt returns the line of a question an agent asks before it can
// start (a folder trust prompt, a login), or "" when there is none.
func StartupPrompt(lines []string) string {
	for _, l := range lines {
		if startupRe.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

// ScreenState guesses an agent's state from the last lines of its screen:
// blocked on a prompt, working, or idle.
func ScreenState(agent string, lines []string) string {
	if StartupPrompt(lines) != "" {
		return Blocked
	}
	text := strings.Join(lines, "\n")
	for _, r := range screenRules[agent] {
		if r.re.MatchString(text) {
			return r.state
		}
	}
	if _, ok := screenRules[agent]; ok {
		return Idle
	}
	return Unknown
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
