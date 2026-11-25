package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

// This file is v0.8: the session tree on disk and cold resume after a
// reboot (VISION §3.3, tasks 8.1-8.6).

// saved is session.json.
type saved struct {
	session.Meta
	Agent        string    `json:"agent,omitempty"`
	AgentSession string    `json:"agent_session,omitempty"`
	Command      []string  `json:"command,omitempty"` // the foreground program's command line (redacted)
	CommandName  string    `json:"command_name,omitempty"`
	CommandCwd   string    `json:"command_cwd,omitempty"`
	Skills       []string  `json:"skills,omitempty"`
	SpecialistOf string    `json:"specialist_profile,omitempty"`
	Task         string    `json:"task,omitempty"`
	SavedAt      time.Time `json:"saved_at"`
}

// snapCap is the most a scrollback snapshot keeps (uncompressed).
const snapCap = 4 << 20

// snapEvery is how often running sessions' scrollback is saved.
const snapEvery = 5 * time.Minute

func (s *Server) sessionFile(se *sess) string { return filepath.Join(s.sessionDir(se), "session.json") }
func (s *Server) snapFile(se *sess) string    { return filepath.Join(s.sessionDir(se), "scrollback.snap") }
func (s *Server) histFile(se *sess) string    { return filepath.Join(s.sessionDir(se), "history") }

// saveSoon writes session.json after a short pause, so bursts of changes
// make one write (task 8.1). Loop only.
func (s *Server) saveSoon(se *sess) {
	if se.saveTimer != nil || se.ended {
		return
	}
	se.saveTimer = time.AfterFunc(500*time.Millisecond, func() {
		s.post(func() {
			se.saveTimer = nil
			s.saveNow(se)
		})
	})
}

// saveNow writes session.json. Loop only.
func (s *Server) saveNow(se *sess) {
	if se.ended {
		return
	}
	sv := saved{Meta: se.meta, Agent: se.agent, AgentSession: se.agentSession, Skills: se.skills,
		SpecialistOf: se.profile.Name, Task: s.redactText(se.task), SavedAt: time.Now()}
	if se.fg.Comm != "" {
		sv.CommandName, sv.CommandCwd = se.fg.Comm, se.fg.Cwd
		for _, a := range se.fg.Args {
			sv.Command = append(sv.Command, s.redactText(a))
		}
	}
	if se.sleeping != nil { // not woken yet: keep what was saved
		sv = *se.sleeping
		sv.Meta = se.meta
	}
	data, err := json.MarshalIndent(sv, "", "  ")
	if err != nil {
		return
	}
	if err := writePrivate(s.sessionFile(se), data); err != nil {
		s.log.Printf("session %s: %v", se.meta.Name, err)
	}
}

// writePrivate writes a 0600 file in a 0700 folder, atomically.
func writePrivate(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// snapshot saves a session's scrollback and screen as redacted, gzipped
// text (task 8.2). Any goroutine: it only reads the pane.
func (s *Server) snapshot(se *sess, path string) error {
	p := se.main
	if p == nil {
		return nil
	}
	// Each line keeps its colours; a line with a secret in it is saved
	// redacted and plain instead, since redaction works on plain text.
	plain, styled, wrapped := p.Lines()
	for len(plain) > 0 && plain[len(plain)-1] == "" {
		plain, styled, wrapped = plain[:len(plain)-1], styled[:len(styled)-1], wrapped[:len(wrapped)-1]
	}
	var out []string
	for i := 0; i < len(plain); {
		// A logical line: rows joined by soft wraps, so a secret split over
		// two rows is still found.
		j := i
		for j < len(plain)-1 && wrapped[j] {
			j++
		}
		joined := strings.Join(plain[i:j+1], "")
		if red := s.redactText(joined); red != joined {
			out = append(out, red)
		} else {
			out = append(out, styled[i:j+1]...)
		}
		i = j + 1
	}
	// Keep the newest lines within the cap.
	size, from := 0, len(out)
	for from > 0 && size+len(out[from-1])+1 <= snapCap {
		from--
		size += len(out[from]) + 1
	}
	text := strings.Join(out[from:], "\n")
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	_, _ = zw.Write([]byte(text))
	if err := zw.Close(); err != nil {
		return err
	}
	return writePrivate(path, buf.Bytes())
}

// readSnapshot reads a scrollback snapshot.
func readSnapshot(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(zr, snapCap+1))
	return string(b), err
}

// snapshotAll saves every running session and its session.json. Loop only.
func (s *Server) snapshotAll() {
	for _, se := range s.allSessions() {
		if se.main == nil || se.ended || se.sleeping != nil {
			continue
		}
		if pr, err := se.main.Foreground(); err == nil && !se.main.IsShell(pr) {
			se.fg = pr // what runs right now, not as of the last poll
		} else if err == nil {
			se.fg = pane.Process{}
		}
		s.saveNow(se)
		if err := s.snapshot(se, s.snapFile(se)); err != nil {
			s.log.Printf("session %s: snapshot: %v", se.meta.Name, err)
		}
	}
}

// forget removes an ended session's saved state (its transcript stays).
func (s *Server) forget(se *sess) {
	if se.saveTimer != nil {
		se.saveTimer.Stop()
		se.saveTimer = nil
	}
	_ = os.Remove(s.sessionFile(se))
	_ = os.Remove(s.snapFile(se))
}

