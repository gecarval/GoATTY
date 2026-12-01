// Package redact censors secrets before text is written to disk or handed
// to an agent (VISION §3.7, task 6.9). A secret becomes «redacted:<name>»,
// the name saying what it was. Three layers run in order:
//
//  1. known values: values of secret-named environment variables, learnt
//     from a session's environment and from the commands that set them, plus
//     GoATTY's MCP token;
//  2. known formats: gitleaks' default rules (GitHub, AWS, Slack, OpenAI and
//     Anthropic keys, private keys, JWTs...);
//  3. command shapes gitleaks doesn't cover: --password=/--token= flags, auth
//     headers, user:password@ in URLs, and NAME=value with a secret name.
package redact

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/zricethezav/gitleaks/v8/detect"
)

// Mark returns the replacement for a secret called name.
func Mark(name string) string { return "«redacted:" + name + "»" }

// Options configure a Redactor ([transcripts.redact]).
type Options struct {
	Enabled  bool
	EnvNames []string // glob patterns of secret env names, like "*TOKEN*"
	Patterns []string // extra regular expressions
	Allow    []string // values never redacted
}

// Redactor censors text. It is safe for concurrent use.
type Redactor struct {
	opt      Options
	patterns []*regexp.Regexp
	allow    map[string]bool

	mu    sync.RWMutex
	known map[string]string // secret value → name
}

// detector is gitleaks' detector, built once: building it is slow.
var (
	detOnce sync.Once
	det     *detect.Detector
	detErr  error
	detMu   sync.Mutex // DetectString is not documented as concurrent-safe
)

func detector() (*detect.Detector, error) {
	detOnce.Do(func() { det, detErr = detect.NewDetectorDefaultConfig() })
	return det, detErr
}

// New returns a redactor.
func New(opt Options) (*Redactor, error) {
	r := &Redactor{opt: opt, allow: map[string]bool{}, known: map[string]string{}}
	for _, p := range opt.Patterns {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil, fmt.Errorf("transcripts.redact.patterns: %q: %w", p, err)
		}
		r.patterns = append(r.patterns, re)
	}
	for _, a := range opt.Allow {
		r.allow[a] = true
	}
	return r, nil
}

// SecretName reports whether an environment variable name looks secret.
func (r *Redactor) SecretName(name string) bool {
	up := strings.ToUpper(name)
	for _, g := range r.opt.EnvNames {
		if ok, _ := path.Match(strings.ToUpper(g), up); ok {
			return true
		}
	}
	return false
}

// minSecret is the shortest value treated as a known secret: shorter ones
// ("1", "on") would censor ordinary text everywhere.
const minSecret = 4

// AddValue makes a value a known secret called name.
func (r *Redactor) AddValue(name, value string) {
	if len(value) < minSecret || r.allow[value] {
		return
	}
	r.mu.Lock()
	r.known[value] = name
	r.mu.Unlock()
}

// AddEnv learns the secret values of an environment (NAME=value lines).
func (r *Redactor) AddEnv(env []string) {
	for _, kv := range env {
		if name, value, ok := strings.Cut(kv, "="); ok && r.SecretName(name) {
			r.AddValue(name, value)
		}
	}
}

// assignRe finds NAME=value in a command line (export, env, or a prefix).
var assignRe = regexp.MustCompile(`(?:^|[\s;&|(])(?:export\s+|declare\s+-x\s+|set\s+-x\s+|setenv\s+)?([A-Za-z_][A-Za-z0-9_]*)=("[^"]*"|'[^']*'|[^\s;&|]+)`)

// Learn remembers the secrets a command sets, so they are censored in later
// output too (echo $GITHUB_TOKEN).
func (r *Redactor) Learn(cmd string) {
	for _, m := range assignRe.FindAllStringSubmatch(cmd, -1) {
		if r.SecretName(m[1]) {
			r.AddValue(m[1], strings.Trim(m[2], `"'`))
		}
	}
}

// shapes are GoATTY's own rules: (regexp, name). The secret is group 1.
var shapes = []struct {
	re   *regexp.Regexp
	name string
}{
	{regexp.MustCompile(`(?i)\bauthorization:\s*(?:bearer|basic|token)\s+([^\s"'\\]+)`), "auth-header"},
	{regexp.MustCompile(`(?i)\b(?:x-api-key|api-key|x-auth-token|cookie|private-token):\s*([^\s"'\\][^"'\\\n]*)`), "auth-header"},
	{regexp.MustCompile(`(?i)\bbearer\s+([A-Za-z0-9._~+/=-]{8,})`), "bearer-token"},
	{regexp.MustCompile(`(?i)--?(?:password|passwd|pass|token|secret|api-key|apikey|access-key|auth)(?:=|\s+)("[^"]*"|'[^']*'|[^\s"']+)`), "password-flag"},
	{regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s:/@]+:([^\s@/]+)@`), "url-password"},
}

// Redact censors text.
func (r *Redactor) Redact(text string) string {
	if r == nil || !r.opt.Enabled || text == "" {
		return text
	}
	// 1. Known values, longest first so a value inside another stays whole.
	r.mu.RLock()
	vals := make([]string, 0, len(r.known))
	names := make(map[string]string, len(r.known))
	for v, n := range r.known {
		vals = append(vals, v)
		names[v] = n
	}
	r.mu.RUnlock()
	sort.Slice(vals, func(i, j int) bool { return len(vals[i]) > len(vals[j]) })
	for _, v := range vals {
		if strings.Contains(text, v) {
			text = strings.ReplaceAll(text, v, Mark(names[v]))
		}
	}

	// 2. Command shapes and secret-named assignments, before gitleaks: a
	// gitleaks mark inside a URL or header would hide its shape.
	for _, s := range shapes {
		text = replaceGroup(text, s.re, s.name, r.allow)
	}
	text = assignRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := assignRe.FindStringSubmatch(m)
		v := strings.Trim(sub[2], `"'`)
		if !r.SecretName(sub[1]) || len(v) < minSecret || strings.Contains(sub[2], "«redacted:") || r.allow[v] {
			return m
		}
		return strings.Replace(m, sub[1]+"="+sub[2], sub[1]+"="+Mark(sub[1]), 1)
	})
	// 3. Known formats.
	if d, err := detector(); err == nil {
		detMu.Lock()
		findings := d.DetectString(text)
		detMu.Unlock()
		for _, f := range findings {
			if f.Secret != "" && !r.allow[f.Secret] && !strings.Contains(f.Secret, "«redacted:") {
				text = strings.ReplaceAll(text, f.Secret, Mark(f.RuleID))
			}
		}
	}

	// 4. Extra patterns.
	for _, re := range r.patterns {
		text = re.ReplaceAllString(text, Mark("pattern"))
	}
	return text
}

// replaceGroup replaces group 1 of every match with a mark.
func replaceGroup(text string, re *regexp.Regexp, name string, allow map[string]bool) string {
	idx := re.FindAllStringSubmatchIndex(text, -1)
	if idx == nil {
		return text
	}
	var b strings.Builder
	last := 0
	for _, m := range idx {
		s, e := m[2], m[3]
		if s < 0 || allow[text[s:e]] || strings.HasPrefix(text[s:e], "«redacted:") {
			continue
		}
		b.WriteString(text[last:s])
		b.WriteString(Mark(name))
		last = e
	}
	b.WriteString(text[last:])
	return b.String()
}
