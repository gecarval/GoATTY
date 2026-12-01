package agents_test

import (
	"github.com/gecarval/GoaTTY/internal/agents"
	"testing"
)

func TestTracker(t *testing.T) {
	type step struct {
		do   func(*agents.Tracker) agents.Transition
		want string
		done bool // a turn finished
	}
	screen := func(s string) func(*agents.Tracker) agents.Transition {
		return func(t *agents.Tracker) agents.Transition { return t.Screen(s) }
	}
	hook := func(s, msg string) func(*agents.Tracker) agents.Transition {
		return func(t *agents.Tracker) agents.Transition { return t.Hook(s, msg) }
	}
	input := (*agents.Tracker).Input

	for name, steps := range map[string][]step{
		"screen: a turn finishes, then the person types": {
			{screen(agents.Idle), agents.Idle, false},
			{screen(agents.Working), agents.Working, false},
			{screen(agents.Idle), agents.Done, true},
			{screen(agents.Idle), agents.Done, false}, // stays done until seen
			{input, agents.Idle, false},
		},
		"a hook owns the state": {
			{hook(agents.Working, ""), agents.Working, false},
			{screen(agents.Blocked), agents.Working, false}, // the screen is ignored
			{hook(agents.Done, ""), agents.Done, true},
		},
		"an idle notice is not blocked": {
			{hook(agents.Blocked, "Claude is waiting for your input"), agents.Idle, false},
			{hook(agents.Blocked, "Claude needs your permission to use Bash"), agents.Blocked, false},
		},
		"typing only clears done": {
			{screen(agents.Blocked), agents.Blocked, false},
			{input, agents.Blocked, false},
		},
		"a report is done": {
			{screen(agents.Working), agents.Working, false},
			{(*agents.Tracker).Report, agents.Done, true},
		},
	} {
		var tr agents.Tracker
		for i, st := range steps {
			got := st.do(&tr)
			if tr.State() != st.want || got.Finished() != st.done {
				t.Errorf("%s, step %d: state %q finished %v; want %q %v", name, i, tr.State(), got.Finished(), st.want, st.done)
			}
		}
	}
}
