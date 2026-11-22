package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"gioui.org/app"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/hypr"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/ui"
	"github.com/gecarval/GoaTTY/internal/window"
)

// mode is what a window opens on.
type mode struct {
	auto    bool   // --auto: last touched unattached session, else a new one
	askName bool   // ask for a new session's name
	create  bool   // goatty new
	name    string // the new session's name
	attach  string // goatty attach <name>
	sub     string // --sub
}

// openWindow runs the window side of GoaTTY: connect, choose a session,
// show it. It returns when the window closes.
func openWindow(cfg *config.Config, m mode) error {
	conn, err := client.Connect("window")
	if err != nil {
		return err
	}
	ctl := &controller{cfg: cfg, conn: conn}
	// Fail on the command line, before a window opens, when the session
	// doesn't exist.
	if m.attach != "" {
		var l protocol.Sessions
		if err := conn.Call(protocol.TypeListSessions, nil, &l); err != nil {
			return err
		}
		if find(l.Sessions, m.attach) == nil && find(l.Sessions, m.sub) == nil {
			return fmt.Errorf("no session %q (goatty ls lists them)", m.attach)
		}
	}
	first, err := ctl.start(m)
	if err != nil {
		return err
	}
	return runWindow(func() error {
		ctl.win = window.New(window.Options{
			Config:    cfg,
			Title:     "goatty",
			TitleFunc: ctl.title,
			Status:    ctl.status,
			OnAction:  ctl.onAction,
			OnEnded:   ctl.onEnded,
			Tabs:      ctl.tabs,
			OnTab:     ctl.showTab,
		})
		if cfg.Specialists.Show == "tabs" {
			go ctl.watchTabs()
		}
		return ctl.win.Run(first)
	})
}

