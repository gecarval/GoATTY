package protocol_test

import (
	"errors"
	"net"
	"reflect"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/protocol"
)

// roundTrip encodes p as a message, sends it through a pipe and decodes it.
func roundTrip[T any](t *testing.T, typ string, p T) T {
	t.Helper()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ca, cb := protocol.NewConn(a), protocol.NewConn(b)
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
		protocol.Hello{Proto: protocol.Version, Client: "window", PID: 42},
		protocol.CreateSession{Name: "api", Cwd: "/tmp", Command: []string{"bash"}},
		protocol.Attach{Session: "A1", Sub: "A2", Cols: 80, Rows: 24, Workspace: 2},
		protocol.Input{Key: &key},
		protocol.Input{Paste: &text},
		protocol.Input{Mouse: &mouse},
		protocol.Resize{Cols: 100, Rows: 30},
		protocol.Scroll{By: -3},
		protocol.SelectText{A: input.Pos{Line: 1, Col: 2}, B: input.Pos{Line: 3}},
		protocol.FontSize{Delta: 1},
		protocol.Sessions{Sessions: []protocol.SessionInfo{{ID: "s1", Letter: "A", Name: "A1", CreatedAt: now,
			Subs: []protocol.SessionInfo{{ID: "s2", Name: "A2", Kind: "specialist"}}}}},
		protocol.Frame{Frame: frame, FontSize: 12, Session: protocol.SessionInfo{Name: "A1", Clients: 2}},
		protocol.SessionEvent{Kind: "ended", Session: protocol.SessionInfo{Name: "B1"}},
		protocol.ReportState{PaneID: "p1", State: "working", AgentSession: "abc"},
	}
	for _, c := range cases {
		var back any
		switch v := c.(type) {
		case protocol.Hello:
			back = roundTrip(t, protocol.TypeHello, v)
		case protocol.CreateSession:
			back = roundTrip(t, protocol.TypeCreateSession, v)
		case protocol.Attach:
			back = roundTrip(t, protocol.TypeAttach, v)
		case protocol.Input:
			back = roundTrip(t, protocol.TypeInput, v)
		case protocol.Resize:
			back = roundTrip(t, protocol.TypeResize, v)
		case protocol.Scroll:
			back = roundTrip(t, protocol.TypeScroll, v)
		case protocol.SelectText:
			back = roundTrip(t, protocol.TypeSelectText, v)
		case protocol.FontSize:
			back = roundTrip(t, protocol.TypeFontSize, v)
		case protocol.Sessions:
			back = roundTrip(t, protocol.TypeReply, v)
		case protocol.Frame:
			back = roundTrip(t, protocol.TypeFrame, v)
		case protocol.SessionEvent:
			back = roundTrip(t, protocol.TypeSessionEvent, v)
		case protocol.ReportState:
			back = roundTrip(t, protocol.TypeReportState, v)
		}
		if !reflect.DeepEqual(back, c) {
			t.Errorf("%T: got %+v, want %+v", c, back, c)
		}
	}
}

func TestClientCallAndEvents(t *testing.T) {
	a, b := net.Pipe()
	server := protocol.NewConn(b)
	cl := protocol.NewClient(protocol.NewConn(a))
	defer cl.Close()
	events := make(chan protocol.Msg, 1)
	cl.OnEvent(func(m protocol.Msg) { events <- m })

	go func() {
		for {
			m, err := server.Recv()
			if err != nil {
				return
			}
			switch m.Type {
			case protocol.TypeListSessions:
				_ = server.SendTyped(protocol.TypeFrame, 0, protocol.Frame{FontSize: 9}) // an event first
				_ = server.Send(protocol.ReplyTo(m, protocol.Sessions{Sessions: []protocol.SessionInfo{{Name: "A1"}}}, nil))
			case protocol.TypeKillSession:
				_ = server.Send(protocol.ReplyTo(m, nil, errors.New("no session \"Z\"")))
			}
		}
	}()

	var s protocol.Sessions
	if err := cl.Call(protocol.TypeListSessions, nil, &s); err != nil || len(s.Sessions) != 1 || s.Sessions[0].Name != "A1" {
		t.Fatalf("list: %+v %v", s, err)
	}
	select {
	case m := <-events:
		if m.Type != protocol.TypeFrame {
			t.Fatalf("event %s", m.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	if err := cl.Call(protocol.TypeKillSession, protocol.KillSession{Session: "Z"}, nil); err == nil || err.Error() != "no session \"Z\"" {
		t.Fatalf("error reply: %v", err)
	}
	b.Close()
	<-cl.Done()
	if err := cl.Call(protocol.TypeListSessions, nil, nil); !errors.Is(err, protocol.ErrClosed) {
		t.Fatalf("call after close: %v", err)
	}
}
