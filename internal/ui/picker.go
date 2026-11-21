package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/session"
)

// PickerTitle is the picker's question (task 3.2).
const PickerTitle = "Which session do you want to resume?"

// Choice is what the picker ended with.
type Choice struct {
	Kind string // "attach", "new" or "" (cancelled)
	ID   string // the session to attach
	Name string
}

// row is one line of the picker.
type row struct {
	info       protocol.SessionInfo
	sub        bool // a specialist: listed with its orchestrator, not selectable
	last       bool // the last sub of its parent (└ instead of ├)
	newSession bool
}

func (r row) selectable() bool { return !r.sub }

// Picker is the session picker: a tree of sessions with ★ orchestrators,
// nested ◆ specialists, ● attached sessions, relative times, "+ new session",
// filtering by typing and ctrl+x to kill.
type Picker struct {
	sessions []protocol.SessionInfo
	kill     func(id string) ([]protocol.SessionInfo, error)
	now      func() time.Time

	filter string
	cursor int
	width  int
	height int
	msg    string

	// Choice is set when the picker quits.
	Choice Choice
}

// NewPicker returns a picker over sessions. kill ends a session and returns
// the new list; nil turns ctrl+x off.
func NewPicker(sessions []protocol.SessionInfo, kill func(id string) ([]protocol.SessionInfo, error)) *Picker {
	return &Picker{sessions: sessions, kill: kill, now: time.Now, width: 80, height: 24}
}

// rows returns the visible rows after filtering.
func (p *Picker) rows() []row {
	var out []row
	f := strings.ToLower(p.filter)
	for _, s := range p.sessions {
		match := f == "" || strings.Contains(strings.ToLower(s.Name), f)
		for _, sub := range s.Subs {
			if strings.Contains(strings.ToLower(sub.Name+" "+sub.Specialist), f) {
				match = true
			}
		}
		if !match {
			continue
		}
		out = append(out, row{info: s})
		for i, sub := range s.Subs {
			out = append(out, row{info: sub, sub: true, last: i == len(s.Subs)-1})
		}
	}
	return append(out, row{newSession: true})
}

// Init starts nothing.
func (p *Picker) Init() tea.Cmd { return nil }

// Update handles keys.
func (p *Picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		return p, p.key(msg)
	}
	return p, nil
}

func (p *Picker) move(rows []row, dir int) {
	for i := p.cursor + dir; i >= 0 && i < len(rows); i += dir {
		if rows[i].selectable() {
			p.cursor = i
			return
		}
	}
}

func (p *Picker) key(k tea.KeyPressMsg) tea.Cmd {
	rows := p.rows()
	p.cursor = min(p.cursor, len(rows)-1)
	switch k.String() {
	case "up", "ctrl+p", "shift+tab":
		p.move(rows, -1)
	case "down", "ctrl+n", "tab":
		p.move(rows, +1)
	case "home", "pgup":
		p.cursor = 0
	case "end", "pgdown":
		p.cursor = len(rows) - 1
	case "enter":
		r := rows[p.cursor]
		if r.newSession {
			p.Choice = Choice{Kind: "new"}
		} else {
			p.Choice = Choice{Kind: "attach", ID: r.info.ID, Name: r.info.Name}
		}
		return tea.Quit
	case "esc":
		if p.filter != "" {
			p.filter, p.cursor = "", 0
			return nil
		}
		p.Choice = Choice{}
		return tea.Quit
	case "ctrl+c":
		p.Choice = Choice{}
		return tea.Quit
	case "ctrl+x":
		r := rows[p.cursor]
		if p.kill == nil || r.newSession || r.sub {
			return nil
		}
		list, err := p.kill(r.info.ID)
		if err != nil {
			p.msg = "kill " + r.info.Name + ": " + err.Error()
			return nil
		}
		p.sessions, p.msg = list, "killed "+r.info.Name
		p.cursor = min(p.cursor, len(p.rows())-1)
	case "backspace":
		if p.filter != "" {
			rs := []rune(p.filter)
			p.filter, p.cursor = string(rs[:len(rs)-1]), 0
		}
	default:
		if t := k.Text; t != "" && k.Mod&^tea.ModShift == 0 {
			if r := []rune(t)[0]; unicode.IsPrint(r) {
				p.filter += t
				p.cursor = 0
			}
		}
	}
	rows = p.rows()
	p.cursor = min(p.cursor, len(rows)-1)
	if !rows[p.cursor].selectable() {
		p.move(rows, +1)
	}
	return nil
}

var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
	selStyle   = lipgloss.NewStyle().Reverse(true)
	stateStyle = map[string]lipgloss.Style{
		"working": lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		"blocked": lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		"done":    lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
	}
)

// label is a row's text.
func (p *Picker) label(r row) string {
	if r.newSession {
		return "+ new session"
	}
	s := r.info
	if r.sub {
		branch := "├"
		if r.last {
			branch = "└"
		}
		name := s.Name
		if s.Specialist != "" {
			name += " · " + s.Specialist
		}
		return fmt.Sprintf("    %s ◆ %-22s %-8s %s", branch, name, s.Agent, s.State)
	}
	mark := " "
	switch {
	case s.Kind == string(session.Orchestrator):
		mark = "★"
	case s.Sleeping:
		mark = "◌"
	}
	attached := ""
	if s.Clients > 0 {
		attached = "● attached"
	}
	prog := s.Agent
	if prog == "" {
		prog = s.Command
	}
	state := s.State
	if st, ok := stateStyle[state]; ok {
		state = st.Render(state)
	}
	return fmt.Sprintf("%s %-24s %-8s %-8s %-11s %s", mark, s.Name, prog, state,
		session.Ago(s.LastTouched, p.now()), attached)
}

// View draws the picker.
func (p *Picker) View() tea.View {
	var b strings.Builder
	b.WriteString(titleStyle.Render(PickerTitle))
	b.WriteString("\n")
	if p.filter != "" {
		b.WriteString(dimStyle.Render("filter: ") + p.filter + "\n")
	} else {
		b.WriteString(dimStyle.Render("type to filter") + "\n")
	}
	b.WriteString("\n")
	rows := p.rows()
	// Keep the cursor in view on small windows.
	space := max(p.height-6, 3)
	start := max(0, p.cursor-space+1)
	for i := start; i < len(rows) && i < start+space; i++ {
		line := p.label(rows[i])
		if i == p.cursor {
			line = selStyle.Render("▸ " + line)
		} else if rows[i].sub {
			line = dimStyle.Render("  " + line)
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	if p.msg != "" {
		b.WriteString(p.msg + "\n")
	}
	b.WriteString(dimStyle.Render("enter open · ↑↓ move · ctrl+x kill · esc cancel"))
	return tea.NewView(b.String())
}
