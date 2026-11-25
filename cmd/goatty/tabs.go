package main

import (
	"slices"
	"sync"
	"time"

	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/window"
)

// With [specialists] show = "tabs", an orchestrator's window shows a tab
// bar: the orchestrator and each of its specialists. The bar follows the
// session the window shows, refreshed every second, and a tab switches the
// window to that session on the same connection.

// tabEntry is a session in the tab bar.
type tabEntry struct {
	group, sub string // attach(group, sub); sub is "" for the orchestrator
	title      string
	state      string
}

// id is the session the tab shows.
func (e tabEntry) id() string {
	if e.sub != "" {
		return e.sub
	}
	return e.group
}

// tabBar holds the tab bar's entries; the refresher writes them, the
// window reads them.
type tabBar struct {
	mu      sync.Mutex
	entries []tabEntry
}

// get returns the entries.
func (b *tabBar) get() []tabEntry {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.entries
}

// set replaces the entries and reports whether they changed.
func (b *tabBar) set(entries []tabEntry) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	changed := !slices.Equal(entries, b.entries)
	b.entries = entries
	return changed
}

// tabsFor returns the tabs of the group the session belongs to: none when
// it has no specialists.
func tabsFor(l []protocol.SessionInfo, in protocol.SessionInfo) []tabEntry {
	group := in.ID
	if in.Parent != "" {
		group = in.Parent
	}
	g := find(l, group)
	if g == nil || len(g.Subs) == 0 {
		return nil
	}
	entries := []tabEntry{{group: g.ID, title: "★ " + g.Name, state: g.State}}
	for _, s := range g.Subs {
		title := "◆ " + s.Name
		if s.Specialist != "" {
			title += " · " + s.Specialist
		}
		entries = append(entries, tabEntry{group: g.ID, sub: s.ID, title: title, state: s.State})
	}
	return entries
}

// watchTabs keeps the tab bar current, and redraws the window when it
// changed.
func (c *controller) watchTabs() {
	for {
		time.Sleep(time.Second)
		var entries []tabEntry
		if r := c.current(); r != nil {
			if l, err := c.list(); err == nil {
				entries = tabsFor(l, r.Info())
			}
		}
		if c.bar.set(entries) && c.win != nil {
			c.win.Refresh()
		}
	}
}

// tabs is the tab bar for the window; nil hides it.
func (c *controller) tabs() []window.Tab {
	entries := c.bar.get()
	if len(entries) < 2 {
		return nil
	}
	cur := ""
	if r := c.current(); r != nil {
		cur = r.Info().ID
	}
	out := make([]window.Tab, len(entries))
	for i, e := range entries {
		out[i] = window.Tab{Title: e.title, Active: e.id() == cur, State: e.state}
	}
	return out
}

// showTab switches the window to tab i. The session it leaves keeps
// running.
func (c *controller) showTab(i int) {
	entries := c.bar.get()
	if i < 0 || i >= len(entries) {
		return
	}
	e := entries[i]
	old := c.current()
	if old != nil && old.Info().ID == e.id() {
		return
	}
	t, err := c.attachTo(e.group, e.sub)
	if err != nil {
		c.win.Status(err.Error())
		return
	}
	c.show(t, old)
}

// stepTab moves to the next (dir 1) or previous (dir -1) tab, and reports
// whether there was a tab bar.
func (c *controller) stepTab(dir int) bool {
	tabs := c.tabs()
	for i, t := range tabs {
		if t.Active {
			go c.showTab((i + dir + len(tabs)) % len(tabs))
			return true
		}
	}
	return false
}
