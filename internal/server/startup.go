package server

import (
	"fmt"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/agents"
	"github.com/gecarval/GoaTTY/internal/input"
	"github.com/gecarval/GoaTTY/internal/pane"
)

// A specialist's start-up is a small state machine. GoaTTY types the
// agent's command into the sub-session's shell, waits for the agent to come
// up, deals with the questions it asks before it takes any work (a folder
// trust prompt), waits until it sits idle at its input, and only then types
// the task: keys typed into a startup question would answer it.
//
// Each state is a function that does its part and returns the next state
// (nil ends the machine):
//
//	launch ─► waitAgent ─► watch ─► sendTask
//	              │        │  ▲
//	              │        ▼  │
//	              │   question: answer it (trust = "auto"),
//	              │   or show the window and wait for the person
//	              ▼
//	            fail  (from any state: the agent exited, never started,
//	                   or wasn't ready in time)
type startStep func(*startup) startStep

// startup is one specialist's start-up in progress. It runs on its own
// goroutine and reaches the server's state only through s.post.
type startup struct {
	s        *Server
	sub      *sess
	p        *pane.Pane
	agent    string
	launch   string // the agent's command line
	prompt   string // the first task
	deadline time.Time
	why      string // why it failed, for fail

	// The startup question last seen, and whether GoaTTY answered it.
	asked      string
	askedAt    int64
	answered   bool
	lastScreen string
	stableAt   time.Time // since when the idle screen hasn't changed
}

const (
	// readyTimeout bounds how long a specialist's agent may take to be
	// ready, the person's answers to its startup questions included.
	readyTimeout = 15 * time.Minute
	// startTimeout is how long the agent has to replace the shell.
	startTimeout = 30 * time.Second
	// settleTime is how long an idle screen must stay unchanged.
	settleTime = 1500 * time.Millisecond
	// pollEvery is how often the screen is read while waiting.
	pollEvery = 250 * time.Millisecond
)

// startSpecialist starts a sub-session's agent and, once it is ready, sends
// its first task. Loop only.
func (s *Server) startSpecialist(sub *sess) {
	st := &startup{
		s:        s,
		sub:      sub,
		p:        sub.main,
		agent:    sub.profile.Agent,
		prompt:   s.firstPrompt(sub),
		deadline: time.Now().Add(readyTimeout),
	}
	sub.agentSession = newUUID()
	st.launch = s.agentLaunch(st.agent, sub.agentSession)
	sub.starting = true // the start-up reports its own questions
	go st.run()
}

// run drives the machine to its end.
func (st *startup) run() {
	for step := startStep((*startup).launchAgent); step != nil; {
		step = step(st)
	}
}

// launchAgent types the agent's command into the shell.
func (st *startup) launchAgent() startStep {
	time.Sleep(300 * time.Millisecond) // let the shell print its prompt
	_ = st.p.Paste(st.launch)
	_ = st.p.Key(enterKey)
	return (*startup).waitAgent
}

// waitAgent waits for the agent to replace the shell in the foreground.
func (st *startup) waitAgent() startStep {
	started := time.Now()
	for st.tick() {
		pr, err := st.p.Foreground()
		if err != nil {
			return st.fail("its terminal closed")
		}
		if !st.p.IsShell(pr) {
			return (*startup).watch
		}
		if time.Since(started) > startTimeout {
			return st.fail(st.agent + " did not start")
		}
	}
	return st.timedOut()
}

// watch reads the agent's screen until it is ready for its task, handing
// startup questions to answerOrAsk.
func (st *startup) watch() startStep {
	for st.tick() {
		pr, err := st.p.Foreground()
		if err != nil {
			return st.fail("its terminal closed")
		}
		if st.p.IsShell(pr) {
			return st.fail(st.agent + " exited before it took the task")
		}
		// The whole screen: startup dialogs are often drawn at the top.
		lines := st.p.Bottom(1 << 12)
		if q := st.newQuestion(lines); q != "" {
			st.answerOrAsk(q, lines)
			continue
		}
		if st.ready(lines) {
			return (*startup).sendTask
		}
	}
	return st.timedOut()
}

