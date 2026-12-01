package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gecarval/GoaTTY/internal/protocol"
)

// CallerArg is in every tool's input: who is calling.
type CallerArg struct {
	Caller string `json:"caller,omitempty" jsonschema:"your session: pass $GOATTY_SESSION (or $GOATTY_PANE_ID) unless your client sends the X-GoaTTY-Session header"`
}

type listSessionsIn struct {
	CallerArg
}

type listSessionsOut struct {
	Sessions []sessionOut `json:"sessions"`
}

// subOut is a sub-session in list_sessions (one level: MCP schemas can't
// recurse).
type subOut struct {
	Name       string `json:"name"`
	Specialist string `json:"specialist,omitempty"`
	Agent      string `json:"agent,omitempty"`
	State      string `json:"state,omitempty"`
}

// sessionOut is a session in list_sessions.
type sessionOut struct {
	Name        string   `json:"name"`
	ID          string   `json:"id"`
	Kind        string   `json:"kind" jsonschema:"free, orchestrator or specialist"`
	Agent       string   `json:"agent,omitempty"`
	State       string   `json:"state,omitempty" jsonschema:"working, idle, blocked, done or unknown"`
	Command     string   `json:"command,omitempty" jsonschema:"the program in front"`
	Cwd         string   `json:"cwd,omitempty"`
	LastTouched string   `json:"last_touched_at"`
	Windows     int      `json:"windows" jsonschema:"windows showing it"`
	Subs        []subOut `json:"subs,omitempty"`
}

func toSessionOut(in protocol.SessionInfo) sessionOut {
	o := sessionOut{Name: in.Name, ID: in.ID, Kind: in.Kind, Agent: in.Agent, State: in.State,
		Command: in.Command, Cwd: in.Cwd, LastTouched: in.LastTouched.Format("2006-01-02T15:04:05Z07:00"),
		Windows: in.Clients}
	for _, s := range in.Subs {
		o.Subs = append(o.Subs, subOut{Name: s.Name, Specialist: s.Specialist, Agent: s.Agent, State: s.State})
	}
	return o
}

type newSessionIn struct {
	CallerArg
	Name string `json:"name,omitempty" jsonschema:"the session's name; empty takes the next default, like C1"`
	Cwd  string `json:"cwd,omitempty" jsonschema:"folder the shell starts in; default your home folder"`
}

type newSessionOut struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type readPaneIn struct {
	CallerArg
	Session string `json:"session" jsonschema:"session name or id"`
	Sub     string `json:"sub,omitempty" jsonschema:"a sub-session of it (A2), to read a specialist's terminal"`
	Lines   int    `json:"lines,omitempty" jsonschema:"how many lines, default 50"`
}

type readPaneOut struct {
	Text string `json:"text"`
}

type sendTextIn struct {
	CallerArg
	Session string `json:"session" jsonschema:"session name or id"`
	Sub     string `json:"sub,omitempty" jsonschema:"a sub-session of it (A2)"`
	Text    string `json:"text" jsonschema:"what to type; it arrives as one paste"`
	Submit  bool   `json:"submit,omitempty" jsonschema:"also press Enter"`
}

type okOut struct {
	OK bool `json:"ok"`
}

func (m *MCP) addSessionTools() {
	mcp.AddTool(m.mcp, &mcp.Tool{
		Name:        "list_sessions",
		Description: "List GoaTTY's sessions as a tree: names, orchestrator or free, agent, state, last touched, open windows, sub-sessions.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listSessionsIn) (*mcp.CallToolResult, listSessionsOut, error) {
		ss, err := m.srv.ListSessions(ctx)
		out := listSessionsOut{Sessions: []sessionOut{}}
		for _, s := range ss {
			out.Sessions = append(out.Sessions, toSessionOut(s))
		}
		return nil, out, err
	})

	mcp.AddTool(m.mcp, &mcp.Tool{
		Name:        "new_session",
		Description: "Create a session running a shell. Returns its name.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in newSessionIn) (*mcp.CallToolResult, newSessionOut, error) {
		info, err := m.srv.NewSession(ctx, in.Name, in.Cwd)
		return nil, newSessionOut{Name: info.Name, ID: info.ID}, err
	})

	mcp.AddTool(m.mcp, &mcp.Tool{
		Name:        "read_pane",
		Description: "Return the last lines of a session's terminal (scrollback included) as plain text without colours.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in readPaneIn) (*mcp.CallToolResult, readPaneOut, error) {
		if in.Session == "" {
			return nil, readPaneOut{}, errors.New("session is required")
		}
		text, err := m.srv.ReadPane(ctx, in.Session, in.Sub, in.Lines)
		return nil, readPaneOut{Text: text}, err
	})

	mcp.AddTool(m.mcp, &mcp.Tool{
		Name:        "send_text",
		Description: "Type text into a session's terminal as one paste (bracketed when the program supports it); submit=true also presses Enter.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in sendTextIn) (*mcp.CallToolResult, okOut, error) {
		if in.Session == "" {
			return nil, okOut{}, errors.New("session is required")
		}
		if in.Text == "" && !in.Submit {
			return nil, okOut{}, errors.New("text is empty")
		}
		by := "agent"
		if c, err := m.caller(ctx, req, in.Caller, false); err == nil && c.Kind == "orchestrator" {
			by = "orchestrator"
		}
		err := m.srv.SendText(ctx, by, in.Session, in.Sub, in.Text, in.Submit)
		return nil, okOut{OK: err == nil}, err
	})
}
