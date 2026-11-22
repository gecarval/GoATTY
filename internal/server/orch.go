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

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/agents"
	"github.com/gecarval/GoaTTY/internal/hypr"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/skills"
)

// This file is v0.7: orchestrators, specialists and skills (VISION §3.5).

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

// loadSkills (re)reads the skills library. Loop only.
func (s *Server) loadSkills() {
	home, _ := os.UserHomeDir()
	lib, err := skills.Load(skills.Options{ConfigDir: s.configDir, Sources: s.cfg.Skills.Sources, Home: home})
	if err != nil {
		s.log.Printf("skills: %v", err)
		if s.lib == nil {
			s.lib = &skills.Library{Skills: map[string]skills.Skill{}, Specialists: map[string]skills.Specialist{}}
		}
		return
	}
	for _, p := range lib.Problems {
		s.log.Printf("skills: %v", p)
	}
	s.lib = lib
}

// watchSkills reloads the library when its files change.
func (s *Server) watchSkills(ctx context.Context) {
	home, _ := os.UserHomeDir()
	o := skills.Options{ConfigDir: s.configDir, Sources: s.cfg.Skills.Sources, Home: home}
	if err := skills.Watch(ctx, o, func() { s.post(s.loadSkills) }); err != nil {
		s.log.Printf("skills watcher: %v", err)
	}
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

// startSpecialist types the agent's command into the sub-session's shell and,
// once the agent is up, its first prompt. Loop only.
func (s *Server) startSpecialist(sub *sess) {
	prof := sub.profile
	sub.agentSession = newUUID()
	launch := s.agentLaunch(prof.Agent, sub.agentSession)
	prompt := s.firstPrompt(sub)
	p := sub.main
	agent := prof.Agent
	sub.starting = true // waitReady notifies about startup questions itself
	go func() {
		time.Sleep(300 * time.Millisecond) // let the shell print its prompt
		_ = p.Paste(launch)
		_ = p.Key(enterKey)
		why := s.waitReady(sub, agent)
		s.post(func() { sub.starting = false })
		if why != "" {
			s.post(func() { s.specialistFailed(sub, why) })
			return
		}
		_ = p.Paste(prompt)
		time.Sleep(100 * time.Millisecond)
		_ = p.Key(enterKey)
		s.post(func() {
			sub.lastInputBy = "orchestrator"
			sub.turn = &agentTurn{prompt: prompt, by: "orchestrator", at: time.Now()}
		})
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

// ownSub returns one of the caller's (an orchestrator's) sub-sessions.
func (s *Server) ownSub(caller Caller, name string) (*sess, *sess, error) {
	orch, err := s.callerSession(caller)
	if err != nil {
		return nil, nil, err
	}
	if orch.meta.Kind != session.Orchestrator {
		return nil, nil, errors.New("only orchestrators manage specialists")
	}
	for _, sub := range orch.subs {
		if sub.meta.Name == name || sub.meta.ID == name {
			return orch, sub, nil
		}
	}
	return nil, nil, fmt.Errorf("%s has no specialist %q", orch.meta.Name, name)
}

// SendTask gives one of the caller's specialists a follow-up task.
func (s *Server) SendTask(ctx context.Context, callerKey, sub, task string) error {
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return err
	}
	var target *sess
	var lerr error
	if err := s.ask(ctx, func() {
		_, target, lerr = s.ownSub(caller, sub)
		if lerr == nil {
			target.lastInputBy = "orchestrator"
			target.turn = &agentTurn{prompt: task, by: "orchestrator", at: time.Now()}
		}
	}); err != nil {
		return err
	}
	if lerr != nil {
		return lerr
	}
	if err := target.main.Paste(task); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return target.main.Key(enterKey)
}

// SubInfo is a specialist in list_subsessions.
type SubInfo struct {
	Sub        string   `json:"sub"`
	Specialist string   `json:"specialist"`
	Agent      string   `json:"agent,omitempty"`
	State      string   `json:"state,omitempty"`
	Skills     []string `json:"skills,omitempty"`
	LastReport *report  `json:"last_report,omitempty"`
	Transcript string   `json:"transcript"`
}

// ListSubsessions lists the caller's specialists (task 7.9).
func (s *Server) ListSubsessions(ctx context.Context, callerKey string) ([]SubInfo, error) {
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return nil, err
	}
	var out []SubInfo
	var lerr error
	err = s.ask(ctx, func() {
		orch, err := s.callerSession(caller)
		if err != nil {
			lerr = err
			return
		}
		for _, sub := range orch.subs {
			out = append(out, SubInfo{Sub: sub.meta.Name, Specialist: sub.meta.Specialist, Agent: sub.agent,
				State: sub.state, Skills: sub.skills, LastReport: sub.report, Transcript: s.transcriptPath(sub)})
		}
	})
	if err != nil {
		return nil, err
	}
	return out, lerr
}

// CloseSubsession ends one of the caller's specialists.
func (s *Server) CloseSubsession(ctx context.Context, callerKey, sub string) error {
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return err
	}
	var lerr error
	if err := s.ask(ctx, func() {
		var target *sess
		if _, target, lerr = s.ownSub(caller, sub); lerr == nil {
			s.killSession(target)
		}
	}); err != nil {
		return err
	}
	return lerr
}

