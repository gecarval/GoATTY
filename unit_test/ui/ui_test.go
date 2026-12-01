package ui_test

import (
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gecarval/GoATTY/internal/protocol"
	"github.com/gecarval/GoATTY/internal/ui"
)

// run drives a model with keys and returns the final model.
func run(t *testing.T, m tea.Model, keys string) tea.Model {
	t.Helper()
	p := tea.NewProgram(m, tea.WithInput(strings.NewReader(keys)), tea.WithOutput(io.Discard), tea.WithWindowSize(80, 20))
	done := make(chan tea.Model, 1)
	go func() {
		out, err := p.Run()
		if err != nil {
			t.Error(err)
		}
		done <- out
	}()
	select {
	case out := <-done:
		return out
	case <-time.After(5 * time.Second):
		p.Kill()
		t.Fatal("program did not quit")
		return nil
	}
}

func sessions() []protocol.SessionInfo {
	now := time.Now()
	return []protocol.SessionInfo{
		{ID: "s1", Name: "api-work", Kind: "orchestrator", LastTouched: now, Agent: "claude", State: "working",
			Subs: []protocol.SessionInfo{{ID: "s2", Name: "A2", Specialist: "ui-builder", Kind: "specialist"}}},
		{ID: "s3", Name: "notes", Kind: "free", Clients: 1, LastTouched: now.Add(-time.Hour)},
	}
}

func TestPickerPicksAndSkipsSpecialists(t *testing.T) {
	// Down from api-work skips its specialist A2 and lands on notes.
	m := run(t, ui.NewPicker(sessions(), nil), "\x1b[B\r").(*ui.Picker)
	if m.Choice != (ui.Choice{Kind: "attach", ID: "s3", Name: "notes"}) {
		t.Fatalf("choice %+v", m.Choice)
	}
}

func TestPickerNewAndFilter(t *testing.T) {
	m := run(t, ui.NewPicker(sessions(), nil), "\x1b[B\x1b[B\r").(*ui.Picker)
	if m.Choice.Kind != "new" {
		t.Fatalf("choice %+v, want new", m.Choice)
	}
	m = run(t, ui.NewPicker(sessions(), nil), "not\r").(*ui.Picker)
	if m.Choice.ID != "s3" {
		t.Fatalf("filtered choice %+v, want notes", m.Choice)
	}
}

func TestPickerKill(t *testing.T) {
	var killed string
	kill := func(id string) ([]protocol.SessionInfo, error) {
		killed = id
		return sessions()[1:], nil
	}
	m := run(t, ui.NewPicker(sessions(), kill), "\x18\r").(*ui.Picker)
	if killed != "s1" || m.Choice.ID != "s3" {
		t.Fatalf("killed %q, choice %+v", killed, m.Choice)
	}
}

func TestPickerView(t *testing.T) {
	v := ui.NewPicker(sessions(), nil).View().Content
	for _, want := range []string{ui.PickerTitle, "★ api-work", "◆ A2 · ui-builder", "● attached", "+ new session"} {
		if !strings.Contains(v, want) {
			t.Errorf("view lacks %q:\n%s", want, v)
		}
	}
}

func TestNamePrompt(t *testing.T) {
	m := run(t, ui.NewNamePrompt("B1", nil), "\r").(*ui.NamePrompt)
	if m.Name != "B1" {
		t.Fatalf("Enter gave %q, want the default B1", m.Name)
	}
	m = run(t, ui.NewNamePrompt("B1", nil), "api-work\r").(*ui.NamePrompt)
	if m.Name != "api-work" {
		t.Fatalf("typed name %q", m.Name)
	}
	m = run(t, ui.NewNamePrompt("B1", []string{"x"}), "x\r\x1b").(*ui.NamePrompt)
	if m.Name != "" {
		t.Fatalf("taken name accepted: %q", m.Name)
	}
}

func TestSkillPicker(t *testing.T) {
	m := run(t, ui.NewSkillPicker("Which skills?", []string{"a", "b", "c"}, []string{"a"}), "j \r").(*ui.SkillPicker)
	if !m.Done || strings.Join(m.Chosen, ",") != "a,b" {
		t.Fatalf("chosen %q done %v", m.Chosen, m.Done)
	}
}
