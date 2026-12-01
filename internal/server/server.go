// Package server is the goatty daemon: it owns every session and terminal,
// and windows attach to it over a Unix socket (VISION §3.4, tasks 2.2-2.6).
//
// One goroutine, the event loop, owns the sessions (design rule 1): every
// change runs as a closure on it (Server.call). Terminals are read and
// written through their own locks, so a window's frames are made on that
// window's writer goroutine without holding up the loop.
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/hypr"
	"github.com/gecarval/GoATTY/internal/notify"
	"github.com/gecarval/GoATTY/internal/protocol"
	"github.com/gecarval/GoATTY/internal/redact"
	"github.com/gecarval/GoATTY/internal/skills"
)

// Server is the daemon.
type Server struct {
	cfg        *config.Config
	log        *log.Logger
	mcpToken   string
	notify     func(title, body string)
	notifyOpen func(title, body string, open func()) // with an Open button
	redactor   *redact.Redactor
	lib        *skills.Library
	configDir  string
	openWindow func(workspace int, argv []string) error
	sockPath   string
	stateDir   string

	loop chan func()
	quit chan struct{}

	// Owned by the loop.
	sessions []*sess // top level, in creation order
	clients  map[*client]struct{}

	// Hooks for later parts (MCP, transcripts, agents) set before Serve.
	hooks Hooks

	wg sync.WaitGroup
}

// Hooks let other parts of GoATTY watch the server.
type Hooks struct {
	// SessionEnded runs on the loop when a session's main program exited.
	SessionEnded func(id string)
	// HelperDone runs on the loop when a helper pane's program ended: what
	// it ran, who asked, and the exit code (never what was typed).
	HelperDone func(sessionID, command, by string, code int)
}

// Options configure a server.
type Options struct {
	Config   *config.Config
	Socket   string // "" = config.SocketPath()
	StateDir string // "" = config.StateDir()
	Logger   *log.Logger
	// ConfigDir holds skills, specialists, tags.yaml; "" = config.Dir().
	ConfigDir string
	// OpenWindow opens a window running argv on a Hyprland workspace without
	// focus; nil uses hyprctl.
	OpenWindow func(workspace int, argv []string) error
	// Notify shows a desktop notification; nil uses notify-send.
	Notify func(title, body string)
	// MCPToken is handed to every program in GOATTY_MCP_TOKEN, so agents
	// GoATTY starts can send it (task 4.5).
	MCPToken string
}

// New returns a server; Serve runs it.
func New(o Options) *Server {
	if o.Config == nil {
		o.Config = config.Default()
	}
	if o.Socket == "" {
		o.Socket = config.SocketPath()
	}
	if o.StateDir == "" {
		o.StateDir = config.StateDir()
	}
	if testing.Testing() {
		// A test never reaches the desktop: no notifications, no windows,
		// whatever its options say about the real ones.
		if o.Notify == nil {
			o.Notify = func(string, string) {}
		}
		if o.OpenWindow == nil {
			o.OpenWindow = func(int, []string) error { return nil }
		}
	}
	if o.ConfigDir == "" {
		o.ConfigDir = config.Dir()
	}
	if o.OpenWindow == nil {
		o.OpenWindow = hypr.OpenSilently
	}
	notifyOpen := func(title, body string, open func()) { o.Notify(title, body) }
	if o.Notify == nil {
		o.Notify = notify.Send
		notifyOpen = notify.SendWithOpen
	}
	if o.Logger == nil {
		o.Logger = log.New(os.Stderr, "goatty server: ", log.LstdFlags)
	}
	s := &Server{
		cfg:        o.Config,
		log:        o.Logger,
		mcpToken:   o.MCPToken,
		notify:     o.Notify,
		notifyOpen: notifyOpen,
		configDir:  o.ConfigDir,
		openWindow: o.OpenWindow,
		sockPath:   o.Socket,
		stateDir:   o.StateDir,
		loop:       make(chan func(), 256),
		quit:       make(chan struct{}),
		clients:    map[*client]struct{}{},
	}
	s.newRedactor()
	s.loadSkills()
	return s
}

// ErrRunning is returned when another server already listens on the socket.
var ErrRunning = errors.New("a goatty server is already running")

