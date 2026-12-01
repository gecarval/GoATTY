package transcript_test

import (
	"github.com/gecarval/GoATTY/internal/transcript"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func exit(n int) *int { return &n }

var ts = time.Date(2026, 11, 20, 21, 52, 3, 0, time.UTC)

// TestGoldenEntry is the example from VISION §3.7.
func TestGoldenEntry(t *testing.T) {
	got := transcript.Format(transcript.Entry{N: 17, TS: ts, By: "user", Cwd: "~/Projects/GoATTY", Exit: exit(0), Prompt: "ls -la",
		Result: "drwxr-xr-x  4 kazekura kazekura    4096 Nov 20 21:52 .\ndrwxr-xr-x  9 kazekura kazekura    4096 Nov 18 17:28 ..\n"})
	want := `<entry n="17" ts="2026-11-20T21:52:03Z" by="user" cwd="~/Projects/GoATTY" exit="0">
<prompt>ls -la</prompt>
<result>
drwxr-xr-x  4 kazekura kazekura    4096 Nov 20 21:52 .
drwxr-xr-x  9 kazekura kazekura    4096 Nov 18 17:28 ..
</result>
</entry>
`
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEscapingAnsiAndRoundTrip(t *testing.T) {
	e := transcript.Entry{N: 1, TS: ts, By: "agent", Kind: "agent", Agent: "claude", AgentSession: "abc-123",
		Prompt: "write </prompt> tags", Result: "\x1b[1;31mred\x1b[0m and </result> inside\nline 2"}
	text := transcript.Format(e)
	if strings.Contains(text, "\x1b") || strings.Count(text, "</result>") != 1 {
		t.Fatalf("not escaped:\n%s", text)
	}
	back, err := transcript.Parse(strings.NewReader(text))
	if err != nil || len(back) != 1 {
		t.Fatalf("parse: %v %d", err, len(back))
	}
	if back[0].Result != "red and </result> inside\nline 2" || back[0].Prompt != e.Prompt || back[0].AgentSession != "abc-123" {
		t.Fatalf("round trip: %+v", back[0])
	}
}

func TestTruncation(t *testing.T) {
	var lines []string
	for i := range 1000 {
		lines = append(lines, "line "+string(rune('a'+i%26)))
	}
	text := transcript.Format(transcript.Entry{N: 1, TS: ts, Result: strings.Join(lines, "\n")})
	if !strings.Contains(text, `<truncated lines="800"/>`) || strings.Count(text, "\n") > 210 {
		t.Fatalf("not truncated: %d lines", strings.Count(text, "\n"))
	}
}

func TestCapDropsOldest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "transcript.log")
	w, err := transcript.Open(path, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 200 {
		if _, err := w.Append(transcript.Entry{By: "user", Prompt: "echo " + strings.Repeat("x", i%50), Result: "out", Exit: exit(0)}); err != nil {
			t.Fatal(err)
		}
		fi, _ := os.Stat(path)
		if fi.Size() > 2048 {
			t.Fatalf("after %d entries the file is %d bytes", i+1, fi.Size())
		}
	}
	es, _ := transcript.ReadFile(path)
	if len(es) == 0 || es[len(es)-1].N != 200 || es[0].N == 1 {
		t.Fatalf("entries %d..%d", es[0].N, es[len(es)-1].N)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	// Reopening continues the numbering.
	w2, _ := transcript.Open(path, 2048)
	e, _ := w2.Append(transcript.Entry{Prompt: "next"})
	if e.N != 201 {
		t.Fatalf("next n = %d", e.N)
	}
}

func TestRedactAndFilter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.log")
	w, _ := transcript.Open(path, 0)
	w.Redact = func(s string) string { return strings.ReplaceAll(s, "SECRET", "«redacted:x»") }
	w.Append(transcript.Entry{Prompt: "go test ./...", Result: "ok"})
	w.Append(transcript.Entry{Prompt: "echo SECRET", Result: "SECRET"})
	w.Append(transcript.Entry{Prompt: "go vet", Result: "fine"})
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "SECRET") {
		t.Fatal("secret written")
	}
	es, _ := transcript.ReadFile(path)
	got, _ := transcript.Filter(es, 1, "^go ")
	if len(got) != 1 || got[0].Prompt != "go vet" {
		t.Fatalf("filter: %+v", got)
	}
}
