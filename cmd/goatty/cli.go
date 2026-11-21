package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/mcpserver"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/server"
	"github.com/gecarval/GoaTTY/internal/session"
)

// cmdLs prints the session tree.
func cmdLs() error {
	c, err := client.Dial("cli")
	if err != nil {
		return err
	}
	defer c.Close()
	var l protocol.Sessions
	if err := c.Call(protocol.TypeListSessions, nil, &l); err != nil {
		return err
	}
	fmt.Print(formatTree(l.Sessions, time.Now()))
	return nil
}

// formatTree renders sessions like DOCUMENTATION.md §4.
func formatTree(ss []protocol.SessionInfo, now time.Time) string {
	var b strings.Builder
	for _, s := range ss {
		mark := " "
		switch {
		case s.Kind == string(session.Orchestrator):
			mark = "★"
		case s.Sleeping:
			mark = "◌"
		case s.Clients > 0:
			mark = "●"
		}
		fmt.Fprintf(&b, "%s %-21s %-8s %-9s %s\n", mark, s.Name, program(s), s.State, session.Ago(s.LastTouched, now))
		for _, sub := range s.Subs {
			name := sub.Name
			if sub.Specialist != "" {
				name += " · " + sub.Specialist
			}
			fmt.Fprintf(&b, "  ◆ %-19s %-8s %s\n", name, program(sub), sub.State)
		}
	}
	return strings.ReplaceAll(b.String(), " \n", "\n")
}

func program(s protocol.SessionInfo) string {
	if s.Agent != "" {
		return s.Agent
	}
	return s.Command
}

// cmdKill ends a session.
func cmdKill(name string) error {
	c, err := client.Dial("cli")
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(protocol.TypeKillSession, protocol.KillSession{Session: name}, nil)
}

// cmdServer runs the server in the foreground until SIGTERM or SIGINT.
func cmdServer(cfg *config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	signal.Ignore(syscall.SIGHUP) // never die with the terminal that started us
	token, err := cfg.MCPToken()
	if err != nil {
		return err
	}
	logger := log.New(os.Stderr, "goatty server: ", log.LstdFlags)
	srv := server.New(server.Options{Config: cfg, Logger: logger, MCPToken: token})
	m := mcpserver.New(srv, mcpserver.Options{Listen: cfg.MCP.Listen, Token: token})
	go func() {
		if err := m.Serve(ctx); err != nil {
			logger.Printf("MCP server on %s: %v (agents can't reach GoaTTY's tools)", cfg.MCP.Listen, err)
		} else {
			logger.Printf("MCP server stopped")
		}
	}()
	logger.Printf("MCP server on http://%s/mcp", cfg.MCP.Listen)
	return srv.Serve(ctx)
}

// cmdReportState sends an agent state from a hook. It reads the pane from
// $GOATTY_PANE_ID, and a hook's JSON on stdin when there is one (Claude
// Code's session_id and transcript_path, AGY's conversationId).
func cmdReportState(args []string) error {
	if len(args) == 0 {
		return errUsage("report-state needs a state: working, idle, blocked or done")
	}
	r := protocol.ReportState{State: args[0], PaneID: os.Getenv("GOATTY_PANE_ID")}
	switch r.State {
	case "working", "idle", "blocked", "done":
	default:
		return errUsage(fmt.Sprintf("report-state: %q is not working, idle, blocked or done", r.State))
	}
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--agent" && i+1 < len(args):
			r.Agent = args[i+1]
			i++
		case args[i] == "--session-id" && i+1 < len(args):
			r.AgentSession = args[i+1]
			i++
		default:
			return errUsage(fmt.Sprintf("report-state: unexpected %q", args[i]))
		}
	}
	if r.PaneID == "" {
		return nil // not inside GoaTTY: hooks stay quiet
	}
	if !term.IsTerminal(os.Stdin.Fd()) {
		readHookJSON(os.Stdin, &r)
	}
	c, err := client.Dial("hook")
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Call(protocol.TypeReportState, r, nil)
}

// readHookJSON fills the agent's session id and transcript from a hook's
// input, when it has them.
func readHookJSON(in io.Reader, r *protocol.ReportState) {
	data, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil || len(data) == 0 {
		return
	}
	var h struct {
		SessionID      string `json:"session_id"`
		ConversationID string `json:"conversationId"`
		TranscriptPath string `json:"transcript_path"`
		Event          string `json:"hook_event_name"`
		Prompt         string `json:"prompt"`
		Message        string `json:"message"`
	}
	if json.Unmarshal(data, &h) != nil {
		return
	}
	if r.AgentSession == "" {
		r.AgentSession = h.SessionID
		if r.AgentSession == "" {
			r.AgentSession = h.ConversationID
		}
	}
	if r.Transcript == "" {
		r.Transcript = h.TranscriptPath
	}
	r.Event, r.Prompt, r.Message = h.Event, h.Prompt, h.Message
}

// cmdLog prints a transcript (task 6.4).
func cmdLog(args []string) error {
	return logCommand(args)
}