// listen opens the socket: its folder 0700, the socket 0600 (task 2.2).
func (s *Server) listen() (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(s.sockPath), 0o700); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", s.sockPath, time.Second); err == nil {
		c.Close()
		return nil, ErrRunning
	}
	_ = os.Remove(s.sockPath) // a stale socket from a crash blocks Listen
	ln, err := net.Listen("unix", s.sockPath)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(s.sockPath, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// Serve runs the server until ctx ends, then shuts down: every terminal is
// hung up and the socket removed (task R.2).
func (s *Server) Serve(ctx context.Context) error {
	if err := os.MkdirAll(s.stateDir, 0o700); err != nil {
		return err
	}
	ln, err := s.listen()
	if err != nil {
		return err
	}
	s.loadSaved()
	s.log.Printf("listening on %s", s.sockPath)
	go s.accept(ln)
	s.watchSkills(ctx)

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	snaps := time.NewTicker(snapEvery)
	defer snaps.Stop()
	for {
		select {
		case fn := <-s.loop:
			fn()
		case <-tick.C:
			s.poll()
		case <-snaps.C:
			s.snapshotAll()
		case <-ctx.Done():
			s.shutdown(ln)
			return nil
		}
	}
}

func (s *Server) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.serveConn(c)
		}()
	}
}

// shutdown ends every session and closes the socket.
func (s *Server) shutdown(ln net.Listener) {
	s.log.Printf("shutting down")
	s.snapshotAll() // a stop is not an exit: sessions come back (task 8.2)
	close(s.quit)
	ln.Close()
	_ = os.Remove(s.sockPath)
	for c := range s.clients {
		c.close()
	}
	var waits []<-chan struct{}
	for _, se := range s.allSessions() {
		for _, p := range se.panes() {
			p.Close()
			waits = append(waits, p.Done())
		}
	}
	deadline := time.After(3 * time.Second)
	for _, w := range waits {
		select {
		case <-w:
		case <-deadline:
		}
	}
	for _, se := range s.allSessions() {
		for _, p := range se.panes() {
			p.Kill()
		}
	}
}

// post runs fn on the loop later.
func (s *Server) post(fn func()) {
	select {
	case s.loop <- fn:
	case <-s.quit:
	}
}

// call runs fn on the loop and waits. It must not be called from the loop.
func (s *Server) call(fn func()) error {
	done := make(chan struct{})
	select {
	case s.loop <- func() { fn(); close(done) }:
	case <-s.quit:
		return errShuttingDown
	}
	select {
	case <-done:
		return nil
	case <-s.quit:
		return errShuttingDown
	}
}

var errShuttingDown = errors.New("the server is shutting down")

// Call runs fn on the event loop with a timeout, for code outside the
// package (the MCP bridge, task 4.2).
func (s *Server) Call(ctx context.Context, fn func()) error {
	done := make(chan struct{})
	select {
	case s.loop <- func() { fn(); close(done) }:
	case <-s.quit:
		return errShuttingDown
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-s.quit:
		return errShuttingDown
	case <-ctx.Done():
		return fmt.Errorf("the server is busy: %w", ctx.Err())
	}
}

// serveConn reads one connection's requests.
func (s *Server) serveConn(nc net.Conn) {
	conn := protocol.NewConn(nc)
	c := newClient(s, conn)
	if err := s.call(func() { s.clients[c] = struct{}{} }); err != nil {
		nc.Close()
		return
	}
	go c.writeLoop()
	defer func() {
		_ = s.call(func() {
			s.detach(c)
			delete(s.clients, c)
		})
		c.close()
	}()

	hello := false
	for {
		m, err := conn.Recv()
		if err != nil {
			return
		}
		if !hello && m.Type != protocol.TypeHello {
			_ = conn.Send(protocol.ReplyTo(m, nil, errors.New("say hello first")))
			return
		}
		hello = true
		var reply protocol.Msg
		var hasReply bool
		if err := s.call(func() { reply, hasReply = s.handle(c, m) }); err != nil {
			return
		}
		if hasReply {
			if err := conn.Send(reply); err != nil {
				return
			}
		}
	}
}
