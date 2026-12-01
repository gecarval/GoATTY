package redact_test

import (
	"github.com/gecarval/GoaTTY/internal/redact"
	"strings"
	"testing"
)

func newTest(t *testing.T) *redact.Redactor {
	t.Helper()
	r, err := redact.New(redact.Options{Enabled: true,
		EnvNames: []string{"*TOKEN*", "*SECRET*", "*KEY*", "*PASSWORD*", "*PASSWD*", "*CREDENTIAL*", "*AUTH*", "*COOKIE*"}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A made-up GitHub token in the real format, split so secret scanners don't
// flag this file.
const ghp = "ghp_" + "R8mQ2xLp7KdV4nZt9" + "WcY1hBs6FjU3eGa5oNi"

func TestTask69Cases(t *testing.T) {
	r := newTest(t)
	cmd := "export GITHUB_TOKEN=" + ghp + "; echo $GITHUB_TOKEN"
	r.Learn(cmd)
	for _, in := range []string{
		cmd,
		ghp, // the echo's output
		`curl -H "Authorization: Bearer abc.def-123" https://api.example.com`,
		"git clone https://user:hunter2pass@example.com/repo.git",
		"mysql --password=s3cretpw -u root",
		"API_KEY=zzzzzzzz ./run",
	} {
		out := r.Redact(in)
		for _, secret := range []string{ghp, "abc.def-123", "hunter2pass", "s3cretpw", "zzzzzzzz"} {
			if strings.Contains(out, secret) {
				t.Errorf("%q kept %q: %q", in, secret, out)
			}
		}
		if !strings.Contains(out, "«redacted:") {
			t.Errorf("%q: nothing marked: %q", in, out)
		}
	}
	if got := r.Redact(ghp); got != redact.Mark("GITHUB_TOKEN") {
		t.Errorf("known value: %q", got)
	}
}

func TestGitleaksFormatWithoutName(t *testing.T) {
	r := newTest(t)
	if got := r.Redact("token is " + ghp); !strings.Contains(got, "«redacted:github-pat»") {
		t.Fatalf("gitleaks rule: %q", got)
	}
}

func TestEnvAndAllow(t *testing.T) {
	r, _ := redact.New(redact.Options{Enabled: true, EnvNames: []string{"*TOKEN*"}, Allow: []string{"public-value"}})
	r.AddEnv([]string{"MY_TOKEN=supersecretvalue", "HOME=/home/x", "OTHER_TOKEN=public-value"})
	if got := r.Redact("x supersecretvalue y /home/x public-value"); got != "x «redacted:MY_TOKEN» y /home/x public-value" {
		t.Fatalf("env: %q", got)
	}
}

func TestOrdinaryTextUntouched(t *testing.T) {
	r := newTest(t)
	for _, s := range []string{"ls -la", "go test ./...", "PATH=/usr/bin make", "echo hello world", "KEYBOARD=us"} {
		if got := r.Redact(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestDisabledAndPatterns(t *testing.T) {
	off, _ := redact.New(redact.Options{Enabled: false})
	if off.Redact("--password=x1234") != "--password=x1234" {
		t.Fatal("disabled redactor changed text")
	}
	if _, err := redact.New(redact.Options{Patterns: []string{"("}}); err == nil {
		t.Fatal("bad pattern accepted")
	}
	r, _ := redact.New(redact.Options{Enabled: true, Patterns: []string{`ACME-[0-9]{6}`}})
	if got := r.Redact("id ACME-123456"); got != "id «redacted:pattern»" {
		t.Fatalf("pattern: %q", got)
	}
}
