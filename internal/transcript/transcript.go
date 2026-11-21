// Package transcript writes and reads GoaTTY's transcripts: one file per
// session and sub-session, one tagged entry per shell command or agent turn
// (VISION §3.7, tasks 6.1 and 6.4).
//
//	<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoaTTY" exit="0">
//	<prompt>ls -la</prompt>
//	<result>
//	...
//	</result>
//	</entry>
//
// A file never grows past its size cap: the oldest entries go first.
package transcript

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Entry is one command or agent turn.
type Entry struct {
	N            int
	TS           time.Time
	By           string // "user", "orchestrator", "agent"
	Cwd          string
	Exit         *int // nil when unknown (agent turns, helper panes still running)
	Agent        string
	AgentSession string // the agent's own session id, for resume
	Kind         string // "" a shell command, "agent" a turn, "helper" a helper pane
	Prompt       string
	Result       string
}

// keepLines is how many lines a long result keeps at each end.
const keepLines = 100

// escape keeps a literal closing tag from ending the entry early.
func escape(s string) string {
	s = strings.ReplaceAll(s, "</result>", "&lt;/result>")
	s = strings.ReplaceAll(s, "</prompt>", "&lt;/prompt>")
	s = strings.ReplaceAll(s, "</entry>", "&lt;/entry>")
	return s
}

func unescape(s string) string {
	s = strings.ReplaceAll(s, "&lt;/result>", "</result>")
	s = strings.ReplaceAll(s, "&lt;/prompt>", "</prompt>")
	s = strings.ReplaceAll(s, "&lt;/entry>", "</entry>")
	return s
}

// ansiRe matches escape sequences (CSI, OSC, other ESC sequences).
var ansiRe = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\-_])`)

// StripANSI removes escape sequences and stray control characters, keeping
// tabs and newlines.
func StripANSI(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// truncate keeps the first and last keepLines lines of a long result.
func truncate(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= 2*keepLines {
		return s
	}
	cut := len(lines) - 2*keepLines
	out := append([]string{}, lines[:keepLines]...)
	out = append(out, fmt.Sprintf(`<truncated lines="%d"/>`, cut))
	out = append(out, lines[len(lines)-keepLines:]...)
	return strings.Join(out, "\n")
}

func attr(name, v string) string {
	if v == "" {
		return ""
	}
	v = strings.NewReplacer(`&`, "&amp;", `"`, "&quot;", "<", "&lt;", "\n", " ").Replace(v)
	return " " + name + `="` + v + `"`
}

// Format renders an entry.
func Format(e Entry) string {
	var b strings.Builder
	b.WriteString(`<entry n="` + strconv.Itoa(e.N) + `"`)
	b.WriteString(attr("ts", e.TS.UTC().Format(time.RFC3339)))
	b.WriteString(attr("by", e.By))
	b.WriteString(attr("kind", e.Kind))
	b.WriteString(attr("cwd", e.Cwd))
	if e.Exit != nil {
		b.WriteString(attr("exit", strconv.Itoa(*e.Exit)))
	}
	b.WriteString(attr("agent", e.Agent))
	b.WriteString(attr("agent_session", e.AgentSession))
	b.WriteString(">\n<prompt>")
	b.WriteString(escape(StripANSI(e.Prompt)))
	b.WriteString("</prompt>\n<result>\n")
	res := strings.TrimRight(escape(truncate(StripANSI(e.Result))), "\n")
	if res != "" {
		b.WriteString(res)
		b.WriteString("\n")
	}
	b.WriteString("</result>\n</entry>\n")
	return b.String()
}

// Writer appends entries to one transcript file.
type Writer struct {
	mu      sync.Mutex
	path    string
	maxSize int64
	next    int
	// Redact censors prompts and results before they are written.
	Redact func(string) string
}

// Open opens (or creates) a transcript; maxSize ≤ 0 means no cap.
func Open(path string, maxSize int64) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	w := &Writer{path: path, maxSize: maxSize, next: 1}
	entries, err := ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(entries) > 0 {
		w.next = entries[len(entries)-1].N + 1
	}
	return w, nil
}

// Path is the file's path.
func (w *Writer) Path() string { return w.path }

