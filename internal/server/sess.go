package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/shellinteg"
	"github.com/gecarval/GoaTTY/internal/skills"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

// source is what a window shows and types into: a pane, or a session's
// layout of panes.
type source interface {
	Screen(scroll int) *grid.Screen
	HistoryLen() int
	Text(a, b input.Pos) string
	Key(k input.Key) error
	Paste(text string) error
	Mouse(m input.Mouse) (bool, error)
	Resize(cols, rows int) error
}

// sess is a running session or sub-session. Its fields belong to the loop,
// except watchers, read by the panes' reader goroutines.
type sess struct {
	meta    session.Meta
	main    *pane.Pane
	lay     *layout // main plus helper panes: what windows show
	paneID  string
	parent  *sess
	subs    []*sess
	clients map[*client]struct{}

	// watchers is a copy of clients for the PTY reader goroutines, which
	// tell windows to redraw without going through the loop.
	watchers atomic.Pointer[[]*client]

	state        string // agent state: working, idle, blocked, done, unknown
	agent        string // agent name when one runs
	agentSession string // the agent's own session id, for resume
	ended        bool

	// Transcript (scribe.go).
	tw          *transcript.Writer
	pend        *pendingCmd // a shell command between its C and D marks
	privCmd     string      // the command line zsh reported before C
	turn        *agentTurn  // an agent turn in progress
	typed       []rune      // what was typed to the agent since the last Enter
	lastInputBy string      // "user", "agent" or "orchestrator"
	hookAt      time.Time   // the last state report from an integration
	agentLog    string      // the agent's conversation log, from its hook
	hooked      bool        // its integration reports states: the screen is not read

	// Orchestration (orch.go).
	startedByGoatty bool              // GoaTTY started its agent: never ask about it
	skills          []string          // a specialist's skills
	profile         skills.Specialist // a specialist's profile
	task            string            // a specialist's first task
	choosing        bool              // waiting for the person to pick skills
	starting        bool              // its agent isn't ready for its first task yet
	inputAt         atomic.Int64      // unix nanoseconds of the last input a person typed
	report          *report           // a specialist's last report

	// Persistence (persist.go).
	saveTimer *time.Timer
	sleeping  *saved       // saved before a reboot and not running yet
	fg        pane.Process // the program in front, for the relaunch policy
}

// panes returns every pane of the session itself, helpers included (not of
// its subs).
func (se *sess) panes() []*pane.Pane {
	if se.main == nil {
		return nil
	}
	ps := []*pane.Pane{se.main}
	for _, h := range se.lay.helperList() {
		ps = append(ps, h.pane)
	}
	return ps
}

// view is what windows attached to the session show.
func (se *sess) view() source {
	if se.lay == nil {
		return nil
	}
	return se.lay
}

// kick tells every window showing the session to redraw. Any goroutine.
func (se *sess) kick() {
	if ws := se.watchers.Load(); ws != nil {
		for _, c := range *ws {
			c.kick()
		}
	}
}

// syncWatchers copies clients into watchers. Loop only.
func (se *sess) syncWatchers() {
	ws := make([]*client, 0, len(se.clients))
	for c := range se.clients {
		ws = append(ws, c)
	}
	se.watchers.Store(&ws)
}

// allSessions returns every session and sub-session. Loop only.
func (s *Server) allSessions() []*sess {
	var out []*sess
	var walk func(list []*sess)
	walk = func(list []*sess) {
		for _, se := range list {
			out = append(out, se)
			walk(se.subs)
		}
	}
	walk(s.sessions)
	return out
}

// find returns the session or sub-session with an id or name. Loop only.
func (s *Server) find(key string) *sess {
	for _, se := range s.allSessions() {
		if se.meta.ID == key || se.meta.Name == key {
			return se
		}
	}
	return nil
}

// newPaneID returns a pane id.
func newPaneID() string { return "p-" + strings.TrimPrefix(session.NewID(), "s-") }

// mcpURL is the MCP address programs get in GOATTY_MCP_URL.
func (s *Server) mcpURL() string { return "http://" + s.cfg.MCP.Listen + "/mcp" }

