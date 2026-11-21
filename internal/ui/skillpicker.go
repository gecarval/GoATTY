package ui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// SkillPicker is the multi-select "Which skills should this agent load?"
// list, pre-checked and limited to a subtag (task 7.5).
type SkillPicker struct {
	title   string
	options []string
	checked map[string]bool
	cursor  int
	// Chosen holds the checked skills once the picker quits with Enter;
	// Done tells Enter from Esc.
	Chosen []string
	Done   bool
}

// NewSkillPicker returns a picker over options with selected checked.
func NewSkillPicker(title string, options, selected []string) *SkillPicker {
	p := &SkillPicker{title: title, options: options, checked: map[string]bool{}}
	for _, s := range selected {
		if slices.Contains(options, s) {
			p.checked[s] = true
		}
	}
	return p
}

// Init starts nothing.
func (p *SkillPicker) Init() tea.Cmd { return nil }

// Update handles keys.
func (p *SkillPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return p, nil
	}
	switch k.String() {
	case "up", "k", "ctrl+p":
		p.cursor = max(p.cursor-1, 0)
	case "down", "j", "ctrl+n":
		p.cursor = min(p.cursor+1, max(len(p.options)-1, 0))
	case "space", "x":
		if len(p.options) > 0 {
			o := p.options[p.cursor]
			p.checked[o] = !p.checked[o]
		}
	case "enter":
		for _, o := range p.options {
			if p.checked[o] {
				p.Chosen = append(p.Chosen, o)
			}
		}
		p.Done = true
		return p, tea.Quit
	case "esc", "ctrl+c":
		return p, tea.Quit
	}
	return p, nil
}

// View draws the list.
func (p *SkillPicker) View() tea.View {
	var b strings.Builder
	b.WriteString(titleStyle.Render(p.title) + "\n\n")
	if len(p.options) == 0 {
		b.WriteString("  No skills carry this subtag yet: tag some in skills.yaml.\n")
	}
	for i, o := range p.options {
		box := "[ ]"
		if p.checked[o] {
			box = "[x]"
		}
		line := box + " " + o
		if i == p.cursor {
			line = selStyle.Render("▸ " + line)
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n" + dimStyle.Render("space check · enter start the agent · esc keep the suggested skills"))
	return tea.NewView(b.String())
}