// loadSaved brings back the session tree from disk as sleeping sessions
// (task 8.3). Loop only, before serving.
func (s *Server) loadSaved() {
	dir := filepath.Join(s.stateDir, "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		se := s.loadSleeping(filepath.Join(dir, e.Name()), nil)
		if se == nil {
			continue
		}
		subs, _ := os.ReadDir(filepath.Join(dir, e.Name(), "subs"))
		for _, sd := range subs {
			if sub := s.loadSleeping(filepath.Join(dir, e.Name(), "subs", sd.Name()), se); sub != nil {
				se.subs = append(se.subs, sub)
			}
		}
		s.sessions = append(s.sessions, se)
	}
	if n := len(s.sessions); n > 0 {
		s.log.Printf("%d saved sessions are sleeping", n)
	}
}

func (s *Server) loadSleeping(dir string, parent *sess) *sess {
	data, err := os.ReadFile(filepath.Join(dir, "session.json"))
	if err != nil {
		return nil
	}
	var sv saved
	if err := json.Unmarshal(data, &sv); err != nil || sv.ID == "" || sv.Name == "" {
		s.log.Printf("%s: unreadable session.json", dir)
		return nil
	}
	se := &sess{meta: sv.Meta, parent: parent, clients: map[*client]struct{}{}, sleeping: &sv,
		agent: sv.Agent, agentSession: sv.AgentSession, skills: sv.Skills, task: sv.Task}
	if sv.SpecialistOf != "" {
		se.profile = s.lib.Specialists[sv.SpecialistOf]
		if se.profile.Name == "" {
			se.profile.Name = sv.SpecialistOf
		}
	}
	se.syncWatchers()
	return se
}

// wake starts a sleeping session: a fresh shell in its folder, the old
// scrollback above a divider, and the relaunch policy (tasks 8.3, 8.5).
// Loop only.
func (s *Server) wake(se *sess) error {
	sv := se.sleeping
	if sv == nil {
		return nil
	}
	cwd := sv.Cwd
	if sv.CommandCwd != "" {
		cwd = sv.CommandCwd
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		cwd, _ = os.UserHomeDir()
	}
	s.openTranscript(se)
	p, id, err := s.startPane(se, nil, cwd, 100, 30, true, func(id string, code int) { s.paneExited(se, id, code) })
	if err != nil {
		return err
	}
	old, _ := readSnapshot(s.snapFile(se))
	note := "── resumed " + time.Now().Format("2006-01-02 15:04") + " ──"
	p.Do(func(e emu.Emulator) {
		if old != "" {
			_, _ = e.Write([]byte(strings.ReplaceAll(old, "\n", "\r\n") + "\r\n"))
		}
		_, _ = e.Write([]byte("\x1b[2m" + note + "\x1b[0m\r\n"))
	})
	se.main, se.paneID, se.lay = p, id, s.layoutFor(p, 100, 30)
	se.sleeping = nil
	// Its agent is relaunched below: until it runs, the session has none,
	// so the poll doesn't take the missing agent for an exit (which ended an
	// orchestrator's specialists right after a reboot).
	se.agent = ""
	se.track.Reset()
	se.startedByGoatty = true
	s.log.Printf("session %s woke up", se.meta.Name)
	s.relaunch(se, sv)
	for _, sub := range se.subs {
		if sub.sleeping != nil {
			if err := s.wake(sub); err != nil {
				s.log.Printf("session %s: %v", sub.meta.Name, err)
			}
		}
	}
	s.saveNow(se)
	return nil
}

// relaunch carries out the policy for what ran before the reboot: agents
// with their resume command, editors with the same command line, anything
// else only a note (task 8.5). Loop only.
func (s *Server) relaunch(se *sess, sv *saved) {
	agent := sv.Agent
	if agent == "" && sv.CommandName != "" {
		agent = detectAgentName(sv.CommandName, sv.Command, s.agentCommands())
	}
	var line, note string
	switch {
	case agent != "":
		line = s.resumeCommand(se, agent, sv.AgentSession)
	case sv.CommandName != "" && slices.Contains(s.cfg.Resume.RelaunchEditors, filepath.Base(sv.CommandName)):
		line = shellJoin(sv.Command)
	case sv.CommandName != "" && len(sv.Command) > 0:
		name := filepath.Base(sv.Command[0])
		if sv.Command[0] == "" || name == "." {
			name = sv.CommandName // some programs leave argv[0] empty
		}
		note = fmt.Sprintf("── %q was running before the reboot; not restarted ──", name)
	}
	p := se.main
	if note != "" {
		p.Do(func(e emu.Emulator) { _, _ = e.Write([]byte("\x1b[2m" + note + "\x1b[0m\r\n")) })
	}
	if line == "" {
		return
	}
	go func() {
		time.Sleep(500 * time.Millisecond) // the shell's first prompt
		_ = p.Paste(line)
		_ = p.Key(enterKey)
	}()
	if agent != "" {
		s.trustOnResume(se)
	}
}

// resumeCommand is how an agent comes back: its resume command with the
// saved id, else the last agent_session in the transcript, else its
// continue command (§3.8).
func (s *Server) resumeCommand(se *sess, agent, id string) string {
	a := s.cfg.Agents[agent]
	if id == "" {
		if es, err := transcript.ReadFile(s.transcriptPath(se)); err == nil {
			for i := len(es) - 1; i >= 0; i-- {
				if es[i].AgentSession != "" {
					id = es[i].AgentSession
					break
				}
			}
		}
	}
	if id != "" && a.Resume != "" {
		return strings.ReplaceAll(a.Resume, "{id}", id)
	}
	if a.Continue != "" {
		return a.Continue
	}
	if a.Command != "" {
		return a.Command
	}
	return agent
}

// shellJoin quotes argv for a shell.
func shellJoin(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && !strings.ContainsAny(a, " \t\n'\"\\$`;&|<>(){}*?[]!#~") {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

// errSleeping is returned for actions on a session that isn't running.
var errSleeping = errors.New("this session is asleep: attach to it first")
