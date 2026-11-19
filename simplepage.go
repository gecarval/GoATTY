package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// MODEL INTERFACE IMPLEMENTATION

type simplePage struct{ text string }

// CONSTRUCTOR

func newSimplePage(text string) simplePage {
	return simplePage{text: text}
}

// INIT

func (s simplePage) Init() tea.Cmd {
	return nil
}

// VIEW

func (s simplePage) View() tea.View {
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

func (s simplePage) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
