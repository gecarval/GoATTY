package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gecarval/GoaTTY/internal/agents"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/hypr"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/shellinteg"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

// This file is v0.6: transcripts from shell marks and agent turns, agent
// state detection, notifications and keeping agents out of helper panes.

// pendingCmd is a shell command between its C (runs) and D (done) marks.
type pendingCmd struct {
	cmd       string
	line      int // absolute line where its output starts
	cwd       string
	by        string
	at        time.Time
	agentSeen bool // an agent ran in front: its turns are logged on their own
}

// agentTurn is an agent turn between the prompt and the answer.
type agentTurn struct {
	prompt string
	by     string
	at     time.Time
}

// sessionDir is where a session's files live: sessions/<name>, or
// sessions/<parent>/subs/<name> for a sub-session.
func (s *Server) sessionDir(se *sess) string {
	if se.parent != nil {
		return filepath.Join(s.sessionDir(se.parent), "subs", se.meta.Name)
	}
	return filepath.Join(s.stateDir, "sessions", se.meta.Name)
}

// openTranscript opens the session's transcript. Loop only.
func (s *Server) openTranscript(se *sess) {
	max, _ := config.ParseSize(s.cfg.Transcripts.MaxSize)
	w, err := transcript.Open(filepath.Join(s.sessionDir(se), "transcript.log"), max)
	if err != nil {
		s.log.Printf("session %s: transcript: %v", se.meta.Name, err)
		return
	}
	w.Redact = s.redactText
	se.tw = w
}

// TranscriptPath returns a session's transcript file.
func (s *Server) transcriptPath(se *sess) string {
	return filepath.Join(s.sessionDir(se), "transcript.log")
}

// scribeCallbacks are a main pane's emulator callbacks. They run on the PTY
// reader with the emulator locked, so they only post to the loop.
func (s *Server) scribeCallbacks(se *sess) emu.Callbacks {
	return emu.Callbacks{
		Mark: func(kind byte, line int, cmd string, exit int) {
			s.post(func() { s.onMark(se, kind, line, cmd, exit) })
		},
		Private: func(n int, data []byte) {
			if n != shellinteg.Number {
				return
			}
			if cmd, ok := shellinteg.DecodeCommand(data); ok {
				s.post(func() { se.privCmd = cmd })
			}
		},
		Cwd: func(dir string) {
			s.post(func() { se.meta.Cwd = cwdFromOSC7(dir) })
		},
	}
}

// cwdFromOSC7 turns file://host/path into /path.
func cwdFromOSC7(u string) string {
	if rest, ok := strings.CutPrefix(u, "file://"); ok {
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			return rest[i:]
		}
	}
	return u
}

// tildeHome shortens a path under the home folder to ~/...
func tildeHome(p string) string {
	home, _ := os.UserHomeDir()
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return "~" + p[len(home):]
	}
	return p
}

// onMark turns shell marks into transcript entries. Loop only.
func (s *Server) onMark(se *sess, kind byte, line int, cmd string, exit int) {
	switch kind {
	case 'C':
		if se.privCmd != "" {
			cmd = se.privCmd
		}
		se.privCmd = ""
		by := se.lastInputBy
		if by == "" {
			by = "user"
		}
		se.pend = &pendingCmd{cmd: cmd, line: line, cwd: se.meta.Cwd, by: by, at: time.Now()}
	case 'D':
		p := se.pend
		se.pend = nil
		if p == nil || se.tw == nil || strings.TrimSpace(p.cmd) == "" {
			return
		}
		if strings.HasPrefix(p.cmd, " ") {
			return // a command that starts with a space stays out (§3.7)
		}
		s.learn(p.cmd)
		result := ""
		if !p.agentSeen && line > p.line {
			result = se.main.Text(input.Pos{Line: p.line}, input.Pos{Line: line - 1, Col: 1 << 20})
		}
		code := exit
		e := transcript.Entry{TS: p.at, By: p.by, Cwd: tildeHome(p.cwd), Prompt: p.cmd, Result: result}
		if code >= 0 {
			e.Exit = &code
		}
		if _, err := se.tw.Append(e); err != nil {
			s.log.Printf("session %s: transcript: %v", se.meta.Name, err)
		}
	}
}

