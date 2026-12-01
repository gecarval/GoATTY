package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/gecarval/GoaTTY/internal/hypr"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
)

// Orchestrators and specialists (VISION §3.5): who may orchestrate, spawning
// a specialist, and its windows. A specialist's start-up is in startup.go,
// the tools on sub-sessions in subsessions.go, the skill tools in
// skilltools.go.

// Errors agents and people see (DOCUMENTATION.md §11).
var (
	ErrSpecialistSpawn   = errors.New("specialists cannot spawn agents")
	ErrSpecialistPromote = errors.New("specialists can't become orchestrators")
)

// report is a specialist's last report_result.
type report struct {
	Summary string    `json:"summary"`
	Status  string    `json:"status"`
	At      time.Time `json:"at"`
}

// orchestrators counts the orchestrator sessions. Loop only.
func (s *Server) orchestrators() int {
	n := 0
	for _, se := range s.sessions {
		if se.meta.Kind == session.Orchestrator {
			n++
		}
	}
	return n
}

func (s *Server) orchestratorLimit() error {
	if max := s.cfg.Orchestration.MaxOrchestrators; max > 0 && s.orchestrators() >= max {
		return fmt.Errorf("max orchestrators reached (%d)", max)
	}
	return nil
}

// onAgentStarted runs when an agent appears in a session. A person's agent
// in a free session gets the orchestrator question (task 7.1). Loop only.
func (s *Server) onAgentStarted(se *sess) {
	if se.parent != nil || se.meta.Kind != session.Free || se.startedByGoatty || len(se.clients) == 0 {
		return
	}
	if err := s.orchestratorLimit(); err != nil {
		s.message(se, err.Error())
		return
	}
	msg := fmt.Sprintf("%s started in %s. Make it an orchestrator? [y/N]", se.agent, se.meta.Name)
	for c := range se.clients {
		c.queueEvent(protocol.SessionEvent{Kind: "ask", Session: s.info(se), Message: msg, Action: "orchestrator_yes"})
	}
}

// message shows a line in the status line of every window of a session.
func (s *Server) message(se *sess, msg string) {
	for c := range se.clients {
		c.queueEvent(protocol.SessionEvent{Kind: "message", Session: s.info(se), Message: msg})
	}
}

// makeOrchestrator promotes a session's agent. Loop only.
func (s *Server) makeOrchestrator(se *sess) error {
	switch {
	case se.parent != nil || se.meta.Kind == session.Specialist:
		return ErrSpecialistPromote
	case se.meta.Kind == session.Orchestrator:
		return errors.New(se.meta.Name + " is already an orchestrator")
	case se.agent == "":
		return errors.New("no agent runs in " + se.meta.Name)
	}
	if err := s.orchestratorLimit(); err != nil {
		return err
	}
	se.meta.Kind = session.Orchestrator
	s.log.Printf("session %s: %s is now an orchestrator", se.meta.Name, se.agent)
	s.refresh(se)
	return nil
}

// errConfirm asks the window to confirm before an action.
type errConfirm struct{ question, action string }

func (e errConfirm) Error() string { return "confirm:" + e.action + ":" + e.question }

// promoteAction is Ctrl+Shift+O: it warns first, since GoaTTY can't tell
// whether the agent was started with the orchestration skills.
func (s *Server) promoteAction(se *sess) error {
	switch {
	case se.parent != nil || se.meta.Kind == session.Specialist:
		return ErrSpecialistPromote
	case se.meta.Kind == session.Orchestrator:
		return errors.New(se.meta.Name + " is already an orchestrator")
	case se.agent == "":
		return errors.New("no agent runs in " + se.meta.Name)
	}
	if err := s.orchestratorLimit(); err != nil {
		return err
	}
	return errConfirm{
		question: fmt.Sprintf(`Make "%s · %s" an orchestrator? It was not started with the orchestration skills, so it may not know how to delegate. [y/N]`, se.meta.Name, se.agent),
		action:   "orchestrator_yes",
	}
}

