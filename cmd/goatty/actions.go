package main

import (
	"errors"
	"strings"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/protocol"
)

// Shortcuts the window doesn't handle itself arrive here. The controller
// handles its own (menus, tabs); every other one is the server's (helper
// panes, the orchestrator), sent as an action on the session shown.

// controllerActions are the shortcuts the controller handles.
var controllerActions = map[string]func(c *controller){
	"session_picker": func(c *controller) {
		if _, err := c.picker(c.win.Terminal()); err != nil {
			c.win.Status(err.Error())
		}
	},
	"help":         (*controller).help,
	"next_tab":     func(c *controller) { c.tabOrHint(+1) },
	"previous_tab": func(c *controller) { c.tabOrHint(-1) },
}

// onAction runs a shortcut; false means it isn't available here.
func (c *controller) onAction(a string) bool {
	if do, ok := controllerActions[a]; ok {
		do(c)
		return true
	}
	r := c.current()
	if r == nil {
		return false
	}
	c.serverAction(r, a)
	return true
}

// tabOrHint steps through the tabs, or says how to get some.
func (c *controller) tabOrHint(dir int) {
	if !c.stepTab(dir) {
		c.win.Status("no tabs: tabs show an orchestrator's specialists ([specialists] show = \"tabs\")")
	}
}

// serverAction sends a shortcut to the server. The server may ask for a
// confirmation first (promoting an agent without the orchestration skill):
// then the window asks, and a yes sends the action it named.
func (c *controller) serverAction(r *client.Remote, a string) {
	err := r.Action(a)
	if err == nil {
		return
	}
	if q, ok := strings.CutPrefix(err.Error(), "confirm:"); ok {
		action, question, _ := strings.Cut(q, ":")
		c.win.Ask("Orchestrator", strings.TrimSuffix(question, " [y/N]"), func(yes bool) {
			if !yes {
				return
			}
			if err := r.Action(action); err != nil {
				c.win.Status(err.Error())
			}
		})
		return
	}
	msg := err.Error()
	if errors.Is(err, protocol.ErrClosed) {
		msg = "the goatty server went away"
	}
	c.win.Status(msg)
}