// recordHelper writes a helper pane's entry: the command, who asked and the
// exit code, never what was typed (task 5.3). Loop only.
func (s *Server) recordHelper(se *sess, h *helper, code int) {
	if se.tw == nil {
		return
	}
	cmd := h.command
	if cmd == "" {
		cmd = "(helper shell)"
	}
	by := "user"
	if h.by != "you" {
		by = "agent"
	}
	_, _ = se.tw.Append(transcript.Entry{By: by, Kind: "helper", Prompt: cmd, Exit: &code, Cwd: tildeHome(se.meta.Cwd)})
}

// noteInput records who typed and, for an agent, what (its next prompt when
// the agent has no integration). Loop only.
func (s *Server) noteInput(se *sess, by string, k *input.Key, paste *string) {
	se.lastInputBy = by
	if by == "user" && se.state == agents.Done {
		s.setState(se, agents.Idle) // you've seen it: done becomes idle, as in herdr
	}
	if by == "user" {
		se.inputAt.Store(time.Now().UnixNano())
	}
	if se.agent == "" {
		se.typed = se.typed[:0]
		return
	}
	switch {
	case paste != nil:
		se.typed = append(se.typed, []rune(*paste)...)
	case k != nil && k.Code == '\r':
		if len(se.typed) > 0 && time.Since(se.hookAt) > 15*time.Second {
			se.turn = &agentTurn{prompt: string(se.typed), by: by, at: time.Now()}
		}
		se.typed = se.typed[:0]
	case k != nil && k.Code == 0x7f:
		if len(se.typed) > 0 {
			se.typed = se.typed[:len(se.typed)-1]
		}
	case k != nil && k.Text != "" && k.Mod&^input.ModShift == 0:
		se.typed = append(se.typed, []rune(k.Text)...)
	}
	if len(se.typed) > 64<<10 {
		se.typed = se.typed[len(se.typed)-64<<10:]
	}
}

// agentCommands maps agent names to their commands.
func (s *Server) agentCommands() map[string]string {
	m := map[string]string{}
	for name, a := range s.cfg.Agents {
		m[name] = a.Command
	}
	return m
}

// poll runs every second on the loop: which agent runs where, its state
// read off the screen when no integration reports, and agents in helper
// panes (tasks 6.5, 6.8).
func (s *Server) poll() {
	cmds := s.agentCommands()
	for _, se := range s.allSessions() {
		if se.main == nil || se.ended {
			continue
		}
		s.pollHelpers(se, cmds)
		pr, err := se.main.Foreground()
		agent := ""
		fg := pr
		if err != nil || se.main.IsShell(pr) {
			fg = pane.Process{}
		}
		if fg.Comm != se.fg.Comm || !slices.Equal(fg.Args, se.fg.Args) {
			se.fg = fg
			s.saveSoon(se)
		}
		if err == nil && !se.main.IsShell(pr) {
			agent = agents.Detect(pr.Comm, pr.Args, cmds)
			if agent == "" && time.Since(se.hookAt) < time.Minute && se.agent != "" {
				agent = se.agent // its integration said so: trust it under any name
			}
		}
		if se.pend != nil && agent != "" {
			se.pend.agentSeen = true
		}
		if agent == "" {
			if se.agent != "" {
				se.agent, se.state, se.turn, se.hooked = "", "", nil, false
				s.onAgentExited(se)
				s.refresh(se)
			}
			continue
		}
		if agent != se.agent {
			started := se.agent == ""
			se.agent = agent
			s.refresh(se)
			if started {
				s.onAgentStarted(se)
			}
		}
		if se.hooked {
			continue // its integration reports the state: the screen is only a fallback
		}
		st := agents.ScreenState(agent, se.main.Bottom(bottomRows))
		switch {
		case st == agents.Idle && (se.state == agents.Working || se.state == agents.Done):
			st = agents.Done // a turn just finished
		}
		if st == agents.Done && se.state != agents.Done {
			s.finishTurn(se, "")
		}
		s.setState(se, st)
	}
}

// pollHelpers kills an agent started in a helper pane (task 6.8).
func (s *Server) pollHelpers(se *sess, cmds map[string]string) {
	for _, h := range se.lay.helperList() {
		pr, err := h.pane.Foreground()
		if err != nil || h.pane.IsShell(pr) && h.command == "" {
			continue
		}
		if agents.Detect(pr.Comm, pr.Args, cmds) == "" {
			continue
		}
		s.log.Printf("session %s: killing %s in helper pane %s", se.meta.Name, pr.Comm, h.id)
		_ = syscall.Kill(-pr.PID, syscall.SIGTERM)
		hp := h.pane
		hp.Do(func(e emu.Emulator) {
			_, _ = e.Write([]byte("\r\n\x1b[1;31magents can't run in helper panes\x1b[0m\r\n"))
		})
		se.kick()
		pid := pr.PID
		time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	}
}