// ReportResult records a specialist's report and hands it to its
// orchestrator's agent; the specialist stays open (task 7.8).
func (s *Server) ReportResult(ctx context.Context, callerKey, summary, status string) error {
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return err
	}
	if status == "" {
		status = "done"
	}
	var orchPane *pane.Pane
	var msg string
	var lerr error
	err = s.ask(ctx, func() {
		se, err := s.callerSession(caller)
		if err != nil {
			lerr = err
			return
		}
		if se.parent == nil {
			lerr = errors.New("only specialists report results")
			return
		}
		se.report = &report{Summary: summary, Status: status, At: time.Now()}
		s.setState(se, agents.Done)
		msg = fmt.Sprintf("[GoaTTY] Specialist %s (%s) reported %s: %s", se.meta.Name, se.meta.Specialist, status,
			strings.ReplaceAll(summary, "\n", " "))
		se.parent.lastInputBy = "agent"
		orchPane = se.parent.main
		s.refresh(se.parent)
	})
	if err != nil {
		return err
	}
	if lerr != nil {
		return lerr
	}
	if err := orchPane.Paste(msg); err != nil {
		return err
	}
	time.Sleep(50 * time.Millisecond)
	return orchPane.Key(enterKey)
}

// enterKey is the Enter key.
var enterKey = input.Key{Code: '\r'}

// SkillScope says which skills a caller may see.
type SkillScope struct {
	Kind   session.Kind
	Skills []string // a specialist's own skills
}

// scope returns the caller's skill scope.
func (s *Server) scope(ctx context.Context, callerKey string) (SkillScope, error) {
	if callerKey == "" {
		return SkillScope{Kind: session.Free}, nil
	}
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return SkillScope{}, err
	}
	var sc SkillScope
	err = s.ask(ctx, func() {
		if se := s.find(caller.SessionID); se != nil {
			sc = SkillScope{Kind: se.meta.Kind, Skills: slices.Clone(se.skills)}
		}
	})
	return sc, err
}

// SkillOut is a skill in list_skills and search_skills.
type SkillOut struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Subtags     []string `json:"subtags,omitempty"`
}

func toSkillOuts(ss []skills.Skill) []SkillOut {
	out := []SkillOut{}
	for _, s := range ss {
		out = append(out, SkillOut{Name: s.Name, Description: s.Description, Subtags: s.Subtags})
	}
	return out
}

// library returns the current skills library.
func (s *Server) library(ctx context.Context) (*skills.Library, error) {
	var lib *skills.Library
	err := s.ask(ctx, func() { lib = s.lib })
	return lib, err
}