// newQuestion returns the startup question on screen, unless it is the one
// already handled: some agents leave a question drawn after it was
// answered, so once GoaTTY answered it or the person typed since, only a
// different question counts.
func (st *startup) newQuestion(lines []string) string {
	q := agents.StartupPrompt(lines)
	if q != "" && q == st.asked && (st.answered || st.sub.inputAt.Load() > st.askedAt) {
		return ""
	}
	return q
}

// answerOrAsk deals with a startup question: with [specialists] trust =
// "auto" a folder trust prompt is answered (the orchestrator already works
// in that folder); anything else is the person's call, so the specialist's
// window is shown and the person told, once per question.
func (st *startup) answerOrAsk(q string, lines []string) {
	st.stableAt = time.Time{}
	if q == st.asked {
		return // already asked; waiting for the person
	}
	st.asked, st.askedAt = q, time.Now().UnixNano()
	if keys := agents.TrustAnswer(lines); len(keys) > 0 && st.s.cfg.Specialists.Trust == "auto" {
		st.answered = true
		pressKeys(st.p, keys)
		st.s.log.Printf("session %s: answered %q for the specialist", st.sub.meta.Name, q)
		return
	}
	st.answered = false
	s, sub, agent := st.s, st.sub, st.agent
	s.post(func() {
		s.showSpecialist(sub)
		s.notify("GoaTTY · "+sub.meta.Name+" · "+agent, "needs you before it can start: "+q)
		s.message(sub, agent+" asks: "+q+" (answer it in this window; the task waits)")
	})
}

// ready reports whether the agent has drawn its screen and sat idle, with
// the screen unchanged, for settleTime.
func (st *startup) ready(lines []string) bool {
	state := agents.ScreenState(st.agent, lines)
	if st.asked != "" && state == agents.Blocked && agents.StartupPrompt(lines) == st.asked {
		state = agents.Idle // the old, answered question still drawn
	}
	if state == agents.Working || state == agents.Blocked {
		st.stableAt = time.Time{}
		return false
	}
	if !drawn(lines, st.sub.agentSession) {
		return false
	}
	text := strings.Join(lines, "\n")
	if text != st.lastScreen || st.stableAt.IsZero() {
		st.lastScreen, st.stableAt = text, time.Now()
		return false
	}
	return time.Since(st.stableAt) >= settleTime
}

// sendTask types the first task and records it as the orchestrator's
// turn.
func (st *startup) sendTask() startStep {
	sub, prompt := st.sub, st.prompt
	st.s.post(func() { sub.starting = false })
	_ = st.p.Paste(prompt)
	time.Sleep(100 * time.Millisecond)
	_ = st.p.Key(enterKey)
	st.s.post(func() {
		sub.lastInputBy = "orchestrator"
		sub.turn = &agentTurn{prompt: prompt, by: "orchestrator", at: time.Now()}
	})
	return nil
}

// fail returns the state that ends the start-up and tells the orchestrator
// why.
func (st *startup) fail(why string) startStep {
	st.why = why
	return func(st *startup) startStep {
		s, sub := st.s, st.sub
		s.post(func() {
			sub.starting = false
			s.specialistFailed(sub, st.why)
		})
		return nil
	}
}

// timedOut is fail after the deadline.
func (st *startup) timedOut() startStep {
	return st.fail(st.agent + " was not ready after " + readyTimeout.String())
}

// tick waits one poll interval and reports whether time is left.
func (st *startup) tick() bool {
	time.Sleep(pollEvery)
	return time.Now().Before(st.deadline)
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

// drawn reports whether an agent has drawn anything: a line with text
// below its launch command (found by mark, the session id in it), or the
// launch line gone (a cleared or full-screen UI).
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
