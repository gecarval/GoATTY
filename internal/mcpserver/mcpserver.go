// Package mcpserver is GoATTY's MCP server: the tools agents call to see and
// drive sessions (VISION §3.4, DOCUMENTATION.md §11, tasks 4.1-4.5). Tool
// handlers never touch sessions; they call the server's API, which runs on
// its event loop.
package mcpserver

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/gecarval/GoaTTY/internal/server"
)

// Instructions reach every agent when it connects.
const Instructions = `GoATTY runs your terminal. Its tools let you list sessions, read another
terminal's screen (read_pane), type into it (send_text), ask the person for a
password or other input in a helper pane (open_input_pane), read transcripts,
and, for orchestrators, start specialists (spawn_agent). Pass caller=$GOATTY_SESSION
when your MCP client can't send the X-GoATTY-Session header.`

// Options configure the MCP server.
type Options struct {
	Listen  string // "127.0.0.1:7777"
	Token   string // "" = no token
	Version string
}

// MCP is the MCP server over a GoATTY server.
type MCP struct {
	srv  *server.Server
	opt  Options
	mcp  *mcp.Server
	http *http.Server
}

// New builds the MCP server and registers every tool.
func New(srv *server.Server, opt Options) *MCP {
	if opt.Version == "" {
		opt.Version = server.Version
	}
	m := &MCP{
		srv: srv,
		opt: opt,
		mcp: mcp.NewServer(&mcp.Implementation{Name: "goatty", Version: opt.Version},
			&mcp.ServerOptions{Instructions: Instructions}),
	}
	m.addSessionTools()
	for _, add := range extraTools {
		add(m)
	}
	return m
}

// extraTools are tool groups added by other files (helper panes,
// transcripts, skills, orchestration).
var extraTools []func(*MCP)

// Handler is the HTTP handler: the Streamable HTTP transport behind the
// token check.
func (m *MCP) Handler() http.Handler {
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return m.mcp }, nil)
	mux := http.NewServeMux()
	mux.Handle("/mcp", m.auth(h))
	mux.Handle("/mcp/", m.auth(h))
	return mux
}

// auth refuses requests without the token, when one is set (task 4.5).
func (m *MCP) auth(next http.Handler) http.Handler {
	if m.opt.Token == "" {
		return next
	}
	want := []byte("Bearer " + m.opt.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="goatty"`)
			http.Error(w, "goatty: missing or wrong MCP token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Serve listens on opt.Listen until ctx ends, then shuts down.
func (m *MCP) Serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", m.opt.Listen)
	if err != nil {
		return err
	}
	return m.ServeListener(ctx, ln)
}

// ServeListener serves on ln until ctx ends.
func (m *MCP) ServeListener(ctx context.Context, ln net.Listener) error {
	m.http = &http.Server{Handler: m.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- m.http.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = m.http.Shutdown(sctx)
		return nil
	}
}

// CallerKey returns who is calling: the X-GoATTY-Session header, else the
// caller argument (task 4.3).
func CallerKey(req *mcp.CallToolRequest, arg string) string {
	if req != nil && req.Extra != nil && req.Extra.Header != nil {
		if h := strings.TrimSpace(req.Extra.Header.Get("X-GoATTY-Session")); h != "" {
			return h
		}
	}
	return arg
}

// caller resolves the caller; required tells whether a call without one
// fails.
func (m *MCP) caller(ctx context.Context, req *mcp.CallToolRequest, arg string, required bool) (server.Caller, error) {
	key := CallerKey(req, arg)
	if key == "" && !required {
		return server.Caller{}, nil
	}
	c, err := m.srv.ResolveCaller(ctx, key)
	if err != nil && !required && errors.Is(err, server.ErrUnknownCaller) {
		return server.Caller{}, nil
	}
	return c, err
}