// ListSkills: a specialist gets the skills it loaded; others the skills with
// subtag (the orchestration ones when no subtag is given) (task 7.7).
func (s *Server) ListSkills(ctx context.Context, callerKey, subtag string) ([]SkillOut, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return nil, err
	}
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	if sc.Kind == session.Specialist {
		var mine []skills.Skill
		for _, n := range sc.Skills {
			if sk, ok := lib.Skills[n]; ok {
				mine = append(mine, sk)
			}
		}
		return toSkillOuts(mine), nil
	}
	if subtag == "" {
		subtag = "orchestration"
	}
	return toSkillOuts(lib.WithSubtag(subtag)), nil
}

// ReadSkill returns a skill's SKILL.md when the caller may load it.
func (s *Server) ReadSkill(ctx context.Context, callerKey, name string) (string, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return "", err
	}
	if sc.Kind == session.Specialist && !slices.Contains(sc.Skills, name) {
		return "", fmt.Errorf("skill %q is not one of yours (%s)", name, strings.Join(sc.Skills, ", "))
	}
	lib, err := s.library(ctx)
	if err != nil {
		return "", err
	}
	return lib.Read(name)
}

// SearchSkills finds skills for orchestrators (and free agents).
func (s *Server) SearchSkills(ctx context.Context, callerKey, tag, subtag, text string) ([]SkillOut, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return nil, err
	}
	if sc.Kind == session.Specialist {
		return nil, errors.New("specialists use list_skills: their skills are set when they start")
	}
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	return toSkillOuts(lib.Search(tag, subtag, text)), nil
}

// SpecialistOut is a profile in list_specialists.
type SpecialistOut struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Subtag      string   `json:"subtag"`
	Agent       string   `json:"agent"`
	Skills      []string `json:"default_skills"`
}

