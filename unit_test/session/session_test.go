package session_test

import (
	"github.com/gecarval/GoATTY/internal/session"
	"testing"
	"time"
)

func TestLetters(t *testing.T) {
	for n, want := range map[int]string{0: "A", 1: "B", 25: "Z", 26: "AA", 27: "AB", 51: "AZ", 52: "BA", 701: "ZZ", 702: "AAA"} {
		if got := session.LetterName(n); got != want {
			t.Errorf("LetterName(%d) = %s, want %s", n, got, want)
		}
	}
	if got := session.NextLetter([]string{"A", "C"}); got != "B" {
		t.Errorf("NextLetter = %s, want B", got)
	}
	if got := session.DefaultName(session.NextLetter([]string{"A"})); got != "B1" {
		t.Errorf("second session's default = %s, want B1", got)
	}
}

func TestSubNames(t *testing.T) {
	if got := session.NextSubName("A", []string{"A1", "api", "A2"}); got != "A3" {
		t.Errorf("NextSubName = %s, want A3", got)
	}
}

func TestValidName(t *testing.T) {
	for name, ok := range map[string]bool{"api-work": true, "B1": true, "": false, " x": false, "a/b": false, "a\x1bb": false} {
		if session.ValidName(name) != ok {
			t.Errorf("ValidName(%q) = %v", name, !ok)
		}
	}
}

func TestPickAuto(t *testing.T) {
	t0 := time.Date(2026, 11, 21, 10, 0, 0, 0, time.UTC)
	a := &session.Meta{Name: "A1", LastTouched: t0.Add(3 * time.Minute)}
	b := &session.Meta{Name: "B1", LastTouched: t0.Add(2 * time.Minute)}
	c := &session.Meta{Name: "C1", LastTouched: t0.Add(time.Minute)}
	sub := &session.Meta{Name: "A2", Kind: session.Specialist, LastTouched: t0.Add(time.Hour)}

	if got := session.PickAuto([]session.Candidate{{Meta: c}, {Meta: a, Attached: true}, {Meta: b}, {Meta: sub}}); got != b {
		t.Fatalf("picked %v, want B1 (last touched, unattached)", got)
	}
	if got := session.PickAuto([]session.Candidate{{Meta: a, Attached: true}}); got != nil {
		t.Fatalf("picked %v, want none", got)
	}
}

func TestByLastTouched(t *testing.T) {
	t0 := time.Now()
	ms := []*session.Meta{{Name: "old", LastTouched: t0}, {Name: "new", LastTouched: t0.Add(time.Second)}}
	session.ByLastTouched(ms)
	if ms[0].Name != "new" {
		t.Fatalf("order %s, %s", ms[0].Name, ms[1].Name)
	}
}

func TestAgo(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{10 * time.Second: "just now", 2 * time.Minute: "2 min ago", 3 * time.Hour: "3 h ago", 50 * time.Hour: "2 d ago"} {
		if got := session.Ago(now.Add(-d), now); got != want {
			t.Errorf("Ago(%v) = %s, want %s", d, got, want)
		}
	}
}
