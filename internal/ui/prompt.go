package ui

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/gecarval/GoATTY/internal/session"
)

// NamePrompt asks for a new session's name with the default filled in:
// Enter keeps it, typing replaces it (VISION §2 Names).
type NamePrompt struct {
	input textinput.Model
	def   string
	taken map[string]bool
	err   string

	// Name is the chosen name once the prompt quits; "" means cancelled.
	Name string
}

// NewNamePrompt returns a prompt with def as the default; taken names are
// refused.
func NewNamePrompt(def string, taken []string) *NamePrompt {
	in := textinput.New()
	in.Prompt = "Name this session: "
	in.Placeholder = def
	in.CharLimit = 64
	in.Focus()
	t := map[string]bool{}
	for _, n := range taken {
		t[n] = true
	}
	return &NamePrompt{input: in, def: def, taken: t}
}

// Init starts the cursor blinking.
func (p *NamePrompt) Init() tea.Cmd { return textinput.Blink }

// Update handles keys.
func (p *NamePrompt) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "enter":
			name := strings.TrimSpace(p.input.Value())
			if name == "" {
				name = p.def
			}
			switch {
			case !session.ValidName(name):
				p.err = "a name can't be empty or contain / or control characters"
				return p, nil
			case p.taken[name]:
				p.err = "a session named " + name + " already exists"
				return p, nil
			}
			p.Name = name
			return p, tea.Quit
		case "esc", "ctrl+c":
			p.Name = ""
			return p, tea.Quit
		}
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	p.err = ""
	return p, cmd
}

// View draws the prompt.
func (p *NamePrompt) View() tea.View {
	s := p.input.View() + "\n\n"
	if p.err != "" {
		s += p.err + "\n"
	}
	s += dimStyle.Render("enter keeps " + p.def + " · type to replace it · esc cancels")
	return tea.NewView(s)
}
