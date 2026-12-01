package server

import (
	"bytes"
	"errors"
	"fmt"
	"image/png"
	"os"
	"time"

	"github.com/gecarval/GoATTY/internal/protocol"
	"github.com/gecarval/GoATTY/internal/session"
)

// Version is reported in hello.
var Version = "dev"

// handle answers one request on the loop. It returns the reply and whether
// there is one (input, resize and scroll get none).
func (s *Server) handle(c *client, m protocol.Msg) (protocol.Msg, bool) {
	p, err := s.dispatch(c, m)
	switch m.Type {
	case protocol.TypeInput, protocol.TypeResize, protocol.TypeScroll:
		if err != nil {
			s.log.Printf("%s: %v", m.Type, err)
		}
		return protocol.Msg{}, false
	}
	return protocol.ReplyTo(m, p, err), true
}

var errNotAttached = errors.New("this window shows no session")

func (s *Server) dispatch(c *client, m protocol.Msg) (any, error) {
	switch m.Type {
	case protocol.TypeHello:
		var h protocol.Hello
		if err := m.Decode(&h); err != nil {
			return nil, err
		}
		c.kind, c.pid = h.Client, h.PID
		return protocol.Hello{Proto: protocol.Version, Client: "server", Version: Version, PID: os.Getpid()}, nil

	case protocol.TypeListSessions:
		return protocol.Sessions{Sessions: s.list()}, nil

	case protocol.TypeCreateSession:
		var r protocol.CreateSession
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		se, err := s.createSession(r.Name, r.Cwd, r.Command)
		if err != nil {
			return nil, err
		}
		return s.info(se), nil

	case protocol.TypeAttach:
		var r protocol.Attach
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		key := r.Session
		if r.Sub != "" {
			key = r.Sub
		}
		se := s.find(key)
		if se == nil {
			return nil, fmt.Errorf("no session %q", key)
		}
		if se.meta.Kind == session.Specialist && r.Sub == "" {
			return nil, fmt.Errorf("%s is a specialist: attach to its orchestrator's session", se.meta.Name)
		}
		top := se
		for top.parent != nil {
			top = top.parent
		}
		if top.sleeping != nil {
			if err := s.wake(top); err != nil {
				return nil, fmt.Errorf("waking %s: %w", top.meta.Name, err)
			}
		}
		if r.Swap && s.cfg.Window.SwapOnSwitch {
			s.swapInto(c, se)
		}
		s.attach(c, se, r.Cols, r.Rows)
		if r.Workspace > 0 {
			se.meta.Workspace = r.Workspace
		}
		return s.info(se), nil

	case protocol.TypeDetach:
		s.detach(c)
		return nil, nil

	case protocol.TypeInput:
		var r protocol.Input
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		return nil, s.input(c, r)

	case protocol.TypeResize:
		var r protocol.Resize
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		c.cols, c.rows = r.Cols, r.Rows
		if c.sess != nil {
			s.fit(c.sess)
			if r.CellW > 0 && r.CellH > 0 && c.sess.lay != nil {
				c.sess.lay.SetCellSize(r.CellW, r.CellH)
			}
		}
		return nil, nil

	case protocol.TypeImage:
		var r protocol.Image
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		if c.sess == nil || c.sess.lay == nil {
			return nil, errNotAttached
		}
		pic := c.sess.lay.Picture(r.ID)
		if pic == nil {
			return nil, fmt.Errorf("no picture %d", r.ID)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, pic.Img); err != nil {
			return nil, err
		}
		return protocol.ImageData{PNG: buf.Bytes(), Cols: pic.Cols, Rows: pic.Rows}, nil

	case protocol.TypeScroll:
		var r protocol.Scroll
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		if r.ToSet {
			c.scrollTo(r.To)
		} else {
			c.scrollBy(r.By)
		}
		return nil, nil

	case protocol.TypeSelectText:
		var r protocol.SelectText
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		if c.sess == nil {
			return nil, errNotAttached
		}
		return protocol.Text{Text: c.sess.view().Text(r.A, r.B)}, nil

	case protocol.TypeFontSize:
		var r protocol.FontSize
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		if c.sess == nil {
			return nil, errNotAttached
		}
		se := c.sess
		switch {
		case r.Reset:
			se.meta.FontSize = 0
		case r.Size > 0:
			se.meta.FontSize = r.Size
		default:
			se.meta.FontSize = s.fontSize(se) + r.Delta
		}
		se.meta.FontSize = max(se.meta.FontSize, 4)
		s.refresh(se)
		return nil, nil

	case protocol.TypeKillSession:
		var r protocol.KillSession
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		se := s.find(r.Session)
		if se == nil {
			return nil, fmt.Errorf("no session %q", r.Session)
		}
		s.killSession(se)
		return nil, nil

	case protocol.TypeReportState:
		var r protocol.ReportState
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		return nil, s.reportState(r)

	case protocol.TypeAction:
		var r protocol.Action
		if err := m.Decode(&r); err != nil {
			return nil, err
		}
		return nil, s.action(c, r)
	}
	return nil, fmt.Errorf("unknown request %q", m.Type)
}

