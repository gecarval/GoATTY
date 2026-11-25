package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gecarval/GoaTTY/internal/agents"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/session"
)

// The tools an orchestrator uses on its own specialists, and the one a
// specialist uses to report back (tasks 7.8, 7.9).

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