// ListSpecialists lists the specialist profiles.
func (s *Server) ListSpecialists(ctx context.Context) ([]SpecialistOut, error) {
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	out := []SpecialistOut{}
	for _, sp := range lib.Specialists {
		out = append(out, SpecialistOut{Name: sp.Name, Description: sp.Description, Subtag: sp.Subtag, Agent: sp.Agent, Skills: sp.Skills})
	}
	slices.SortFunc(out, func(a, b SpecialistOut) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// readyTimeout bounds how long a specialist's agent may take to be ready,
// the person's answers to its startup questions included.
var readyTimeout = 15 * time.Minute

// waitReady waits until a specialist's agent sits idle at its input, so its
// first task isn't typed into a startup question (a folder trust prompt
// answered by the task's keys made Claude Code exit). While the agent asks
// such a question, the person is notified once: answering it is their call.
// It returns why the agent never got ready, or "".
func (s *Server) waitReady(sub *sess, agent string) string {
	p := sub.main
	deadline := time.Now().Add(readyTimeout)
	started := false
	var askedQ string
	var askedAt int64
	answered := false // GoaTTY answered askedQ itself
	var last string
	var stableSince time.Time
	for time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
		pr, err := p.Foreground()
		if err != nil {
			return "its terminal closed"
		}
		if p.IsShell(pr) {
			if started {
				return agent + " exited before it took the task"
			}
			if time.Now().After(deadline.Add(-readyTimeout + 30*time.Second)) {
				return agent + " did not start"
			}
			continue
		}
		lines := p.Bottom(1 << 12) // the whole screen: startup dialogs are often drawn at the top
		started = true
		q := agents.StartupPrompt(lines)
		// A question stays on some agents' screens after it was answered:
		// once the person typed after GoaTTY asked, only a new one counts.
		if q != "" && q == askedQ && (sub.inputAt.Load() > askedAt || answered) {
			q = ""
		}
		if q != "" {
			if keys := agents.TrustAnswer(lines); len(keys) > 0 && s.cfg.Specialists.Trust == "auto" && q != askedQ {
				// [specialists] trust = "auto": the orchestrator's folder is
				// trusted for its specialists.
				askedQ, askedAt, answered = q, time.Now().UnixNano(), true
				pressKeys(p, keys)
				s.log.Printf("session %s: answered %q for the specialist", sub.meta.Name, q)
				stableSince = time.Time{}
				continue
			}
			if q != askedQ {
				askedQ, askedAt, answered = q, time.Now().UnixNano(), false
				s.post(func() { s.showSpecialist(sub) })
				s.post(func() {
					s.notify("GoaTTY · "+sub.meta.Name+" · "+agent, "needs you before it can start: "+q)
					s.message(sub, agent+" asks: "+q+" (answer it in this window; the task waits)")
				})
			}
			stableSince = time.Time{}
			continue
		}
		st := agents.ScreenState(agent, lines)
		if askedQ != "" && st == agents.Blocked && agents.StartupPrompt(lines) == askedQ {
			st = agents.Idle // the old, answered question
		}
		if st == agents.Working || st == agents.Blocked {
			stableSince = time.Time{}
			continue
		}
		text := strings.Join(lines, "\n")
		if !drawn(lines, sub.agentSession) {
			continue // the agent hasn't drawn its screen yet
		}
		if text != last || stableSince.IsZero() {
			last, stableSince = text, time.Now()
			continue
		}
		if time.Since(stableSince) >= 1500*time.Millisecond {
			return "" // idle and quiet: ready for its task
		}
	}
	return agent + " was not ready after " + readyTimeout.String()
}

// specialistFailed tells the orchestrator's agent that a specialist never
// took its task. Loop only.
func (s *Server) specialistFailed(sub *sess, why string) {
	s.log.Printf("session %s: specialist did not start: %s", sub.meta.Name, why)
	sub.report = &report{Summary: "did not start: " + why, Status: "failed", At: time.Now()}
	orch := sub.parent
	if orch == nil || orch.main == nil {
		return
	}
	msg := fmt.Sprintf("[GoaTTY] Specialist %s (%s) could not start: %s. Its window shows why.",
		sub.meta.Name, sub.meta.Specialist, why)
	p := orch.main
	go func() {
		_ = p.Paste(msg)
		time.Sleep(50 * time.Millisecond)
		_ = p.Key(enterKey)
	}()
	s.refresh(orch)
}

// showSpecialist opens a hidden specialist's window when it needs the
// person ([specialists] show = "hidden"). Loop only.
func (s *Server) showSpecialist(sub *sess) {
	if s.cfg.Specialists.Show != "hidden" || sub.parent == nil || len(sub.clients) > 0 {
		return
	}
	s.log.Printf("session %s needs you: opening its window", sub.meta.Name)
	s.openSubWindow(sub.parent, sub)
}

// pressKeys presses answer keys in a pane: "up", "down", "enter", or text.
func pressKeys(p *pane.Pane, keys []string) {
	for _, k := range keys {
		switch k {
		case "enter":
			_ = p.Key(enterKey)
		case "up":
			_ = p.Key(input.Key{Code: uv.KeyUp})
		case "down":
			_ = p.Key(input.Key{Code: uv.KeyDown})
		default:
			_ = p.Paste(k)
		}
		time.Sleep(60 * time.Millisecond) // let the menu move before the next key
	}
}

// trustOnResume answers the folder trust question of an agent GoaTTY
// brought back after a reboot: it ran in that folder before ([resume]
// trust_folders). It watches for a minute.
func (s *Server) trustOnResume(se *sess) {
	if !s.cfg.Resume.TrustFolders {
		return
	}
	p := se.main
	go func() {
		deadline := time.Now().Add(time.Minute)
		for time.Now().Before(deadline) {
			time.Sleep(300 * time.Millisecond)
			if p.Exited() {
				return
			}
			if keys := agents.TrustAnswer(p.Bottom(1 << 12)); len(keys) > 0 {
				pressKeys(p, keys)
				s.log.Printf("session %s: trusted the folder again for the resumed agent", se.meta.Name)
				return
			}
		}
	}()
}

// drawn reports whether an agent has drawn anything: a line with text below
// its launch command (found by mark, the session id in it), or the launch
// line gone (a cleared or full-screen UI).
func drawn(lines []string, mark string) bool {
	at := -1
	for i, l := range lines {
		if mark != "" && strings.Contains(l, mark) {
			at = i
		}
	}
	if at < 0 {
		return true
	}
	for _, l := range lines[at+1:] {
		if strings.TrimSpace(l) != "" {
			return true
		}
	}
	return false
}