// setState changes an agent's state and notifies. Loop only.
func (s *Server) setState(se *sess, st string) {
	if st == se.state {
		return
	}
	se.state = st
	if st == agents.Blocked && se.parent != nil {
		s.showSpecialist(se) // a hidden specialist shows itself when it needs you
	}
	s.refresh(se)
	if slices.Contains(s.cfg.Notify.On, st) && !se.starting {
		s.notifyState(se, st)
	}
}

// notifyState notifies about a state unless a window of the session has
// focus (task 6.7).
func (s *Server) notifyState(se *sess, st string) {
	var pids []int
	for c := range se.clients {
		if c.pid > 0 {
			pids = append(pids, c.pid)
		}
	}
	title := se.meta.Name + " · " + se.agent
	body := map[string]string{
		agents.Blocked: "is waiting for you",
		agents.Done:    "finished its turn",
		agents.Working: "is working",
		agents.Idle:    "is idle",
	}[st]
	go func() {
		for _, pid := range pids {
			if f, err := hypr.Focused(pid, ""); err == nil && f {
				return // you're looking at it
			}
		}
		s.notifyOpen(title, body, func() {
			// Open focuses the session's window, when it has one.
			cs, err := hypr.Clients()
			if err != nil {
				return
			}
			for _, pid := range pids {
				if c, ok := hypr.Find(cs, pid, ""); ok {
					_ = hypr.FocusWindow(c.Address)
					return
				}
			}
		})
	}()
}

// finishTurn writes an agent turn's entry: the answer from the agent's log
// when it has one, else from the screen. Loop only.
func (s *Server) finishTurn(se *sess, logPath string) {
	t := se.turn
	se.turn = nil
	if se.tw == nil {
		return
	}
	prompt, by, at := "", "user", time.Now()
	if t != nil {
		prompt, by, at = t.prompt, t.by, t.at
	}
	answer := ""
	if logPath != "" && se.agent == "claude" {
		if p, a, err := agents.ClaudeLastTurn(logPath); err == nil {
			answer = a
			if prompt == "" {
				prompt = p
			}
		}
	}
	if answer == "" {
		answer = strings.Join(se.main.TailText(40), "\n")
	}
	if prompt == "" && answer == "" {
		return
	}
	s.learn(prompt)
	_, err := se.tw.Append(transcript.Entry{TS: at, By: by, Kind: "agent", Agent: se.agent,
		AgentSession: se.agentSession, Cwd: tildeHome(se.meta.Cwd), Prompt: prompt, Result: answer})
	if err != nil {
		s.log.Printf("session %s: transcript: %v", se.meta.Name, err)
	}
}

// reportState records a state from an agent's integration (tasks 6.3, 6.5).
// Loop only.
func (s *Server) reportState(r protocol.ReportState) error {
	for _, se := range s.allSessions() {
		if se.paneID != r.PaneID {
			continue
		}
		se.hookAt = time.Now()
		se.hooked = true
		if r.State == agents.Blocked && agents.IdleNotice(r.Message) {
			// Claude Code's Notification hook also fires when it only waits
			// for the next prompt: that is idle, not a question.
			r.State = agents.Idle
		}
		if r.Agent != "" {
			se.agent = r.Agent
		}
		if r.AgentSession != "" {
			se.agentSession = r.AgentSession
		}
		if r.Transcript != "" {
			se.agentLog = r.Transcript
		}
		if r.State == agents.Working && r.Prompt != "" {
			by := se.lastInputBy
			if by == "" {
				by = "user"
			}
			se.turn = &agentTurn{prompt: r.Prompt, by: by, at: time.Now()}
			se.typed = se.typed[:0]
		}
		if r.State == agents.Done && se.state != agents.Done {
			s.finishTurn(se, se.agentLog)
		}
		s.setState(se, r.State)
		s.refresh(se)
		return nil
	}
	return errNoPane(r.PaneID)
}

type errNoPane string

func (e errNoPane) Error() string { return "no pane " + string(e) }

// bottomRows is how much of the screen's bottom state detection reads.
const bottomRows = 14

// detectAgentName recognises an agent from a saved command.
func detectAgentName(comm string, args []string, cmds map[string]string) string {
	return agents.Detect(comm, args, cmds)
}