// startPane starts a terminal for a session; onExit runs on the loop when
// its program ends.
// A main pane (not a helper) gets shell integration and feeds the
// transcript.
func (s *Server) startPane(se *sess, command []string, cwd string, cols, rows int, main bool, onExit func(id string, code int)) (*pane.Pane, string, error) {
	if len(command) == 0 && s.cfg.Shell != "" {
		command = []string{s.cfg.Shell}
	}
	var integEnv []string
	if main && len(command) == 0 {
		var err error
		command, integEnv, err = shellinteg.Prepare(filepath.Join(s.stateDir, "shell"), pane.DefaultCommand())
		if err != nil {
			s.log.Printf("shell integration: %v", err)
			command, integEnv = nil, nil
		}
	} else if main && len(command) == 1 {
		var err error
		if command, integEnv, err = shellinteg.Prepare(filepath.Join(s.stateDir, "shell"), command); err != nil {
			s.log.Printf("shell integration: %v", err)
		}
	}
	if cwd == "" {
		cwd, _ = os.UserHomeDir()
	}
	id := newPaneID()
	env := []string{
		"GOATTY_SESSION=" + se.meta.ID,
		"GOATTY_SESSION_NAME=" + se.meta.Name,
		"GOATTY_PANE_ID=" + id,
		"GOATTY_MCP_URL=" + s.mcpURL(),
		"GOATTY_SOCKET=" + s.sockPath,
	}
	if main {
		env = append(env, "GOATTY_HISTFILE="+s.histFile(se)) // per-session history (task 8.4)
		_ = os.MkdirAll(s.sessionDir(se), 0o700)
	}
	if s.mcpToken != "" {
		env = append(env, "GOATTY_MCP_TOKEN="+s.mcpToken)
	}
	env = append(env, integEnv...)
	var cb emu.Callbacks
	if main {
		cb = s.scribeCallbacks(se)
	}
	p, err := pane.New(pane.Options{
		Callbacks:  cb,
		Command:    command,
		Dir:        cwd,
		Cols:       cols,
		Rows:       rows,
		Scrollback: s.cfg.Window.ScrollbackLines,
		Env:        env,
		OnChange:   se.kick,
		OnExit: func(code int) {
			s.post(func() { onExit(id, code) })
		},
	})
	if err != nil {
		return nil, "", err
	}
	return p, id, nil
}

// createSession starts a new top-level session running the shell (or
// command). An empty name takes the default, <letter>1. Loop only.
func (s *Server) createSession(name, cwd string, command []string) (*sess, error) {
	var letters, names []string
	for _, se := range s.allSessions() {
		letters = append(letters, se.meta.Letter)
		names = append(names, se.meta.Name)
	}
	letter := session.NextLetter(letters)
	if name == "" {
		name = session.DefaultName(letter)
	}
	if !session.ValidName(name) {
		return nil, fmt.Errorf("%q is not a valid session name", name)
	}
	if slices.Contains(names, name) {
		return nil, fmt.Errorf("a session named %q already exists", name)
	}
	now := time.Now()
	se := &sess{
		meta: session.Meta{
			ID: session.NewID(), Letter: letter, Name: name, Kind: session.Free,
			CreatedAt: now, LastTouched: now, Cwd: cwd,
		},
		clients: map[*client]struct{}{},
		state:   "",
	}
	s.openTranscript(se)
	p, id, err := s.startPane(se, command, cwd, 80, 24, true, func(id string, code int) { s.paneExited(se, id, code) })
	if err != nil {
		return nil, err
	}
	se.main, se.paneID = p, id
	se.lay = s.layoutFor(p, 80, 24)
	se.syncWatchers()
	s.sessions = append(s.sessions, se)
	s.log.Printf("session %s (%s) started", se.meta.Name, se.meta.ID)
	s.saveSoon(se)
	return se, nil
}

// paneExited handles a terminal's program ending. Loop only.
func (s *Server) paneExited(se *sess, paneID string, code int) {
	if se.ended || paneID != se.paneID {
		return
	}
	s.log.Printf("session %s ended (exit %d)", se.meta.Name, code)
	s.endSession(se)
}

