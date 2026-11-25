package main

import (
	"slices"
	"strings"
	"time"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
	"github.com/gecarval/GoaTTY/internal/ui"
	"github.com/gecarval/GoaTTY/internal/window"
)

// GoaTTY's menus, drawn by the window as overlays: the session switcher,
// the name prompt, the help and the skill checklist.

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
