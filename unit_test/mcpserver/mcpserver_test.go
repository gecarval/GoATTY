package mcpserver_test

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/mcpserver"
	"github.com/gecarval/GoaTTY/internal/server"
)

// env runs a GoaTTY server and its MCP server for one test and returns the
// MCP URL.
func env(t *testing.T, token string) (string, *server.Server) {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Shell = "/bin/sh"
	t.Setenv("PS1", "$ ")
	srv := server.New(server.Options{Config: cfg, Socket: filepath.Join(dir, "s.sock"),
		StateDir: dir, Logger: log.New(io.Discard, "", 0), MCPToken: token})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	go func() { srv.Serve(ctx); done <- struct{}{} }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	m := mcpserver.New(srv, mcpserver.Options{Listen: ln.Addr().String(), Token: token})
	go func() { m.ServeListener(ctx, ln); done <- struct{}{} }()
	t.Cleanup(func() { cancel(); <-done; <-done })
	return "http://" + ln.Addr().String() + "/mcp", srv
}

type headerRT struct {
	h  http.Header
	rt http.RoundTripper
}

func (h headerRT) RoundTrip(r *http.Request) (*http.Response, error) {
	for k, v := range h.h {
		r.Header[k] = v
	}
	return h.rt.RoundTrip(r)
}

func connect(t *testing.T, url string, header http.Header) *mcp.ClientSession {
	t.Helper()
	cl := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	tr := &mcp.StreamableClientTransport{Endpoint: url,
		HTTPClient: &http.Client{Transport: headerRT{h: header, rt: http.DefaultTransport}}}
	cs, err := cl.Connect(context.Background(), tr, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if out != nil && !res.IsError {
		b, _ := json.Marshal(res.StructuredContent)
		if err := json.Unmarshal(b, out); err != nil {
			t.Fatal(err)
		}
	}
	return res
}

func errText(res *mcp.CallToolResult) string {
	if !res.IsError || len(res.Content) == 0 {
		return ""
	}
	if tc, ok := res.Content[0].(*mcp.TextContent); ok {
		return tc.Text
	}
	return ""
}

func TestSessionTools(t *testing.T) {
	url, _ := env(t, "")
	cs := connect(t, url, nil)

	var created struct{ Name string }
	call(t, cs, "new_session", map[string]any{"name": "infra"}, &created)
	if created.Name != "infra" {
		t.Fatalf("new_session gave %q", created.Name)
	}
	var list struct {
		Sessions []struct{ Name string }
	}
	call(t, cs, "list_sessions", nil, &list)
	if len(list.Sessions) != 1 || list.Sessions[0].Name != "infra" {
		t.Fatalf("list_sessions: %+v", list)
	}

	call(t, cs, "send_text", map[string]any{"session": "infra", "text": "echo goat-$((40+2))", "submit": true}, nil)
	deadline := time.Now().Add(5 * time.Second)
	var pane struct{ Text string }
	for time.Now().Before(deadline) {
		call(t, cs, "read_pane", map[string]any{"session": "infra", "lines": 5}, &pane)
		if strings.Contains(pane.Text, "goat-42") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(pane.Text, "goat-42") {
		t.Fatalf("read_pane never showed the command's output: %q", pane.Text)
	}
	if strings.Contains(pane.Text, "\x1b") {
		t.Fatalf("read_pane kept escape codes: %q", pane.Text)
	}

	if e := errText(call(t, cs, "read_pane", map[string]any{"session": "nope"}, nil)); !strings.Contains(e, `no session "nope"`) {
		t.Fatalf("missing session error = %q", e)
	}
}

func TestToken(t *testing.T) {
	url, _ := env(t, "s3cret")
	// Without the token: refused before MCP even starts.
	resp, err := http.Post(url, "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", resp.StatusCode)
	}
	// With it: works.
	cs := connect(t, url, http.Header{"Authorization": {"Bearer s3cret"}})
	call(t, cs, "list_sessions", nil, nil)

	// A program GoaTTY starts gets the token in its environment, and it is
	// censored on its way out to an agent.
	call(t, cs, "new_session", map[string]any{"name": "t"}, nil)
	call(t, cs, "send_text", map[string]any{"session": "t", "text": "echo tok=$GOATTY_MCP_TOKEN", "submit": true}, nil)
	var pane struct{ Text string }
	for range 100 {
		call(t, cs, "read_pane", map[string]any{"session": "t"}, &pane)
		if strings.Contains(pane.Text, "s3cret") {
			t.Fatalf("the token reached an agent: %q", pane.Text)
		}
		if strings.Contains(pane.Text, "tok=«redacted:GOATTY_MCP_TOKEN»") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("GOATTY_MCP_TOKEN not set: %q", pane.Text)
}

func TestCallerFromHeader(t *testing.T) {
	url, srv := env(t, "")
	cs := connect(t, url, nil)
	var created struct{ Name, ID string }
	call(t, cs, "new_session", map[string]any{"name": "who"}, &created)
	c, err := srv.ResolveCaller(context.Background(), created.ID)
	if err != nil || c.Name != "who" {
		t.Fatalf("ResolveCaller: %+v %v", c, err)
	}
	req := &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: http.Header{"X-Goatty-Session": {created.ID}}}}
	if got := mcpserver.CallerKey(req, "other"); got != created.ID {
		t.Fatalf("header caller = %q", got)
	}
	if got := mcpserver.CallerKey(nil, "arg"); got != "arg" {
		t.Fatalf("argument caller = %q", got)
	}
}
