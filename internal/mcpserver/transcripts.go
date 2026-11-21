package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type readTranscriptIn struct {
	CallerArg
	Session string `json:"session" jsonschema:"session name or id"`
	Sub     string `json:"sub,omitempty" jsonschema:"a sub-session of it (A2): a specialist's transcript"`
	Tail    int    `json:"tail,omitempty" jsonschema:"only the last N entries"`
	Grep    string `json:"grep,omitempty" jsonschema:"only entries whose prompt or result matches this regular expression"`
}

type readTranscriptOut struct {
	Entries string `json:"entries" jsonschema:"<entry> blocks with <prompt> and <result>"`
}

func init() {
	extraTools = append(extraTools, func(m *MCP) {
		mcp.AddTool(m.mcp, &mcp.Tool{
			Name: "read_transcript",
			Description: "Read a session's transcript: one <entry> per shell command or agent turn, with <prompt> and <result>. " +
				"Cheaper than read_pane for catching up; secrets are already censored.",
		}, func(ctx context.Context, req *mcp.CallToolRequest, in readTranscriptIn) (*mcp.CallToolResult, readTranscriptOut, error) {
			if in.Session == "" {
				return nil, readTranscriptOut{}, errors.New("session is required")
			}
			text, err := m.srv.ReadTranscript(ctx, in.Session, in.Sub, in.Tail, in.Grep)
			return nil, readTranscriptOut{Entries: text}, err
		})
	})
}
