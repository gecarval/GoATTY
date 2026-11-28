package main

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/hypr"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/window"
)

// A window process is a Gio window (internal/window) driven by a
// controller, which talks to the server over one connection:
//
//	open.go        opening the window process, its log
//	controller.go  the session shown, attaching, switching, the status line
//	menus.go       the session switcher, name prompt, help, skill checklist
//	actions.go     shortcuts: the controller's own, or sent to the server
//	tabs.go        the tab bar of an orchestrator's specialists

// controller decides what the window shows: sessions from the server, with
// GoaTTY's menus (switcher, help, name prompt, skill checklist) over them.
type controller struct {
	cfg  *config.Config
	conn *protocol.Client
	win  *window.Window

	mu     sync.Mutex
	remote *client.Remote // the session shown

	bar tabBar // the tab bar, when the session is an orchestrator's

	parents nameCache // orchestrator names, for a specialist's title
}

// start returns the first terminal for mode m.
func (c *controller) start(m mode) (window.Terminal, error) {
	switch {
	case m.attach != "":
		return c.attachTo(m.attach, m.sub)
	case m.create:
		if m.askName {
			return c.namePrompt(nil)
		}
		return c.createAndAttach(m.name)
	case m.auto:
		l, err := c.list()
		if err != nil {
			return nil, err
		}
		cands := make([]session.Candidate, 0, len(l))
		metas := map[*session.Meta]protocol.SessionInfo{}
		for _, s := range l {
			meta := &session.Meta{ID: s.ID, Name: s.Name, Kind: session.Kind(s.Kind),
				LastTouched: s.LastTouched, CreatedAt: s.CreatedAt}
			metas[meta] = s
			cands = append(cands, session.Candidate{Meta: meta, Attached: s.Clients > 0})
		}
		if pick := session.PickAuto(cands); pick != nil {
			return c.attachTo(pick.ID, "")
		}
		if m.askName {
			return c.namePrompt(nil)
		}
		return c.createAndAttach("")
	}
	// Manual mode: the picker; with no sessions at all, straight to a new
	// one, which asks for its name.
	l, err := c.list()
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return c.namePrompt(nil)
	}
	return c.picker(nil)
}

func (c *controller) list() ([]protocol.SessionInfo, error) {
	var l protocol.Sessions
	err := c.conn.Call(protocol.TypeListSessions, nil, &l)
	return l.Sessions, err
}

// attachTo attaches the window to a session. A session that slept through
// a reboot also gets its window back on its saved workspace (task 8.8).
func (c *controller) attachTo(name, sub string) (window.Terminal, error) {
	if l, err := c.list(); err == nil {
		key := name
		if sub != "" {
			key = sub
		}
		if s := find(l, key); s != nil && s.Sleeping && s.Workspace > 0 && hypr.Available() {
			ws := s.Workspace
			go func() {
				time.Sleep(500 * time.Millisecond) // the window must exist first
				_ = hypr.MoveToWorkspace(os.Getpid(), ws)
			}()
		}
	}
	r, err := client.Attach(c.conn, name, sub, 0, 0)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.remote = r
	c.mu.Unlock()
	r.OnSessionEvent(func(ev protocol.SessionEvent) { c.onSessionEvent(r, ev) })
	go c.reportWorkspace(r)
	return r, nil
}

// onSessionEvent handles the server's questions, messages and skill
// choices for the shown session.
func (c *controller) onSessionEvent(r *client.Remote, ev protocol.SessionEvent) {
	for c.win == nil { // the first attach comes before the window exists
		time.Sleep(50 * time.Millisecond)
	}
	switch ev.Kind {
	case "message":
		c.win.Status(ev.Message)
	case "ask":
		c.win.Ask("Orchestrator", strings.TrimSuffix(ev.Message, " [y/N]"), func(yes bool) {
			if yes {
				if err := r.Action(ev.Action); err != nil {
					c.win.Status(err.Error())
				}
			}
		})
	case "choose_skills":
		c.skillChoice(r, ev)
	}
}

// reportWorkspace tells the server which Hyprland workspace this window is
// on, so specialists' windows open there and resume puts it back (task 3.7).
func (c *controller) reportWorkspace(r *client.Remote) {
	if !hypr.Available() {
		return
	}
	for range 20 {
		time.Sleep(250 * time.Millisecond)
		select {
		case <-r.Done():
			return
		default:
		}
		ws, err := hypr.WorkspaceOf(os.Getpid(), "")
		if err != nil {
			return
		}
		if ws > 0 {
			in := r.Info()
			a := protocol.Attach{Session: in.ID, Workspace: ws}
			if in.Parent != "" {
				a = protocol.Attach{Session: in.Parent, Sub: in.ID, Workspace: ws}
			}
			_ = c.conn.Call(protocol.TypeAttach, a, nil)
			return
		}
	}
}

// createAndAttach creates a session ("" = the default name) and attaches.
func (c *controller) createAndAttach(name string) (window.Terminal, error) {
	cwd, _ := os.Getwd()
	var info protocol.SessionInfo
	if err := c.conn.Call(protocol.TypeCreateSession, protocol.CreateSession{Name: name, Cwd: cwd}, &info); err != nil {
		return nil, err
	}
	return c.attachTo(info.ID, "")
}

