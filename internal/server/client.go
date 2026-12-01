package server

import (
	"sync"
	"time"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/protocol"
)

// frameInterval is the shortest time between two frames to one window.
const frameInterval = time.Second / 60

// client is one connection: a window, or a CLI command.
type client struct {
	s      *Server
	conn   *protocol.Conn
	kickCh chan struct{}
	done   chan struct{}
	once   sync.Once

	// Owned by the loop.
	sess       *sess
	cols, rows int
	kind       string // from hello: "window", "cli", "hook"
	pid        int    // the client process, to ask Hyprland about focus

	// Shared with the writer goroutine.
	mu        sync.Mutex
	src       source
	scroll    int
	lastHist  int
	last      *grid.Screen
	info      protocol.SessionInfo
	font      float64
	infoDirty bool
	infoVer   uint64 // bumped on every info change, so one made while a frame is sent isn't lost
	events    []protocol.SessionEvent
}

func newClient(s *Server, conn *protocol.Conn) *client {
	return &client{s: s, conn: conn, kickCh: make(chan struct{}, 1), done: make(chan struct{})}
}

// kick asks the writer for a frame. Any goroutine.
func (c *client) kick() {
	select {
	case c.kickCh <- struct{}{}:
	default:
	}
}

func (c *client) close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}

// setSource points the window at a terminal; the next frame is full.
func (c *client) setSource(src source, info *protocol.SessionInfo) {
	c.mu.Lock()
	c.src, c.scroll, c.last, c.lastHist = src, 0, nil, 0
	if info != nil {
		c.info, c.infoDirty = *info, true
		c.infoVer++
	}
	c.mu.Unlock()
	c.kick()
}

// setInfo updates the session details the window shows.
func (c *client) setInfo(in protocol.SessionInfo, font float64) {
	c.mu.Lock()
	c.info, c.font, c.infoDirty = in, font, true
	c.infoVer++
	c.mu.Unlock()
	c.kick()
}

// queueEvent sends a session event after the next frame.
func (c *client) queueEvent(ev protocol.SessionEvent) {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
	c.kick()
}

// scrollBy moves the viewport; scrollTo sets it.
func (c *client) scrollBy(n int) {
	c.mu.Lock()
	c.scroll = max(c.scroll+n, 0)
	c.mu.Unlock()
	c.kick()
}

func (c *client) scrollTo(n int) {
	c.mu.Lock()
	c.scroll = max(n, 0)
	c.mu.Unlock()
	c.kick()
}

// writeLoop sends frames and events, at most one frame per frameInterval.
// A frame is the difference from what this window last got, so typing one
// character sends a few cells (task 2.3).
func (c *client) writeLoop() {
	var lastSend time.Time
	for {
		select {
		case <-c.kickCh:
		case <-c.done:
			return
		}
		if wait := frameInterval - time.Since(lastSend); wait > 0 {
			select {
			case <-time.After(wait):
			case <-c.done:
				return
			}
		}

		c.mu.Lock()
		src, scroll, lastHist, last := c.src, c.scroll, c.lastHist, c.last
		info, font, infoDirty, ver := c.info, c.font, c.infoDirty, c.infoVer
		events := c.events
		c.events = nil
		c.mu.Unlock()

		if src != nil {
			hist := src.HistoryLen()
			if scroll > 0 && hist > lastHist && last != nil {
				scroll += hist - lastHist // stay on the same lines while scrolled back
			}
			scr := src.Screen(scroll)
			f, changed := grid.Diff(last, scr)
			if changed || infoDirty {
				err := c.conn.SendTyped(protocol.TypeFrame, 0, protocol.Frame{Frame: f, FontSize: font, Session: info})
				if err != nil {
					c.close()
					return
				}
				lastSend = time.Now()
			}
			c.mu.Lock()
			if c.src == src {
				c.last, c.scroll, c.lastHist = scr, scr.Scroll, hist
				if c.infoVer == ver {
					c.infoDirty = false
				} else {
					c.kick() // changed while this frame went out: send again
				}
			}
			c.mu.Unlock()
		}
		for _, ev := range events {
			if err := c.conn.SendTyped(protocol.TypeSessionEvent, 0, ev); err != nil {
				c.close()
				return
			}
		}
	}
}
