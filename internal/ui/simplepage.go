// Package ui holds GoATTY's own screens, written as Bubble Tea programs.
package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// MODEL INTERFACE IMPLEMENTATION

// SimplePage is the under-construction page: a boxed line of text.
type SimplePage struct{ text string }

// CONSTRUCTOR

// NewSimplePage returns a page that shows text in a box.
func NewSimplePage(text string) SimplePage {
	return SimplePage{text: text}
}

// INIT

// Init starts nothing; the page only waits for keys.
func (s SimplePage) Init() tea.Cmd {
	return nil
}

// VIEW

// View draws the boxed text and the quit hint.
func (s SimplePage) View() tea.View {
	textLen := len(s.text)
	topAndBottomBar := strings.Repeat("*", textLen+4)
	return tea.NewView(fmt.Sprintf(
		"%s\n* %s *\n%s\n\nPress Ctrl+C to exit",
		topAndBottomBar,
		s.text,
		topAndBottomBar,
	),
	)
}

// UPDATE

// Update quits on ctrl+c and clears the screen on ctrl+l.
func (s SimplePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.String() == "ctrl+c" {
			return s, tea.Quit
		} else if msg.String() == "ctrl+l" {
			return s, tea.ClearScreen
		}
	}
	return s, nil
}
