package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Help lists GoaTTY's shortcuts; any key closes it (Ctrl+Shift+F1, task 3.5).
type Help struct {
	keys map[string]string // action → shortcut as written in config
}

// NewHelp returns the help page for these shortcuts.
func NewHelp(keys map[string]string) *Help { return &Help{keys: keys} }

// helpText describes each action.
var helpText = map[string]string{
	"copy":              "copy the selection",
	"paste":             "paste, safely",
	"scroll_line_up":    "scroll up one line",
	"scroll_line_down":  "scroll down one line",
	"scroll_page_up":    "scroll up one page",
	"scroll_page_down":  "scroll down one page",
	"scroll_top":        "top of the scrollback",
	"scroll_bottom":     "bottom of the scrollback",
	"font_bigger":       "bigger font (this session)",
	"font_smaller":      "smaller font (this session)",
	"font_reset":        "reset the font size",
	"open_helper_pane":  "open a helper pane",
	"close_helper_pane": "close the helper pane",
	"next_pane":         "focus the next pane",
	"previous_pane":     "focus the previous pane",
	"session_picker":    "switch session",
	"make_orchestrator": "make this agent an orchestrator",
	"help":              "this help",
	"next_tab":          "next tab",
	"previous_tab":      "previous tab",
}

// Init starts nothing.
func (h *Help) Init() tea.Cmd { return nil }

// Update quits on any key.
func (h *Help) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.KeyPressMsg); ok {
		return h, tea.Quit
	}
	return h, nil
}

// View draws the list.
func (h *Help) View() tea.View {
	names := make([]string, 0, len(h.keys))
	for n := range h.keys {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return order(names[i]) < order(names[j]) })
	var b strings.Builder
	b.WriteString(titleStyle.Render("GoaTTY keys") + "\n\n")
	for _, n := range names {
		k := h.keys[n]
		if k == "" {
			k = "(off)"
		}
		fmt.Fprintf(&b, "  %-24s %s\n", k, helpText[n])
	}
	b.WriteString("\n  Ctrl+C and Ctrl+V always go to the program.\n\n")
	b.WriteString(dimStyle.Render("  press any key to go back"))
	return tea.NewView(b.String())
}

func order(name string) int {
	for i, n := range []string{"copy", "paste", "scroll_line_up", "scroll_line_down", "scroll_page_up",
		"scroll_page_down", "scroll_top", "scroll_bottom", "font_bigger", "font_smaller", "font_reset",
		"open_helper_pane", "close_helper_pane", "next_pane", "previous_pane", "session_picker",
		"make_orchestrator", "help"} {
		if n == name {
			return i
		}
	}
	return 100
}

// HelpOrder is the order the help lists the shortcuts in.
func HelpOrder() []string {
	return []string{"copy", "paste", "scroll_line_up", "scroll_line_down", "scroll_page_up",
		"scroll_page_down", "scroll_top", "scroll_bottom", "font_bigger", "font_smaller", "font_reset",
		"open_helper_pane", "close_helper_pane", "next_pane", "previous_pane", "session_picker",
		"next_tab", "previous_tab", "make_orchestrator", "help"}
}

// HelpText describes a shortcut.
func HelpText(name string) string {
	if t, ok := helpText[name]; ok {
		return t
	}
	return name
}
