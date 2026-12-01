package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gecarval/GoaTTY/internal/server"
)

type openInputPaneIn struct {
	CallerArg
	Command string `json:"command" jsonschema:"the shell command that needs the person's input, e.g. sudo pacman -S go"`
	Reason  string `json:"reason" jsonschema:"why, shown to the person in the notification and above the pane"`
}

func init() {
	extraTools = append(extraTools, func(m *MCP) {
		mcp.AddTool(m.mcp, &mcp.Tool{
			Name: "open_input_pane",
			Description: "Run a command that needs the person to type something (a sudo or SSH password, a y/n prompt) " +
				"in a helper pane of your window. GoaTTY notifies the person, waits for the command to finish, closes the " +
				"pane and returns the exit code and the last lines of output. You never see what they typed. Agents can't run there.",
		}, func(ctx context.Context, req *mcp.CallToolRequest, in openInputPaneIn) (*mcp.CallToolResult, server.InputResult, error) {
			r, err := m.srv.OpenInputPane(ctx, CallerKey(req, in.Caller), in.Command, in.Reason)
			return nil, r, err
		})
	})
}
