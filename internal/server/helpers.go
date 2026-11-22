package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrAgentInHelper is the error for agents in helper panes (VISION §3.6).
var ErrAgentInHelper = errors.New("agents can't run in helper panes")

// wrappers are words that run the next word as the real command.
var wrappers = map[string]bool{"sudo": true, "doas": true, "env": true, "exec": true, "nohup": true,
	"command": true, "time": true, "nice": true, "npx": true, "bunx": true, "node": true, "python3": true}

// commandName returns the program a shell command line runs: its first word
// after VAR=value assignments and wrappers such as sudo or env.
func commandName(cmd string) string {
	for _, w := range strings.Fields(cmd) {
		if strings.HasPrefix(w, "-") || strings.Contains(w, "=") && !strings.Contains(w, "/") {
			continue
		}
		base := filepath.Base(w)
		if wrappers[base] {
			continue
		}
		return base
	}
	return ""
}

// isAgentCommand reports whether a command line starts an agent.
func (s *Server) isAgentCommand(cmd string) (string, bool) {
	name := commandName(cmd)
	if name == "" {
		return "", false
	}
	for agent, a := range s.cfg.Agents {
		if name == agent || name == filepath.Base(strings.Fields(a.Command + " x")[0]) {
			return agent, true
		}
	}
	return "", false
}

// openHelper opens a helper pane in a session running command (a shell when
// empty), for reason, opened by by. Loop only.
func (s *Server) openHelper(se *sess, command, reason, by string) (*helper, error) {
	if se.lay == nil {
		return nil, errors.New("this session has no terminal")
	}
	if command != "" {
		if _, ok := s.isAgentCommand(command); ok {
			return nil, ErrAgentInHelper
		}
	}
	if hs := se.lay.helperList(); s.cfg.Window.MaxHelpers > 0 && len(hs) >= s.cfg.Window.MaxHelpers {
		// At [window] max_helpers: yours focuses the last one, an agent waits.
		if by == "you" {
			se.lay.focusHelper()
			se.kick()
			return hs[len(hs)-1], nil
		}
		return nil, fmt.Errorf("%s has %d helper pane(s) open, the most ([window] max_helpers): close one first", se.meta.Name, len(hs))
	}
	var argv []string
	if command != "" {
		argv = []string{"/bin/sh", "-c", command}
	}
	cwd := se.meta.Cwd
	if pr, err := se.main.Foreground(); err == nil && pr.Cwd != "" {
		cwd = pr.Cwd
	}
	h := &helper{command: command, reason: reason, by: by, done: make(chan helperResult, 1)}
	p, id, err := s.startPane(se, argv, cwd, 80, 5, false, func(id string, code int) { s.helperExited(se, id, code) })
	if err != nil {
		return nil, err
	}
	h.pane, h.id = p, id
	se.lay.addHelper(h)
	se.kick()
	s.log.Printf("session %s: helper pane %s opened by %s: %q", se.meta.Name, id, by, command)
	if by != "you" {
		what := command
		if reason != "" {
			what = reason + " (" + command + ")"
		}
		s.notify("GoaTTY · "+se.meta.Name, "type into the helper pane: "+what)
	}
	return h, nil
}

// helperExited closes a helper pane whose program ended and hands its exit
// code and last lines to whoever waits on it. Loop only.
func (s *Server) helperExited(se *sess, id string, code int) {
	if se.lay == nil {
		return
	}
	h := se.lay.removeHelper(id)
	if h == nil {
		return
	}
	s.log.Printf("session %s: helper pane %s exited with %d", se.meta.Name, id, code)
	s.recordHelper(se, h, code)
	if s.hooks.HelperDone != nil {
		s.hooks.HelperDone(se.meta.ID, h.command, h.by, code)
	}
	h.done <- helperResult{code: code, tail: tailOf(h.pane, 20)}
	se.kick()
}

// paneAction carries out a window's pane shortcut. Loop only.
func (s *Server) paneAction(se *sess, name string) error {
	switch name {
	case "open_helper_pane":
		_, err := s.openHelper(se, "", "", "you")
		return err
	case "close_helper_pane":
		h := se.lay.focusedHelper()
		if h == nil {
			return errors.New("no helper pane is focused")
		}
		h.pane.Close()
		return nil
	case "next_pane":
		se.lay.cycle(+1)
	case "previous_pane":
		se.lay.cycle(-1)
	default:
		return fmt.Errorf("%s: not available yet", strings.ReplaceAll(name, "_", " "))
	}
	se.kick()
	return nil
}

// InputResult is what open_input_pane returns.
type InputResult struct {
	ExitCode  int    `json:"exit_code"`
	LastLines string `json:"last_lines"`
}

// OpenInputPane opens a helper pane in the caller's session running command,
// notifies the person, and waits for the command to finish (task 5.2).
func (s *Server) OpenInputPane(ctx context.Context, callerKey, command, reason string) (InputResult, error) {
	if strings.TrimSpace(command) == "" {
		return InputResult{}, errors.New("command is empty")
	}
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return InputResult{}, err
	}
	var h *helper
	var oerr error
	if err := s.ask(ctx, func() {
		se := s.find(caller.SessionID)
		if se == nil {
			oerr = fmt.Errorf("no session %q", caller.SessionID)
			return
		}
		h, oerr = s.openHelper(se, command, reason, caller.Name)
	}); err != nil {
		return InputResult{}, err
	}
	if oerr != nil {
		return InputResult{}, oerr
	}
	select {
	case r := <-h.done:
		return InputResult{ExitCode: r.code, LastLines: s.redactText(r.tail)}, nil
	case <-ctx.Done():
		h.pane.Close() // the agent gave up: don't leave the prompt open
		return InputResult{}, ctx.Err()
	}
}

// focusHelper focuses the helper pane.
func (l *layout) focusHelper() {
	l.mu.Lock()
	if len(l.helpers) > 0 {
		l.focus = len(l.helpers)
	}
	l.mu.Unlock()
}
