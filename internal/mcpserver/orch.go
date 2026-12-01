package mcpserver

import (
	"context"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gecarval/GoATTY/internal/server"
)

type listSpecialistsIn struct{ CallerArg }

type listSpecialistsOut struct {
	Specialists []server.SpecialistOut `json:"specialists"`
}

type spawnAgentIn struct {
	CallerArg
	Specialist string   `json:"specialist" jsonschema:"a profile from list_specialists"`
	Task       string   `json:"task" jsonschema:"what to do, where, and how to check it is done"`
	Skills     []string `json:"skills,omitempty" jsonschema:"skills to load; every one must carry the specialist's subtag; empty = the profile's defaults"`
}

type subIn struct {
	CallerArg
	Sub string `json:"sub" jsonschema:"one of your specialists' sub-sessions, like A2"`
}

type sendTaskIn struct {
	CallerArg
	Sub  string `json:"sub" jsonschema:"one of your specialists' sub-sessions, like A2"`
	Task string `json:"task" jsonschema:"the follow-up task"`
}

type listSubsIn struct{ CallerArg }

type listSubsOut struct {
	Subsessions []server.SubInfo `json:"subsessions"`
}

type reportIn struct {
	CallerArg
	Summary string `json:"summary" jsonschema:"what you did and what is left"`
	Status  string `json:"status,omitempty" jsonschema:"how it went: done, failed, partial"`
}

type listSkillsIn struct {
	CallerArg
	Subtag string `json:"subtag,omitempty" jsonschema:"for orchestrators: the subtag to list"`
}

type skillsOut struct {
	Skills []server.SkillOut `json:"skills"`
}

type readSkillIn struct {
	CallerArg
	Name string `json:"name" jsonschema:"the skill's name"`
}

type readSkillOut struct {
	Text string `json:"text" jsonschema:"the SKILL.md"`
}

type searchSkillsIn struct {
	CallerArg
	Tag    string `json:"tag,omitempty" jsonschema:"every subtag under this tag, like frontend"`
	Subtag string `json:"subtag,omitempty"`
	Text   string `json:"text,omitempty" jsonschema:"words in the name or description"`
}

func init() {
	extraTools = append(extraTools, func(m *MCP) {
		mcp.AddTool(m.mcp, &mcp.Tool{Name: "list_specialists",
			Description: "List the specialist profiles: name, description, subtag, agent and default skills."},
			func(ctx context.Context, req *mcp.CallToolRequest, in listSpecialistsIn) (*mcp.CallToolResult, listSpecialistsOut, error) {
				out, err := m.srv.ListSpecialists(ctx)
				return nil, listSpecialistsOut{Specialists: out}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "spawn_agent",
			Description: "Orchestrators only: start a specialist in a new sub-session of your session, in its own window on your " +
				"workspace, and send it the task. Returns the sub-session's name and transcript path."},
			func(ctx context.Context, req *mcp.CallToolRequest, in spawnAgentIn) (*mcp.CallToolResult, server.SpawnResult, error) {
				r, err := m.srv.SpawnAgent(ctx, CallerKey(req, in.Caller), in.Specialist, in.Task, in.Skills)
				return nil, r, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "send_task",
			Description: "Orchestrators only: give one of your specialists a follow-up task."},
			func(ctx context.Context, req *mcp.CallToolRequest, in sendTaskIn) (*mcp.CallToolResult, okOut, error) {
				if in.Task == "" {
					return nil, okOut{}, errors.New("task is empty")
				}
				err := m.srv.SendTask(ctx, CallerKey(req, in.Caller), in.Sub, in.Task)
				return nil, okOut{OK: err == nil}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "list_subsessions",
			Description: "List your specialists: state, skills, last report and transcript path."},
			func(ctx context.Context, req *mcp.CallToolRequest, in listSubsIn) (*mcp.CallToolResult, listSubsOut, error) {
				out, err := m.srv.ListSubsessions(ctx, CallerKey(req, in.Caller))
				if out == nil {
					out = []server.SubInfo{}
				}
				return nil, listSubsOut{Subsessions: out}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "close_subsession",
			Description: "Close one of your specialists. Allowed but discouraged: an open specialist keeps its context."},
			func(ctx context.Context, req *mcp.CallToolRequest, in subIn) (*mcp.CallToolResult, okOut, error) {
				err := m.srv.CloseSubsession(ctx, CallerKey(req, in.Caller), in.Sub)
				return nil, okOut{OK: err == nil}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "report_result",
			Description: "Specialists: mark yourself done and deliver a summary to your orchestrator. You stay open for follow-ups."},
			func(ctx context.Context, req *mcp.CallToolRequest, in reportIn) (*mcp.CallToolResult, okOut, error) {
				if in.Summary == "" {
					return nil, okOut{}, errors.New("summary is empty")
				}
				err := m.srv.ReportResult(ctx, CallerKey(req, in.Caller), in.Summary, in.Status)
				return nil, okOut{OK: err == nil}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "list_skills",
			Description: "A specialist gets the skills it loaded; an orchestrator gets the skills with a subtag."},
			func(ctx context.Context, req *mcp.CallToolRequest, in listSkillsIn) (*mcp.CallToolResult, skillsOut, error) {
				out, err := m.srv.ListSkills(ctx, CallerKey(req, in.Caller), in.Subtag)
				return nil, skillsOut{Skills: out}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "read_skill",
			Description: "Return a skill's SKILL.md, if you may load it."},
			func(ctx context.Context, req *mcp.CallToolRequest, in readSkillIn) (*mcp.CallToolResult, readSkillOut, error) {
				text, err := m.srv.ReadSkill(ctx, CallerKey(req, in.Caller), in.Name)
				return nil, readSkillOut{Text: text}, err
			})

		mcp.AddTool(m.mcp, &mcp.Tool{Name: "search_skills",
			Description: "For orchestrators: find skills by tag, subtag or text."},
			func(ctx context.Context, req *mcp.CallToolRequest, in searchSkillsIn) (*mcp.CallToolResult, skillsOut, error) {
				out, err := m.srv.SearchSkills(ctx, CallerKey(req, in.Caller), in.Tag, in.Subtag, in.Text)
				return nil, skillsOut{Skills: out}, err
			})

		m.mcp.AddResourceTemplate(&mcp.ResourceTemplate{
			URITemplate: "skill://{name}", Name: "skill", MIMEType: "text/markdown",
			Description: "A skill's SKILL.md, scoped to the caller (X-GoATTY-Session header).",
		}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			name := req.Params.URI[len("skill://"):]
			caller := ""
			if req.Extra != nil && req.Extra.Header != nil {
				caller = req.Extra.Header.Get("X-GoATTY-Session")
			}
			text, err := m.srv.ReadSkill(ctx, caller, name)
			if err != nil {
				return nil, err
			}
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: req.Params.URI, MIMEType: "text/markdown", Text: text}}}, nil
		})
	})
}