// endSession removes a session and its sub-sessions and tells their windows.
// Loop only.
func (s *Server) endSession(se *sess) {
	if se.ended {
		return
	}
	se.ended = true
	for _, sub := range slices.Clone(se.subs) {
		if sub.main != nil {
			sub.main.Close()
		}
		s.endSession(sub)
	}
	ev := protocol.SessionEvent{Kind: "ended", Session: s.info(se)}
	for c := range se.clients {
		c.queueEvent(ev)
		c.setSource(nil, nil)
		c.sess = nil
	}
	se.clients = map[*client]struct{}{}
	se.syncWatchers()
	s.forget(se)
	if se.parent != nil {
		se.parent.subs = slices.DeleteFunc(se.parent.subs, func(x *sess) bool { return x == se })
	} else {
		s.sessions = slices.DeleteFunc(s.sessions, func(x *sess) bool { return x == se })
	}
	if s.hooks.SessionEnded != nil {
		s.hooks.SessionEnded(se.meta.ID)
	}
}

// killSession hangs up a session and its sub-sessions; they end when their
// programs exit. Loop only.
func (s *Server) killSession(se *sess) {
	if se.sleeping != nil {
		s.endSession(se) // nothing runs: it just goes
		return
	}
	for _, sub := range se.subs {
		s.killSession(sub)
	}
	for _, p := range se.panes() {
		p.Close()
	}
	// A program that ignores SIGHUP gets SIGKILL a little later.
	ps := se.panes()
	time.AfterFunc(3*time.Second, func() {
		for _, p := range ps {
			p.Kill()
		}
	})
}

// info describes a session for windows and the CLI. Loop only.
func (s *Server) info(se *sess) protocol.SessionInfo {
	in := protocol.SessionInfo{
		ID: se.meta.ID, Letter: se.meta.Letter, Name: se.meta.Name, Kind: string(se.meta.Kind),
		Specialist: se.meta.Specialist, CreatedAt: se.meta.CreatedAt, LastTouched: se.meta.LastTouched,
		Clients: len(se.clients), Agent: se.agent, State: se.state, Cwd: se.meta.Cwd,
		Workspace: se.meta.Workspace, Sleeping: se.sleeping != nil,
	}
	if se.parent != nil {
		in.Parent = se.parent.meta.ID
	}
	if se.main != nil {
		if pr, err := se.main.Foreground(); err == nil {
			in.Command = pr.Comm
			if pr.Cwd != "" {
				in.Cwd = pr.Cwd
			}
		}
	}
	for _, sub := range se.subs {
		in.Subs = append(in.Subs, s.info(sub))
	}
	return in
}

// fontSize is the session's font size in points.
func (s *Server) fontSize(se *sess) float64 {
	if se.meta.FontSize > 0 {
		return se.meta.FontSize
	}
	return s.cfg.Font.Size
}

// fit resizes the session to the smallest window that shows it (task 2.6).
// Loop only.
func (s *Server) fit(se *sess) {
	cols, rows := 0, 0
	for c := range se.clients {
		if c.cols <= 0 || c.rows <= 0 {
			continue
		}
		if cols == 0 || c.cols < cols {
			cols = c.cols
		}
		if rows == 0 || c.rows < rows {
			rows = c.rows
		}
	}
	if cols > 0 && rows > 0 && se.view() != nil {
		_ = se.view().Resize(cols, rows)
	}
}

// refresh sends every window of the session its current details and saves
// them. Loop only.
func (s *Server) refresh(se *sess) {
	s.saveSoon(se)
	in := s.info(se)
	fs := s.fontSize(se)
	for c := range se.clients {
		c.setInfo(in, fs)
	}
}

// ownsPane reports whether a helper pane id belongs to the session.
func (se *sess) ownsPane(id string) bool {
	if se.lay == nil {
		return false
	}
	for _, h := range se.lay.helperList() {
		if h.id == id {
			return true
		}
	}
	return false
}