// later runs fn once the window exists (menus asked for while starting).
func (c *controller) later(fn func()) {
	go func() {
		for c.win == nil {
			time.Sleep(20 * time.Millisecond)
		}
		fn()
	}()
}

// show puts a terminal in the window: the old session keeps running, and
// this connection now shows the new one.
func (c *controller) show(t window.Terminal, old *client.Remote) {
	c.win.SetTerminal(t) // first: the window must never see the old one end alone
	if old != nil && window.Terminal(old) != t {
		old.Release()
	}
}

// switchTo is attachTo for a person switching sessions in this window.
func (c *controller) switchTo(id string) (window.Terminal, error) {
	r, err := client.Switch(c.conn, id)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.remote = r
	c.mu.Unlock()
	r.OnSessionEvent(func(ev protocol.SessionEvent) { c.onSessionEvent(r, ev) })
	go c.reportWorkspace(r)
	return r, nil
}

// onEnded runs when the shown terminal ends. A session left for another
// (switching, tabs) isn't an end: the window shows the new one. Otherwise
// a session's shell exited (task 1.8), and the window closes.
func (c *controller) onEnded(t window.Terminal) window.Terminal {
	if r, ok := t.(*client.Remote); ok && r.Why() == "switched" {
		if cur := c.current(); cur != nil && cur != r {
			return cur
		}
	}
	return nil
}

func (c *controller) current() *client.Remote {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remote
}

// title is the window title: goatty: <session>, or goatty: <session> › <sub>
// for a specialist's window (task 3.6).
func (c *controller) title(string) string {
	c.mu.Lock()
	r := c.remote
	c.mu.Unlock()
	if r == nil {
		return "goatty"
	}
	in := r.Info()
	if in.Parent != "" {
		if p := c.parentName(in.Parent); p != "" {
			name := in.Name
			if in.Specialist != "" {
				name += " · " + in.Specialist
			}
			return "goatty: " + p + " › " + name
		}
	}
	return "goatty: " + in.Name
}

// parentName returns an orchestrator's name, or "" until it is known. The
// title is asked for on every frame, on the window's loop, so it never waits
// on the server: the name comes from a cache filled off the loop.
func (c *controller) parentName(id string) string {
	return c.parents.get(id, c.lookupName, func() {
		if c.win != nil {
			c.win.Refresh()
		}
	})
}

// lookupName asks the server for a session's name. Off the window's loop.
func (c *controller) lookupName(id string) (string, bool) {
	l, err := c.list()
	if err != nil {
		return "", false
	}
	if p := find(l, id); p != nil {
		return p.Name, true
	}
	return "", false
}

// nameCacheTTL is how long a cached name is shown before it is asked for
// again (in the background), so a renamed orchestrator shows up.
const nameCacheTTL = 2 * time.Second

// nameCache holds session names by id for code that must not block.
type nameCache struct {
	mu     sync.Mutex
	names  map[string]cachedName
	asking map[string]bool
}

type cachedName struct {
	name string
	at   time.Time
}

// get returns the cached name for id ("" if none yet) without blocking.
// When the entry is missing or older than nameCacheTTL, lookup runs on its
// own goroutine, one at a time per id, and changed runs if the name
// changed.
func (n *nameCache) get(id string, lookup func(string) (string, bool), changed func()) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	e, ok := n.names[id]
	if (!ok || time.Since(e.at) > nameCacheTTL) && !n.asking[id] {
		if n.asking == nil {
			n.asking, n.names = map[string]bool{}, map[string]cachedName{}
		}
		n.asking[id] = true
		go func() {
			name, found := lookup(id)
			n.mu.Lock()
			old := n.names[id].name
			if found {
				n.names[id] = cachedName{name: name, at: time.Now()}
			}
			delete(n.asking, id)
			n.mu.Unlock()
			if found && name != old {
				changed()
			}
		}()
	}
	return e.name
}

// status is the right side of the status line: session · agent state ·
// windows (task 3.5).
func (c *controller) status() string {
	c.mu.Lock()
	r := c.remote
	c.mu.Unlock()
	if r == nil {
		return ""
	}
	in := r.Info()
	parts := []string{in.Name}
	if in.Agent != "" || in.State != "" {
		st := in.State
		if st == "" {
			st = "unknown"
		}
		if in.Agent != "" {
			st = in.Agent + " " + st
		}
		parts = append(parts, st)
	}
	if in.Clients > 1 {
		parts = append(parts, fmt.Sprintf("%d windows", in.Clients))
	}
	out := parts[0]
	for _, p := range parts[1:] {
		out += " · " + p
	}
	return out
}

func find(ss []protocol.SessionInfo, key string) *protocol.SessionInfo {
	if key == "" {
		return nil
	}
	for i := range ss {
		if ss[i].ID == key || ss[i].Name == key {
			return &ss[i]
		}
		if f := find(ss[i].Subs, key); f != nil {
			return f
		}
	}
	return nil
}
