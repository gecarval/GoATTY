package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
// A window logs to $XDG_STATE_HOME/goatty/window.log: why it closed, GPU
// errors it survived, and a crash's stack trace (a window started by
// Hyprland has nowhere else to say it).
func runWindow(fn func() error) error {
	logWindow()
	errc := make(chan error, 1)
	go func() {
		err := fn()
		errc <- err
		if err != nil {
			fmt.Fprintln(os.Stderr, "goatty:", err)
			log.Printf("closed with an error: %v", err)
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

// controller decides what the window shows: sessions from the server, with
// GoaTTY's menus (switcher, help, name prompt, skill checklist) over them.
type controller struct {
	cfg  *config.Config
	conn *protocol.Client
	win  *window.Window

	mu     sync.Mutex
	remote *client.Remote // the session shown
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

// pickerItems are the session switcher's rows: sessions (★ orchestrators, ◆
// their specialists, not selectable on their own, ● open elsewhere) and
// "+ new session". Each row's Key is its session id, "new" for the last.
func pickerItems(l []protocol.SessionInfo) []window.MenuItem {
	var items []window.MenuItem
	now := time.Now()
	for _, s := range l {
		mark := " "
		switch {
		case s.Kind == string(session.Orchestrator):
			mark = "★"
		case s.Sleeping:
			mark = "◌"
		case s.Clients > 0:
			mark = "●"
		}
		prog := s.Agent
		if prog == "" {
			prog = s.Command
		}
		detail := strings.TrimSpace(prog + " " + s.State + "  " + session.Ago(s.LastTouched, now))
		items = append(items, window.MenuItem{Key: s.ID, Mark: mark, Label: s.Name, Detail: detail, Alert: s.State == "blocked"})
		for _, sub := range s.Subs {
			label := "  " + sub.Name
			if sub.Specialist != "" {
				label += " · " + sub.Specialist
			}
			items = append(items, window.MenuItem{Key: sub.ID, Mark: "◆", Label: label,
				Detail: strings.TrimSpace(sub.Agent + " " + sub.State), Disabled: true})
		}
	}
	return append(items, window.MenuItem{Key: "new", Mark: "+", Label: "new session"})
}

// picker opens the session switcher over back (nil at start: over an empty
// window, and Esc closes the window). Its rows stay live while it is open.
func (c *controller) picker(back window.Terminal) (window.Terminal, error) {
	l, err := c.list()
	if err != nil {
		return nil, err
	}
	items := pickerItems(l)
	old, _ := back.(*client.Remote)
	sel := 0
	if old != nil {
		for i, it := range items {
			if it.Key == old.Info().ID {
				sel = i
			}
		}
	}
	m := &window.Menu{
		Title:  ui.PickerTitle,
		Hint:   "enter open · ↑↓ move · ctrl+x kill · esc close",
		Items:  items,
		Filter: true,
		Sel:    sel,
		Live: func() []window.MenuItem {
			l, err := c.list()
			if err != nil {
				return nil
			}
			return pickerItems(l)
		},
		OnPick: func(it window.MenuItem) {
			switch {
			case it.Key == "new":
				_, _ = c.namePrompt(back)
			case old != nil && old.Info().ID == it.Key:
				// already shown
			default:
				var t window.Terminal
				var err error
				if old != nil {
					t, err = c.switchTo(it.Key) // may swap with the window showing it
				} else {
					t, err = c.attachTo(it.Key, "")
				}
				if err != nil {
					c.win.Status(err.Error())
					return
				}
				c.show(t, old)
			}
		},
		OnCancel: func() {
			if back == nil {
				c.win.Close()
			}
		},
		OnKill: func(it window.MenuItem) []window.MenuItem {
			if it.Key == "new" || it.Disabled {
				return nil
			}
			if err := c.conn.Call(protocol.TypeKillSession, protocol.KillSession{Session: it.Key}, nil); err != nil {
				c.win.Status(err.Error())
				return nil
			}
			l, err := c.list()
			if err != nil {
				return nil
			}
			kept := l[:0]
			for _, s := range l {
				if s.ID != it.Key { // it may take a moment to go
					kept = append(kept, s)
				}
			}
			return pickerItems(kept)
		},
	}
	c.later(func() { c.win.ShowMenu(m) })
	if back == nil {
		return window.NewBlank(), nil
	}
	return back, nil
}

// namePrompt asks for a new session's name with the next default filled
// in, over back (nil at start).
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
	old, _ := back.(*client.Remote)
	p := &window.Prompt{
		Title:   "New session",
		Label:   "Name this session:",
		Default: session.DefaultName(session.NextLetter(letters)),
		Check: func(v string) string {
			if !session.ValidName(v) {
				return "a name can't be empty or contain / or control characters"
			}
			if slices.Contains(names, v) {
				return "a session named " + v + " already exists"
			}
			return ""
		},
		OnDone: func(v string) {
			t, err := c.createAndAttach(v)
			if err != nil {
				c.win.Status(err.Error())
				return
			}
			c.show(t, old)
		},
		OnCancel: func() {
			if back == nil {
				c.win.Close()
			}
		},
	}
	c.later(func() { c.win.ShowPrompt(p) })
	if back == nil {
		return window.NewBlank(), nil
	}
	return back, nil
}

// help lists the shortcuts in a menu.
func (c *controller) help() {
	keys := c.keyNames()
	var items []window.MenuItem
	for _, name := range ui.HelpOrder() {
		k, ok := keys[name]
		if !ok {
			continue
		}
		if k == "" {
			k = "(off)"
		}
		items = append(items, window.MenuItem{Label: ui.HelpText(name), Detail: k})
	}
	c.win.ShowMenu(&window.Menu{Title: "GoaTTY keys", Hint: "esc close", Items: items})
}

// skillChoice shows the skill checklist for a specialist starting in this
// window ([skills_chooser] = "user").
func (c *controller) skillChoice(r *client.Remote, ev protocol.SessionEvent) {
	var items []window.MenuItem
	for _, o := range ev.Options {
		items = append(items, window.MenuItem{Label: o, Checked: slices.Contains(ev.Selected, o)})
	}
	c.win.ShowMenu(&window.Menu{
		Title: ev.Message, Hint: "space check · enter start · esc keep the suggestion",
		Items: items, Multi: true,
		OnDone: func(checked []window.MenuItem) {
			var chosen []string
			for _, it := range checked {
				chosen = append(chosen, it.Label)
			}
			if err := r.Action("set_skills", chosen...); err != nil {
				c.win.Status(err.Error())
			}
		},
		OnCancel: func() { _ = r.Action("set_skills_default") },
	})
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

// onAction handles shortcuts the window leaves to us.
func (c *controller) onAction(a string) bool {
	cur := c.win.Terminal()
	switch a {
	case "session_picker":
		if _, err := c.picker(cur); err != nil {
			c.win.Status(err.Error())
		}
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
		c.help()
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

// tabEntry is a session in the tab bar.
type tabEntry struct {
	group, sub string // attach(group, sub); sub "" for the orchestrator
	title      string
	state      string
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
					entries = append(entries, tabEntry{group: g.ID, title: "★ " + g.Name, state: g.State})
					for _, s := range g.Subs {
						title := "◆ " + s.Name
						if s.Specialist != "" {
							title += " · " + s.Specialist
						}
						entries = append(entries, tabEntry{group: g.ID, sub: s.ID, title: title, state: s.State})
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
		out[i] = window.Tab{Title: e.title, Active: id == cur, State: e.state}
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
	c.show(t, old)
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

// logWindow sends this window's log and crash output to window.log.
func logWindow() {
	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "window.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetPrefix(fmt.Sprintf("goatty window %d: ", os.Getpid()))
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}
