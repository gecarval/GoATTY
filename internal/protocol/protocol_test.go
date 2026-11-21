package protocol

import (
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

// roundTrip encodes p as a message, sends it through a pipe and decodes it.
func roundTrip[T any](t *testing.T, typ string, p T) T {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ca, cb := NewConn(a), NewConn(b)
	go func() { _ = ca.SendTyped(typ, 7, p) }()
	m, err := cb.Recv()
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != typ || m.ID != 7 {
		t.Fatalf("got %s #%d", m.Type, m.ID)
	}
	var back T
	if err := m.Decode(&back); err != nil {
		t.Fatal(err)
	}
	return back
}

func TestRoundTrips(t *testing.T) {
	text := "pasted\x1b[201~"
	key := input.Key{Code: 'c', Mod: uv.ModCtrl}
	mouse := input.Mouse{Kind: input.MouseWheel, X: 3, Y: 4, Button: input.ButtonWheelUp}
	scr := grid.NewScreen(3, 2)
	scr.Set(1, 1, grid.Cell{Text: "x", FG: grid.RGB(1, 2, 3)})
	frame, _ := grid.Diff(nil, scr)
	now := time.Now().UTC().Truncate(time.Second)

	cases := []any{
		Hello{Proto: Version, Client: "window", PID: 42},
		CreateSession{Name: "api", Cwd: "/tmp", Command: []string{"bash"}},
		Attach{Session: "A1", Sub: "A2", Cols: 80, Rows: 24, Workspace: 2},
		Input{Key: &key},
		Input{Paste: &text},
		Input{Mouse: &mouse},
		Resize{Cols: 100, Rows: 30},
		Scroll{By: -3},
		SelectText{A: input.Pos{Line: 1, Col: 2}, B: input.Pos{Line: 3}},
		FontSize{Delta: 1},
		Sessions{Sessions: []SessionInfo{{ID: "s1", Letter: "A", Name: "A1", CreatedAt: now,
			Subs: []SessionInfo{{ID: "s2", Name: "A2", Kind: "specialist"}}}}},
		Frame{Frame: frame, FontSize: 12, Session: SessionInfo{Name: "A1", Clients: 2}},
		SessionEvent{Kind: "ended", Session: SessionInfo{Name: "B1"}},
		ReportState{PaneID: "p1", State: "working", AgentSession: "abc"},
	}
	for _, c := range cases {
		var back any
		switch v := c.(type) {
		case Hello:
			back = roundTrip(t, TypeHello, v)
		case CreateSession:
			back = roundTrip(t, TypeCreateSession, v)
		case Attach:
			back = roundTrip(t, TypeAttach, v)
		case Input:
			back = roundTrip(t, TypeInput, v)
		case Resize:
			back = roundTrip(t, TypeResize, v)
		case Scroll:
			back = roundTrip(t, TypeScroll, v)
		case SelectText:
			back = roundTrip(t, TypeSelectText, v)
		case FontSize:
			back = roundTrip(t, TypeFontSize, v)
		case Sessions:
			back = roundTrip(t, TypeReply, v)
		case Frame:
			back = roundTrip(t, TypeFrame, v)
		case SessionEvent:
			back = roundTrip(t, TypeSessionEvent, v)
		case ReportState:
			back = roundTrip(t, TypeReportState, v)
		}
		if !reflect.DeepEqual(back, c) {
			t.Errorf("%T: got %+v, want %+v", c, back, c)
		}
	}
}

func TestClientCallAndEvents(t *testing.T) {
	a, b := net.Pipe()
	server := NewConn(b)
	cl := NewClient(NewConn(a))
	defer cl.Close()
	events := make(chan Msg, 1)
	cl.OnEvent(func(m Msg) { events <- m })

	go func() {
		for {
			m, err := server.Recv()
			if err != nil {
				return
			}
			switch m.Type {
			case TypeListSessions:
				_ = server.SendTyped(TypeFrame, 0, Frame{FontSize: 9}) // an event first
				_ = server.Send(ReplyTo(m, Sessions{Sessions: []SessionInfo{{Name: "A1"}}}, nil))
			case TypeKillSession:
				_ = server.Send(ReplyTo(m, nil, errors.New("no session \"Z\"")))
			}
		}
	}()

	var s Sessions
	if err := cl.Call(TypeListSessions, nil, &s); err != nil || len(s.Sessions) != 1 || s.Sessions[0].Name != "A1" {
		t.Fatalf("list: %+v %v", s, err)
	}
	select {
	case m := <-events:
		if m.Type != TypeFrame {
			t.Fatalf("event %s", m.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	if err := cl.Call(TypeKillSession, KillSession{Session: "Z"}, nil); err == nil || err.Error() != "no session \"Z\"" {
		t.Fatalf("error reply: %v", err)
	}
	b.Close()
	<-cl.Done()
	if err := cl.Call(TypeListSessions, nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("call after close: %v", err)
	}
}