// list returns the session tree, most recently touched first.
func (s *Server) list() []protocol.SessionInfo {
	metas := make([]*session.Meta, 0, len(s.sessions))
	byMeta := map[*session.Meta]*sess{}
	for _, se := range s.sessions {
		metas = append(metas, &se.meta)
		byMeta[&se.meta] = se
	}
	session.ByLastTouched(metas)
	out := make([]protocol.SessionInfo, 0, len(metas))
	for _, m := range metas {
		out = append(out, s.info(byMeta[m]))
	}
	return out
}

// attach shows se in c's window. Loop only.
// A size of 0 keeps the window's last size.
func (s *Server) attach(c *client, se *sess, cols, rows int) {
	if cols > 0 && rows > 0 {
		c.cols, c.rows = cols, rows
	}
	if c.sess == se {
		s.fit(se)
		return
	}
	s.detach(c)
	c.sess = se
	se.clients[c] = struct{}{}
	se.syncWatchers()
	s.fit(se)
	in := s.info(se)
	c.setSource(se.view(), &in)
	s.refresh(se) // the client count changed for every window
	if c.kind == "window" {
		s.reopenSubWindows(se)
		s.skillChoice(c, se)
	}
}

// detach takes the session off c's window; the session keeps running
// (task 2.5) and grows back to its remaining windows. Loop only.
func (s *Server) detach(c *client) {
	se := c.sess
	if se == nil {
		return
	}
	delete(se.clients, c)
	se.syncWatchers()
	c.sess = nil
	c.setSource(nil, nil)
	s.fit(se)
	s.refresh(se)
}

// input types into the attached session. Keys and pastes from a window
// count as human input for last_touched_at (task 3.1).
func (s *Server) input(c *client, r protocol.Input) error {
	se := c.sess
	if se == nil {
		return errNotAttached
	}
	v := se.view()
	switch {
	case r.Key != nil:
		se.meta.Touch(time.Now())
		c.scrollTo(0)
		s.noteInput(se, "user", r.Key, nil)
		return v.Key(*r.Key)
	case r.Paste != nil:
		se.meta.Touch(time.Now())
		c.scrollTo(0)
		s.noteInput(se, "user", nil, r.Paste)
		return v.Paste(*r.Paste)
	case r.Mouse != nil:
		_, err := v.Mouse(*r.Mouse)
		return err
	}
	return nil
}

// action carries out a window's action for its session.
func (s *Server) action(c *client, a protocol.Action) error {
	if c.sess == nil {
		return errNotAttached
	}
	switch a.Name {
	case "make_orchestrator":
		return s.promoteAction(c.sess)
	case "orchestrator_yes":
		return s.makeOrchestrator(c.sess)
	case "set_skills":
		return s.setSkills(c.sess, a.Args)
	case "set_skills_default":
		return s.setSkills(c.sess, c.sess.skills)
	}
	return s.paneAction(c.sess, a.Name)
}

// swapInto runs before c switches to target: one window that shows target
// takes c's current session, so switching between two windows' sessions
// swaps them instead of showing one session twice. Loop only.
func (s *Server) swapInto(c *client, target *sess) {
	old := c.sess
	if old == nil || old == target || old.ended {
		return
	}
	for other := range target.clients {
		if other != c && other.kind == "window" {
			s.attach(other, old, 0, 0)
			return
		}
	}
}