// onAgentExited runs when a session's agent quits. An orchestrator's
// specialists exit with it and the session is a free one again (task 7.14).
// Loop only.
func (s *Server) onAgentExited(se *sess) {
	if se.meta.Kind != session.Orchestrator {
		return
	}
	for _, sub := range slices.Clone(se.subs) {
		s.log.Printf("session %s: orchestrator exited, ending %s", se.meta.Name, sub.meta.Name)
		s.killSession(sub)
	}
	se.meta.Kind = session.Free
	s.refresh(se)
}

// newUUID returns a random UUID (version 4), for agents that take their
// session id up front.
func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// agentLaunch is the command line that starts a specialist's agent.
func (s *Server) agentLaunch(agent, id string) string {
	cmd := agent
	if a, ok := s.cfg.Agents[agent]; ok && a.Command != "" {
		cmd = a.Command
	}
	// Skill isolation (task 7.11): a specialist loads its skills through
	// GoaTTY's read_skill, so the agent's own skill folders stay closed unless
	// [skills] sources opens them.
	native := slices.Contains(s.cfg.Skills.Sources, "claude-global") || slices.Contains(s.cfg.Skills.Sources, "claude-project")
	switch agent {
	case "claude":
		cmd += " --session-id " + id
		if !native {
			cmd += " --disable-slash-commands"
		}
	case "pi":
		cmd += " --session-id " + id + " --no-skills"
	}
	return cmd
}

// SpawnResult is what spawn_agent returns.
type SpawnResult struct {
	Sub        string   `json:"sub"`
	Specialist string   `json:"specialist"`
	Skills     []string `json:"skills"`
	Transcript string   `json:"transcript"`
}

// callerSession finds the caller's session. Loop only.
func (s *Server) callerSession(c Caller) (*sess, error) {
	se := s.find(c.SessionID)
	if se == nil {
		return nil, fmt.Errorf("no session %q", c.SessionID)
	}
	return se, nil
}

// SpawnAgent starts a specialist for an orchestrator (task 7.6).
func (s *Server) SpawnAgent(ctx context.Context, callerKey, specialist, task string, chosen []string) (SpawnResult, error) {
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return SpawnResult{}, err
	}
	var res SpawnResult
	var serr error
	if err := s.ask(ctx, func() { res, serr = s.spawn(caller, specialist, task, chosen) }); err != nil {
		return res, err
	}
	return res, serr
}

// spawn is SpawnAgent on the loop.
func (s *Server) spawn(caller Caller, name, task string, chosen []string) (SpawnResult, error) {
	orch, err := s.callerSession(caller)
	if err != nil {
		return SpawnResult{}, err
	}
	switch {
	case orch.parent != nil || orch.meta.Kind == session.Specialist:
		return SpawnResult{}, ErrSpecialistSpawn
	case orch.meta.Kind != session.Orchestrator:
		return SpawnResult{}, errors.New("only orchestrators can spawn agents: make this agent one with Ctrl+Shift+O")
	}
	if max := s.cfg.Orchestration.MaxSpecialists; max > 0 && len(orch.subs) >= max {
		return SpawnResult{}, fmt.Errorf("max specialists reached for this orchestrator (%d)", max)
	}
	prof, ok := s.lib.Specialists[name]
	if !ok {
		var names []string
		for n := range s.lib.Specialists {
			names = append(names, n)
		}
		slices.Sort(names)
		return SpawnResult{}, fmt.Errorf("no specialist %q; there are: %s", name, strings.Join(names, ", "))
	}
	if strings.TrimSpace(task) == "" {
		return SpawnResult{}, errors.New("task is empty")
	}
	sk := chosen
	if len(sk) == 0 {
		sk = prof.Skills
	}
	if err := s.lib.CheckSkills(prof.Subtag, sk); err != nil {
		return SpawnResult{}, err
	}

	var names []string
	for _, x := range s.allSessions() {
		names = append(names, x.meta.Name)
	}
	now := time.Now()
	sub := &sess{
		meta: session.Meta{
			ID: session.NewID(), Letter: orch.meta.Letter, Name: session.NextSubName(orch.meta.Letter, names),
			Kind: session.Specialist, Parent: orch.meta.ID, Specialist: prof.Name,
			CreatedAt: now, LastTouched: now, Cwd: orch.meta.Cwd, Workspace: orch.meta.Workspace,
		},
		parent:          orch,
		clients:         map[*client]struct{}{},
		startedByGoatty: true,
		skills:          slices.Clone(sk),
		profile:         prof,
		task:            task,
	}
	if pr, err := orch.main.Foreground(); err == nil && pr.Cwd != "" {
		sub.meta.Cwd = pr.Cwd
	}
	s.openTranscript(sub)
	p, id, err := s.startPane(sub, nil, sub.meta.Cwd, 100, 30, true, func(id string, code int) { s.paneExited(sub, id, code) })
	if err != nil {
		return SpawnResult{}, err
	}
	sub.main, sub.paneID = p, id
	sub.lay = s.layoutFor(p, 100, 30)
	sub.syncWatchers()
	orch.subs = append(orch.subs, sub)
	s.log.Printf("session %s: spawned %s (%s) with skills %v", orch.meta.Name, sub.meta.Name, prof.Name, sk)

	if s.cfg.Specialists.Show == "window" {
		s.openSubWindow(orch, sub)
	}
	if s.cfg.SkillsChooser == "user" {
		sub.choosing = true
		time.AfterFunc(2*time.Minute, func() {
			s.post(func() {
				if sub.choosing {
					sub.choosing = false
					s.startSpecialist(sub)
				}
			})
		})
	} else {
		s.startSpecialist(sub)
	}
	s.refresh(orch)
	return SpawnResult{Sub: sub.meta.Name, Specialist: prof.Name, Skills: sk, Transcript: s.transcriptPath(sub)}, nil
}

