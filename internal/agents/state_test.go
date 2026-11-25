package agents

import "testing"

func TestTracker(t *testing.T) {
	type step struct {
		do   func(*Tracker) Transition
		want string
		done bool // a turn finished
	}
	screen := func(s string) func(*Tracker) Transition {
		return func(t *Tracker) Transition { return t.Screen(s) }
	}
	hook := func(s, msg string) func(*Tracker) Transition {
		return func(t *Tracker) Transition { return t.Hook(s, msg) }
	}
	input := (*Tracker).Input

	for name, steps := range map[string][]step{
		"screen: a turn finishes, then the person types": {
			{screen(Idle), Idle, false},
			{screen(Working), Working, false},
			{screen(Idle), Done, true},
			{screen(Idle), Done, false}, // stays done until seen
			{input, Idle, false},
		},
		"a hook owns the state": {
			{hook(Working, ""), Working, false},
			{screen(Blocked), Working, false}, // the screen is ignored
			{hook(Done, ""), Done, true},
		},
		"an idle notice is not blocked": {
			{hook(Blocked, "Claude is waiting for your input"), Idle, false},
			{hook(Blocked, "Claude needs your permission to use Bash"), Blocked, false},
		},
		"typing only clears done": {
			{screen(Blocked), Blocked, false},
			{input, Blocked, false},
		},
		"a report is done": {
			{screen(Working), Working, false},
			{(*Tracker).Report, Done, true},
		},
	} {
		var tr Tracker
		for i, st := range steps {
			got := st.do(&tr)
			if tr.State() != st.want || got.Finished() != st.done {
				t.Errorf("%s, step %d: state %q finished %v; want %q %v", name, i, tr.State(), got.Finished(), st.want, st.done)
			}
		}
	}
}
