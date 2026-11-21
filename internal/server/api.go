package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

// This file is the server's API for the MCP tools (VISION §3.4, tasks
// 4.2-4.4). Every method runs its state access on the event loop through
// Call, with a timeout, so an MCP handler never touches a session directly.

// apiTimeout bounds how long an MCP call waits for the event loop.
const apiTimeout = 5 * time.Second

// ask runs fn on the loop for an API call.
func (s *Server) ask(ctx context.Context, fn func()) error {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	return s.Call(ctx, fn)
}

// Caller is who makes an MCP call.
type Caller struct {
	SessionID string
	Name      string
	Kind      session.Kind
	Parent    string // for a specialist: its orchestrator session's id
	PaneID    string
}

// ErrUnknownCaller is returned when a call needs to know its caller and
// carries no GOATTY_SESSION or GOATTY_PANE_ID.
var ErrUnknownCaller = errors.New("unknown caller: pass caller=$GOATTY_SESSION (run the agent inside GoaTTY)")

// ResolveCaller finds the session (or sub-session) a caller string names:
// a session id or name, or a pane id.
func (s *Server) ResolveCaller(ctx context.Context, key string) (Caller, error) {
	if key == "" {
		return Caller{}, ErrUnknownCaller
	}
	var c Caller
	var found bool
	err := s.ask(ctx, func() {
		for _, se := range s.allSessions() {
			if se.meta.ID == key || se.meta.Name == key || se.paneID == key || se.ownsPane(key) {
				c = Caller{SessionID: se.meta.ID, Name: se.meta.Name, Kind: se.meta.Kind, PaneID: se.paneID}
				if se.parent != nil {
					c.Parent = se.parent.meta.ID
				}
				found = true
				return
			}
		}
	})
	if err != nil {
		return Caller{}, err
	}
	if !found {
		return Caller{}, fmt.Errorf("unknown caller %q", key)
	}
	return c, nil
}

// ListSessions returns the session tree.
func (s *Server) ListSessions(ctx context.Context) ([]protocol.SessionInfo, error) {
	var out []protocol.SessionInfo
	err := s.ask(ctx, func() { out = s.list() })
	return out, err
}

// NewSession creates a session running a shell ("" = the default name).
func (s *Server) NewSession(ctx context.Context, name, cwd string) (protocol.SessionInfo, error) {
	var in protocol.SessionInfo
	var cerr error
	err := s.ask(ctx, func() {
		se, err := s.createSession(name, cwd, nil)
		if err != nil {
			cerr = err
			return
		}
		in = s.info(se)
	})
	if err != nil {
		return in, err
	}
	return in, cerr
}

// lookup finds a session, or one of its sub-sessions by name or id. Loop
// only.
func (s *Server) lookup(name, sub string) (*sess, error) {
	se := s.find(name)
	if se == nil {
		return nil, fmt.Errorf("no session %q", name)
	}
	if sub == "" {
		return se, nil
	}
	for _, x := range se.subs {
		if x.meta.Name == sub || x.meta.ID == sub {
			return x, nil
		}
	}
	return nil, fmt.Errorf("session %s has no sub-session %q", se.meta.Name, sub)
}

// viewOf returns what a session's windows show, from the loop.
func (s *Server) viewOf(ctx context.Context, name, sub string) (source, error) {
	var v source
	var lerr error
	err := s.ask(ctx, func() {
		se, err := s.lookup(name, sub)
		if err != nil {
			lerr = err
			return
		}
		v = se.view()
	})
	if err != nil {
		return nil, err
	}
	if lerr != nil {
		return nil, lerr
	}
	if v == nil {
		return nil, fmt.Errorf("session %q has no terminal", name)
	}
	return v, nil
}

// ReadPane returns the last lines of a terminal (scrollback included) as
// plain text, without colours.
func (s *Server) ReadPane(ctx context.Context, name, sub string, lines int) (string, error) {
	if lines <= 0 {
		lines = 50
	}
	lines = min(lines, 5000)
	v, err := s.viewOf(ctx, name, sub)
	if err != nil {
		return "", err
	}
	return s.redactText(lastLines(v, lines)), nil
}

// lastLines returns the last n lines with text, trailing blank rows dropped.
func lastLines(v source, n int) string {
	rows := v.Screen(0).Rows
	total := v.HistoryLen() + rows
	from := max(total-n-rows, 0)
	text := v.Text(input.Pos{Line: from}, input.Pos{Line: total - 1, Col: 1 << 20})
	ls := strings.Split(text, "\n")
	for len(ls) > 0 && strings.TrimSpace(ls[len(ls)-1]) == "" {
		ls = ls[:len(ls)-1]
	}
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

// SendText types text into a terminal as one paste, and presses Enter when
// submit is set. It is not human input: last_touched_at stays.
// by is "agent" or "orchestrator", for the transcript.
func (s *Server) SendText(ctx context.Context, by, name, sub, text string, submit bool) error {
	v, err := s.viewOf(ctx, name, sub)
	if err != nil {
		return err
	}
	_ = s.ask(ctx, func() {
		if se, err := s.lookup(name, sub); err == nil {
			se.lastInputBy = by
			if by == "user" {
				se.inputAt.Store(time.Now().UnixNano())
			}
			if se.agent != "" && submit {
				se.turn = &agentTurn{prompt: text, by: by, at: time.Now()}
			}
		}
	})
	if text != "" {
		if err := v.Paste(text); err != nil {
			return err
		}
	}
	if submit {
		time.Sleep(50 * time.Millisecond) // let the program take the paste first
		return v.Key(input.Key{Code: '\r'})
	}
	return nil
}

// ReadTranscript returns a session's transcript entries, the last tail ones
// or those matching grep (task 6.4). Entries were censored when written.
func (s *Server) ReadTranscript(ctx context.Context, name, sub string, tail int, grep string) (string, error) {
	var path string
	var lerr error
	if err := s.ask(ctx, func() {
		se, err := s.lookup(name, sub)
		if err != nil {
			lerr = err
			return
		}
		path = s.transcriptPath(se)
	}); err != nil {
		return "", err
	}
	if lerr != nil {
		return "", lerr
	}
	return transcript.Show(path, tail, grep)
}
