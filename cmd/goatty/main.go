package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/gecarval/GoaTTY/internal/ui"
)

func main() {
	p := tea.NewProgram(
		ui.NewSimplePage("This app is under construction"),
	)
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