// Append numbers, censors and writes an entry; the oldest entries are
// dropped when the file would pass its cap.
func (w *Writer) Append(e Entry) (Entry, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e.N = w.next
	if e.TS.IsZero() {
		e.TS = time.Now()
	}
	if w.Redact != nil {
		e.Prompt, e.Result = w.Redact(e.Prompt), w.Redact(e.Result)
		e.Cwd = w.Redact(e.Cwd)
	}
	text := Format(e)
	if w.maxSize > 0 && int64(len(text)) > w.maxSize {
		// One entry alone over the cap: keep its head and tail only.
		e.Result = "<truncated: the entry was bigger than max_size/>"
		text = Format(e)
	}
	old, err := os.ReadFile(w.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return e, err
	}
	if w.maxSize > 0 && int64(len(old)+len(text)) > w.maxSize {
		old = dropOldest(old, w.maxSize-int64(len(text)))
		if err := writeFile(w.path, append(old, text...)); err != nil {
			return e, err
		}
	} else {
		f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return e, err
		}
		_, err = f.WriteString(text)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return e, err
		}
	}
	w.next++
	return e, nil
}

// dropOldest removes whole entries from the front until data fits in room.
func dropOldest(data []byte, room int64) []byte {
	for int64(len(data)) > room {
		i := bytes.Index(data, []byte("</entry>\n"))
		if i < 0 {
			return nil
		}
		data = data[i+len("</entry>\n"):]
	}
	return data
}

// writeFile replaces a file atomically with mode 0600.
func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

var (
	headRe = regexp.MustCompile(`^<entry ([^>]*)>$`)
	attrRe = regexp.MustCompile(`([a-z_]+)="([^"]*)"`)
)

// ReadFile parses a transcript.
func ReadFile(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}

// Parse reads entries from r.
func Parse(r interface{ Read([]byte) (int, error) }) ([]Entry, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var (
		out     []Entry
		cur     *Entry
		section string
		buf     []string
	)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case cur == nil:
			m := headRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			cur = &Entry{}
			for _, a := range attrRe.FindAllStringSubmatch(m[1], -1) {
				v := strings.NewReplacer("&quot;", `"`, "&lt;", "<", "&amp;", "&").Replace(a[2])
				switch a[1] {
				case "n":
					cur.N, _ = strconv.Atoi(v)
				case "ts":
					cur.TS, _ = time.Parse(time.RFC3339, v)
				case "by":
					cur.By = v
				case "kind":
					cur.Kind = v
				case "cwd":
					cur.Cwd = v
				case "exit":
					n, _ := strconv.Atoi(v)
					cur.Exit = &n
				case "agent":
					cur.Agent = v
				case "agent_session":
					cur.AgentSession = v
				}
			}
		case strings.HasPrefix(line, "<prompt>") && section == "":
			p := strings.TrimPrefix(line, "<prompt>")
			if strings.HasSuffix(p, "</prompt>") {
				cur.Prompt = unescape(strings.TrimSuffix(p, "</prompt>"))
			} else {
				section, buf = "prompt", []string{p}
			}
		case section == "prompt":
			if strings.HasSuffix(line, "</prompt>") {
				buf = append(buf, strings.TrimSuffix(line, "</prompt>"))
				cur.Prompt = unescape(strings.Join(buf, "\n"))
				section = ""
			} else {
				buf = append(buf, line)
			}
		case line == "<result>" && section == "":
			section, buf = "result", nil
		case section == "result":
			if line == "</result>" {
				cur.Result = unescape(strings.Join(buf, "\n"))
				section = ""
			} else {
				buf = append(buf, line)
			}
		case line == "</entry>":
			out = append(out, *cur)
			cur = nil
		}
	}
	return out, sc.Err()
}

// Filter keeps entries matching pattern (in the prompt or result, a regular
// expression) and then the last tail ones (tail ≤ 0: all).
func Filter(es []Entry, tail int, pattern string) ([]Entry, error) {
	if pattern != "" {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("grep: %w", err)
		}
		var keep []Entry
		for _, e := range es {
			if re.MatchString(e.Prompt) || re.MatchString(e.Result) {
				keep = append(keep, e)
			}
		}
		es = keep
	}
	if tail > 0 && len(es) > tail {
		es = es[len(es)-tail:]
	}
	return es, nil
}

// Show reads a transcript and returns the chosen entries as text: the last
// tail ones (tail ≤ 0: all) of those matching pattern ("" : all).
func Show(path string, tail int, pattern string) (string, error) {
	es, err := ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	es, err = Filter(es, tail, pattern)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, e := range es {
		b.WriteString(Format(e))
	}
	return b.String(), nil
}