// runWindow runs fn on a goroutine and the Gio main loop here.
func runWindow(fn func() error) error {
	errc := make(chan error, 1)
	go func() {
		err := fn()
		errc <- err
		if err != nil {
			fmt.Fprintln(os.Stderr, "goatty:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
	return <-errc
}

// openPage shows the under-construction page in a window, in-process.
func openPage(cfg *config.Config) error {
	return runWindow(func() error {
		var local atomic.Pointer[window.Local]
		prog := pane.NewProgram(ui.NewSimplePage("This app is under construction"), 80, 24, func() {
			if l := local.Load(); l != nil {
				l.Changed()
			}
		})
		local.Store(window.NewLocal(prog))
		return window.Run(local.Load(), window.Options{Config: cfg, Title: "goatty"})
	})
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

// controller decides what the window shows: GoaTTY's screens (picker, name
// prompt, help) and sessions from the server.
type controller struct {
	cfg  *config.Config
	conn *protocol.Client
	win  *window.Window

	mu     sync.Mutex
	remote *client.Remote // the session shown, or the one a screen covers
	screen *screen        // the GoaTTY screen shown, if any
}

// screen is one of GoaTTY's own screens shown in the window.
type screen struct {
	prog  *pane.Program
	local *window.Local
	model any
	// back is the terminal to return to when the screen is cancelled.
	back window.Terminal
	kind string // "picker", "name", "help"
}

// teaModel is a Bubble Tea model.
type teaModel = tea.Model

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
		c.win.SetTerminal(c.show("skills", ui.NewSkillPicker(ev.Message, ev.Options, ev.Selected), r))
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

// show runs a Bubble Tea model as the window's terminal.
func (c *controller) show(kind string, model teaModel, back window.Terminal) window.Terminal {
	var local atomic.Pointer[window.Local]
	prog := pane.NewProgram(model, 80, 24, func() {
		if l := local.Load(); l != nil {
			l.Changed()
		}
	})
	l := window.NewLocal(prog)
	local.Store(l)
	c.mu.Lock()
	c.screen = &screen{prog: prog, local: l, model: model, back: back, kind: kind}
	c.mu.Unlock()
	return l
}

// picker shows the session picker; back is where Esc returns (nil: close).
func (c *controller) picker(back window.Terminal) (window.Terminal, error) {
	l, err := c.list()
	if err != nil {
		return nil, err
	}
	kill := func(id string) ([]protocol.SessionInfo, error) {
		if err := c.conn.Call(protocol.TypeKillSession, protocol.KillSession{Session: id}, nil); err != nil {
			return nil, err
		}
		l, err := c.list()
		// The killed session may take a moment to go: leave it out.
		out := l[:0]
		for _, s := range l {
			if s.ID != id {
				out = append(out, s)
			}
		}
		return out, err
	}
	return c.show("picker", ui.NewPicker(l, kill), back), nil
}

// namePrompt asks for a new session's name, with the next default.
func (c *controller) namePrompt(back window.Terminal) (window.Terminal, error) {
	l, err := c.list()
	if err != nil {
		return nil, err
	}
	var letters, names []string
	var walk func([]protocol.SessionInfo)
	walk = func(ss []protocol.SessionInfo) {
		for _, s := range ss {
			letters = append(letters, s.Letter)
			names = append(names, s.Name)
			walk(s.Subs)
		}
	}
	walk(l)
	def := session.DefaultName(session.NextLetter(letters))
	return c.show("name", ui.NewNamePrompt(def, names), back), nil
}

// onEnded picks what comes after a terminal ends: the next screen, the
// chosen session, or nothing (the window closes).
func (c *controller) onEnded(t window.Terminal) window.Terminal {
	c.mu.Lock()
	sc := c.screen
	r := c.remote
	c.mu.Unlock()

	if sc == nil || sc.local != t {
		// A session ended: its shell exited (task 1.8). Close the window.
		return nil
	}
	c.mu.Lock()
	c.screen = nil
	c.mu.Unlock()
	next, err := c.afterScreen(sc)
	if err != nil {
		if c.win != nil {
			c.win.Status(err.Error())
		}
		if sc.back != nil {
			return sc.back
		}
		return nil
	}
	if next != nil && sc.back != nil && sc.back != next && r != nil && window.Terminal(r) == sc.back {
		// Switched to another session: attaching moved this connection, and
		// the old session keeps running.
		r.Release()
	}
	return next
}

// afterScreen reads a finished screen's result.
func (c *controller) afterScreen(sc *screen) (window.Terminal, error) {
	final, _ := sc.prog.Result()
	switch m := final.(type) {
	case *ui.Picker:
		switch m.Choice.Kind {
		case "attach":
			if r := c.current(); r != nil && r.Info().ID == m.Choice.ID && sc.back == window.Terminal(r) {
				return r, nil
			}
			if sc.back != nil {
				return c.switchTo(m.Choice.ID) // from another session: may swap windows
			}
			return c.attachTo(m.Choice.ID, "")
		case "new":
			return c.namePrompt(sc.back)
		}
		return sc.back, nil
	case *ui.NamePrompt:
		if m.Name == "" {
			return sc.back, nil
		}
		return c.createAndAttach(m.Name)
	case *ui.Help:
		return sc.back, nil
	case *ui.SkillPicker:
		chosen := m.Chosen
		if !m.Done {
			chosen = nil // Esc: keep the suggested skills
		}
		if r := c.current(); r != nil && chosen != nil {
			if err := r.Action("set_skills", chosen...); err != nil {
				return sc.back, err
			}
		} else if r != nil {
			_ = r.Action("set_skills_default")
		}
		return sc.back, nil
	}
	return sc.back, nil
}

func (c *controller) current() *client.Remote {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remote
}

// onAction handles shortcuts the window leaves to us.
func (c *controller) onAction(a string) bool {
	c.mu.Lock()
	onScreen := c.screen != nil
	c.mu.Unlock()
	if onScreen {
		return a == "help" // no switching from inside a GoaTTY screen
	}
	cur := c.win.Terminal()
	switch a {
	case "session_picker":
		t, err := c.picker(cur)
		if err != nil {
			c.win.Status(err.Error())
			return true
		}
		c.win.SetTerminal(t)
		return true
	case "next_tab", "previous_tab":
		dir := 1
		if a == "previous_tab" {
			dir = -1
		}
		tabs := c.tabs()
		for i, t := range tabs {
			if t.Active && len(tabs) > 1 {
				go c.showTab((i + dir + len(tabs)) % len(tabs))
				return true
			}
		}
		c.win.Status("no tabs: tabs show an orchestrator's specialists ([specialists] show = \"tabs\")")
		return true
	case "help":
		c.win.SetTerminal(c.show("help", ui.NewHelp(c.keyNames()), cur))
		return true
	}
	if r := c.current(); r != nil {
		if err := r.Action(a); err != nil {
			if q, ok := strings.CutPrefix(err.Error(), "confirm:"); ok {
				action, question, _ := strings.Cut(q, ":")
				c.win.Ask("Orchestrator", strings.TrimSuffix(question, " [y/N]"), func(yes bool) {
					if yes {
						if err := r.Action(action); err != nil {
							c.win.Status(err.Error())
						}
					}
				})
				return true
			}
			var msg = err.Error()
			if errors.Is(err, protocol.ErrClosed) {
				msg = "the goatty server went away"
			}
			c.win.Status(msg)
		}
		return true
	}
	return false
}

// keyNames lists the shortcuts as configured, for the help screen.
func (c *controller) keyNames() map[string]string {
	keys := map[string]string{}
	mod := c.cfg.Keys["goatty_mod"]
	for name, v := range c.cfg.Keys {
		if name != "goatty_mod" {
			keys[name] = replaceMod(v, mod)
		}
	}
	keys["copy"] = replaceMod(c.cfg.Clipboard.CopyKey, mod)
	keys["paste"] = replaceMod(c.cfg.Clipboard.PasteKey, mod)
	return keys
}

func replaceMod(s, mod string) string {
	if len(s) >= 10 && s[:10] == "goatty_mod" {
		return mod + s[10:]
	}
	return s
}

// title is the window title: goatty: <session>, or goatty: <session> › <sub>
// for a specialist's window (task 3.6).
func (c *controller) title(string) string {
	c.mu.Lock()
	sc, r := c.screen, c.remote
	c.mu.Unlock()
	if sc != nil || r == nil {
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

func (c *controller) parentName(id string) string {
	l, err := c.list()
	if err != nil {
		return ""
	}
	if p := find(l, id); p != nil {
		return p.Name
	}
	return ""
}

// status is the right side of the status line: session · agent state ·
// windows (task 3.5).
func (c *controller) status() string {
	c.mu.Lock()
	sc, r := c.screen, c.remote
	c.mu.Unlock()
	if sc != nil || r == nil {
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

// tabEntry is a session in the tab bar.
type tabEntry struct {
	group, sub string // attach(group, sub); sub "" for the orchestrator
	title      string
	alert      bool
}

// tabState is the tab bar's content, refreshed by watchTabs.
type tabState struct {
	mu      sync.Mutex
	entries []tabEntry
}

var tabsNow tabState

// watchTabs keeps the tab list up to date: the shown session's orchestrator
// and its specialists ([specialists] show = "tabs").
func (c *controller) watchTabs() {
	for {
		time.Sleep(time.Second)
		r := c.current()
		var entries []tabEntry
		if r != nil {
			in := r.Info()
			group := in.ID
			if in.Parent != "" {
				group = in.Parent
			}
			if l, err := c.list(); err == nil {
				if g := find(l, group); g != nil && len(g.Subs) > 0 {
					entries = append(entries, tabEntry{group: g.ID, title: "★ " + g.Name, alert: g.State == "blocked"})
					for _, s := range g.Subs {
						title := "◆ " + s.Name
						if s.Specialist != "" {
							title += " · " + s.Specialist
						}
						entries = append(entries, tabEntry{group: g.ID, sub: s.ID, title: title, alert: s.State == "blocked"})
					}
				}
			}
		}
		tabsNow.mu.Lock()
		changed := fmt.Sprint(entries) != fmt.Sprint(tabsNow.entries)
		tabsNow.entries = entries
		tabsNow.mu.Unlock()
		if changed && c.win != nil {
			c.win.Refresh()
		}
	}
}

// tabs is the tab bar for the window.
func (c *controller) tabs() []window.Tab {
	tabsNow.mu.Lock()
	entries := tabsNow.entries
	tabsNow.mu.Unlock()
	if len(entries) < 2 {
		return nil
	}
	cur := ""
	if r := c.current(); r != nil {
		cur = r.Info().ID
	}
	out := make([]window.Tab, len(entries))
	for i, e := range entries {
		id := e.group
		if e.sub != "" {
			id = e.sub
		}
		out[i] = window.Tab{Title: e.title, Active: id == cur, Alert: e.alert}
	}
	return out
}

// showTab switches the window to tab i: the same connection attaches to
// that session, and the old one keeps running.
func (c *controller) showTab(i int) {
	tabsNow.mu.Lock()
	entries := tabsNow.entries
	tabsNow.mu.Unlock()
	if i < 0 || i >= len(entries) {
		return
	}
	e := entries[i]
	old := c.current()
	if old != nil {
		id := e.group
		if e.sub != "" {
			id = e.sub
		}
		if old.Info().ID == id {
			return
		}
	}
	t, err := c.attachTo(e.group, e.sub)
	if err != nil {
		c.win.Status(err.Error())
		return
	}
	if old != nil {
		old.Release()
	}
	c.win.SetTerminal(t)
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