// openSubWindow opens a specialist's window on its orchestrator's workspace
// without taking focus.
func (s *Server) openSubWindow(orch, sub *sess) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	argv := []string{exe, "attach", orch.meta.Name, "--sub", sub.meta.Name}
	ws := orch.meta.Workspace
	open := s.openWindow
	go func() {
		if err := open(ws, argv); err != nil && !errors.Is(err, hypr.ErrNoHyprland) {
			s.log.Printf("opening %s's window: %v", sub.meta.Name, err)
		}
	}()
}

// firstPrompt is the role prompt, the task and the skills to read.
func (s *Server) firstPrompt(sub *sess) string {
	var b strings.Builder
	if sub.profile.Prompt != "" {
		b.WriteString(sub.profile.Prompt + "\n\n")
	}
	b.WriteString("Task: " + sub.task + "\n\n")
	if len(sub.skills) > 0 {
		b.WriteString("Your skills: " + strings.Join(sub.skills, ", ") + ". Read them with read_skill before starting.\n")
	}
	b.WriteString("You are specialist " + sub.meta.Name + " for " + sub.parent.meta.Name +
		". Pass caller=" + sub.meta.ID + " to GoaTTY's tools, and call report_result when you are done.")
	return b.String()
}

// setSkills takes the person's choice from the skill picker. Loop only.
func (s *Server) setSkills(se *sess, chosen []string) error {
	if !se.choosing {
		return errors.New("this specialist has started already")
	}
	if err := s.lib.CheckSkills(se.profile.Subtag, chosen); err != nil {
		return err
	}
	se.skills, se.choosing = chosen, false
	s.startSpecialist(se)
	return nil
}

// skillChoice tells a window attaching to a specialist that waits for the
// person's skill choice what to show (task 7.5). Loop only.
func (s *Server) skillChoice(c *client, se *sess) {
	if !se.choosing {
		return
	}
	var opts []string
	for _, sk := range s.lib.WithSubtag(se.profile.Subtag) {
		opts = append(opts, sk.Name)
	}
	c.queueEvent(protocol.SessionEvent{Kind: "choose_skills", Session: s.info(se),
		Message: "Which skills should this agent load? (" + se.profile.Subtag + ")",
		Options: opts, Selected: slices.Clone(se.skills)})
}

// reopenSubWindows opens the windows of an orchestrator's specialists that
// no window shows (task 7.10). Loop only.
func (s *Server) reopenSubWindows(orch *sess) {
	if orch.meta.Kind != session.Orchestrator || s.cfg.Specialists.Show != "window" {
		return
	}
	for _, sub := range orch.subs {
		if len(sub.clients) == 0 {
			s.openSubWindow(orch, sub)
		}
	}
}

// enterKey is the Enter key.
var enterKey = input.Key{Code: '\r'}
