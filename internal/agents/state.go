package agents

// Tracker is the state machine of one agent's state. Four kinds of event
// change the state, and these rules are the only ones:
//
//	event                         transition
//	─────────────────────────────────────────────────────────────────────
//	its hook reports s            → s, except a "waiting for your input"
//	                                notice, which is idle. From then on
//	                                the hook owns the state.
//	the screen reads s            → s, unless a hook owns the state;
//	                                idle right after working is done
//	                                (a turn just finished)
//	it reports a result           → done (a specialist's report_result)
//	the person types              done → idle (they've seen it)
//
// The zero Tracker knows no agent. A Tracker belongs to one goroutine (the
// server's loop).
type Tracker struct {
	state  string
	hooked bool
}

// Transition is a state change; From equals To when nothing changed.
type Transition struct{ From, To string }

// Changed reports whether the state changed.
func (t Transition) Changed() bool { return t.From != t.To }

// Finished reports a turn that just ended: the agent became done.
func (t Transition) Finished() bool { return t.To == Done && t.From != Done }

// State is the current state, "" when no agent runs.
func (t *Tracker) State() string { return t.state }

// Hooked reports whether the agent's integration reports its state.
func (t *Tracker) Hooked() bool { return t.hooked }

// Reset forgets the agent: it exited.
func (t *Tracker) Reset() { *t = Tracker{} }

// Hook applies a state reported by the agent's integration, with the
// notification text that came with it.
func (t *Tracker) Hook(reported, message string) Transition {
	t.hooked = true
	if reported == Blocked && IdleNotice(message) {
		reported = Idle // Claude Code's Notification hook also fires while it only waits
	}
	return t.set(reported)
}

// Screen applies a state read off the screen. It does nothing while a hook
// owns the state.
func (t *Tracker) Screen(read string) Transition {
	if t.hooked {
		return Transition{t.state, t.state}
	}
	if read == Idle && (t.state == Working || t.state == Done) {
		read = Done
	}
	return t.set(read)
}

// Report marks a result reported: the agent is done.
func (t *Tracker) Report() Transition { return t.set(Done) }

// Input applies the person typing in the agent's terminal.
func (t *Tracker) Input() Transition {
	if t.state == Done {
		return t.set(Idle)
	}
	return Transition{t.state, t.state}
}

func (t *Tracker) set(s string) Transition {
	tr := Transition{From: t.state, To: s}
	t.state = s
	return tr
}
