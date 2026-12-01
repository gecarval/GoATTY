// Package session holds what GoATTY knows about a session apart from its
// running terminals: names and letters, kinds, timestamps and the order the
// picker and auto mode use (VISION §2, task 3.1). It has no goroutines and
// no I/O, so the rules are easy to test.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind is what a session is.
type Kind string

// Session kinds.
const (
	Free         Kind = "free"         // a shell, an editor or a free agent
	Orchestrator Kind = "orchestrator" // its agent may spawn specialists
	Specialist   Kind = "specialist"   // a sub-session running one specialist
)

// Meta is a session's or sub-session's saved details.
type Meta struct {
	ID          string    `json:"id"`
	Letter      string    `json:"letter"`
	Name        string    `json:"name"`
	Kind        Kind      `json:"kind"`
	Parent      string    `json:"parent,omitempty"`     // sub-sessions: the parent's ID
	Specialist  string    `json:"specialist,omitempty"` // sub-sessions: the profile name
	CreatedAt   time.Time `json:"created_at"`
	LastTouched time.Time `json:"last_touched_at"`
	Cwd         string    `json:"cwd,omitempty"`
	Workspace   int       `json:"workspace,omitempty"`
	FontSize    float64   `json:"font_size,omitempty"`
}

// NewID returns a random session id.
func NewID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "s-" + hex.EncodeToString(b[:])
}

// LetterName returns the n-th letter name: 0 → A, 25 → Z, 26 → AA, 27 → AB.
func LetterName(n int) string {
	var b []byte
	for n++; n > 0; n = (n - 1) / 26 {
		b = append([]byte{byte('A' + (n-1)%26)}, b...)
	}
	return string(b)
}

// NextLetter returns the first letter name not in used.
func NextLetter(used []string) string {
	for n := 0; ; n++ {
		if l := LetterName(n); !slices.Contains(used, l) {
			return l
		}
	}
}

// DefaultName is a new session's suggested name: its letter and 1.
func DefaultName(letter string) string { return letter + "1" }

// NextSubName returns the next sub-session name of a letter: A2, A3, ...,
// skipping names already used.
func NextSubName(letter string, used []string) string {
	for n := 2; ; n++ {
		if name := letter + strconv.Itoa(n); !slices.Contains(used, name) {
			return name
		}
	}
}

// ValidName checks a name typed for a session.
func ValidName(name string) bool {
	if name == "" || len(name) > 64 || strings.TrimSpace(name) != name {
		return false
	}
	for _, r := range name {
		if r < ' ' || r == '/' || r == 0x7f {
			return false
		}
	}
	return true
}

// Touch records human input (keys, pastes, Enter) at t.
func (m *Meta) Touch(t time.Time) { m.LastTouched = t }

// ByLastTouched sorts most recently touched first; ties go to the newest.
func ByLastTouched(ms []*Meta) {
	slices.SortStableFunc(ms, func(a, b *Meta) int {
		if c := b.LastTouched.Compare(a.LastTouched); c != 0 {
			return c
		}
		return b.CreatedAt.Compare(a.CreatedAt)
	})
}

// Candidate is a session as auto mode sees it.
type Candidate struct {
	Meta     *Meta
	Attached bool // shown in a window
}

// PickAuto returns the session `goatty --auto` resumes: the most recently
// touched one that no window shows, or nil to create a new one (task 3.3).
func PickAuto(cs []Candidate) *Meta {
	var best *Meta
	for _, c := range cs {
		if c.Attached || c.Meta.Kind == Specialist {
			continue
		}
		if best == nil || c.Meta.LastTouched.After(best.LastTouched) ||
			c.Meta.LastTouched.Equal(best.LastTouched) && c.Meta.CreatedAt.After(best.CreatedAt) {
			best = c.Meta
		}
	}
	return best
}

// Ago is a short relative time for the picker and `goatty ls`.
func Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case t.IsZero():
		return "never"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + " min ago"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + " h ago"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + " d ago"
	}
}
