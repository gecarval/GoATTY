package client

import (
	"bytes"
	"image"
	"image/png"
	"sync"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
	"github.com/gecarval/GoATTY/internal/protocol"
)

// Remote is a session shown from the server: it applies the frames the
// server sends and forwards input. It implements window.Terminal.
type Remote struct {
	c *protocol.Client

	mu      sync.Mutex
	scr     *grid.Screen
	info    protocol.SessionInfo
	font    float64
	notify  func()
	ended   chan struct{}
	endOnce sync.Once
	why     string
	onEv    func(protocol.SessionEvent)

	cellW, cellH int
	pics         map[uint32]remotePic
	fetching     map[uint32]bool
}

// OnSessionEvent sets a handler for questions, messages and skill choices
// from the server.
func (r *Remote) OnSessionEvent(fn func(protocol.SessionEvent)) {
	r.mu.Lock()
	r.onEv = fn
	r.mu.Unlock()
}

// Attach shows a session (by name or id; sub for a sub-session) on c and
// returns it as a terminal. cols and rows are the window's size in cells
// (0 to let the first resize set them).
func Attach(c *protocol.Client, sess, sub string, cols, rows int) (*Remote, error) {
	return attach(c, protocol.Attach{Session: sess, Sub: sub, Cols: cols, Rows: rows})
}

// Switch attaches like Attach, for a person switching sessions: a window
// that showed the target takes this window's old session.
func Switch(c *protocol.Client, sess string) (*Remote, error) {
	return attach(c, protocol.Attach{Session: sess, Swap: true})
}

func attach(c *protocol.Client, a protocol.Attach) (*Remote, error) {
	r := &Remote{c: c, scr: grid.NewScreen(1, 1), ended: make(chan struct{})}
	c.OnEvent(r.onEvent)
	var info protocol.SessionInfo
	if err := c.Call(protocol.TypeAttach, a, &info); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.info = info
	r.mu.Unlock()
	go func() {
		select {
		case <-c.Done():
			r.end("the connection to the goatty server closed")
		case <-r.ended:
		}
	}()
	return r, nil
}

func (r *Remote) onEvent(m protocol.Msg) {
	switch m.Type {
	case protocol.TypeFrame:
		var f protocol.Frame
		if err := m.Decode(&f); err != nil {
			return
		}
		r.mu.Lock()
		r.scr.Apply(f.Frame)
		r.info = f.Session
		if f.FontSize > 0 {
			r.font = f.FontSize
		}
		fn := r.notify
		r.mu.Unlock()
		if fn != nil {
			fn()
		}
	case protocol.TypeSessionEvent:
		var ev protocol.SessionEvent
		if err := m.Decode(&ev); err != nil {
			return
		}
		if ev.Kind == "ended" {
			r.end("session " + ev.Session.Name + " ended")
			return
		}
		r.mu.Lock()
		fn := r.onEv
		r.mu.Unlock()
		if fn != nil {
			go fn(ev)
		}
	}
}

func (r *Remote) end(why string) {
	r.endOnce.Do(func() {
		r.mu.Lock()
		r.why = why
		fn := r.notify
		r.mu.Unlock()
		close(r.ended)
		if fn != nil {
			fn()
		}
	})
}

// Why says why the terminal ended.
func (r *Remote) Why() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.why
}

// Info returns the session's latest details.
func (r *Remote) Info() protocol.SessionInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.info
}

// Screen returns a copy of the current picture.
func (r *Remote) Screen() *grid.Screen {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.scr.Clone()
}

// SetNotify sets the change function.
func (r *Remote) SetNotify(fn func()) {
	r.mu.Lock()
	r.notify = fn
	r.mu.Unlock()
}

// Key sends a key press.
func (r *Remote) Key(k input.Key) {
	_ = r.c.Notify(protocol.TypeInput, protocol.Input{Key: &k})
}

// Paste sends pasted text; the server makes it safe.
func (r *Remote) Paste(text string) {
	_ = r.c.Notify(protocol.TypeInput, protocol.Input{Paste: &text})
}

// Mouse sends a mouse event when the program reports the mouse.
func (r *Remote) Mouse(m input.Mouse) bool {
	r.mu.Lock()
	on := r.scr.Modes.Mouse
	r.mu.Unlock()
	if !on {
		return false
	}
	_ = r.c.Notify(protocol.TypeInput, protocol.Input{Mouse: &m})
	return true
}

// Resize tells the server this window's size.
func (r *Remote) Resize(cols, rows int) {
	r.mu.Lock()
	cw, ch := r.cellW, r.cellH
	r.mu.Unlock()
	_ = r.c.Notify(protocol.TypeResize, protocol.Resize{Cols: cols, Rows: rows, CellW: cw, CellH: ch})
}

// SetCellSize remembers a cell's size in pixels; the next Resize sends it.
func (r *Remote) SetCellSize(w, h int) {
	r.mu.Lock()
	r.cellW, r.cellH = w, h
	r.mu.Unlock()
}

// Picture returns a picture shown in the session, fetching it from the
// server the first time (nil until it arrives; the window redraws then).
func (r *Remote) Picture(id uint32) (image.Image, int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.pics[id]; ok {
		return p.img, p.cols, p.rows
	}
	if r.fetching == nil {
		r.fetching, r.pics = map[uint32]bool{}, map[uint32]remotePic{}
	}
	if !r.fetching[id] {
		r.fetching[id] = true
		go r.fetch(id)
	}
	return nil, 0, 0
}

type remotePic struct {
	img        image.Image
	cols, rows int
}

func (r *Remote) fetch(id uint32) {
	var d protocol.ImageData
	err := r.c.Call(protocol.TypeImage, protocol.Image{ID: id}, &d)
	var img image.Image
	if err == nil {
		img, err = png.Decode(bytes.NewReader(d.PNG))
	}
	r.mu.Lock()
	delete(r.fetching, id)
	if err == nil {
		if len(r.pics) > 64 { // keep the cache small: pictures come back on demand
			clear(r.pics)
		}
		r.pics[id] = remotePic{img: img, cols: d.Cols, rows: d.Rows}
	}
	fn := r.notify
	r.mu.Unlock()
	if fn != nil && err == nil {
		fn()
	}
}

// ScrollBy moves this window's viewport.
func (r *Remote) ScrollBy(n int) { _ = r.c.Notify(protocol.TypeScroll, protocol.Scroll{By: n}) }

// ScrollTo sets this window's viewport.
func (r *Remote) ScrollTo(n int) {
	_ = r.c.Notify(protocol.TypeScroll, protocol.Scroll{To: n, ToSet: true})
}

// Text asks the server for the selected text.
func (r *Remote) Text(a, b input.Pos) string {
	var t protocol.Text
	if err := r.c.Call(protocol.TypeSelectText, protocol.SelectText{A: a, B: b}, &t); err != nil {
		return ""
	}
	return t.Text
}

// Done is closed when the session ended or the server went away.
func (r *Remote) Done() <-chan struct{} { return r.ended }

// Close detaches: the session keeps running (task 2.5).
func (r *Remote) Close() {
	_ = r.c.Call(protocol.TypeDetach, nil, nil)
	r.end("detached")
}

// Release forgets the session without detaching, after the connection was
// attached to another session.
func (r *Remote) Release() { r.end("switched") }

// FontSize returns the session's font size (0 until the first frame).
func (r *Remote) FontSize() float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.font
}

// SetFontSize changes the session's font size in every window.
func (r *Remote) SetFontSize(pt float64) {
	_ = r.c.Call(protocol.TypeFontSize, protocol.FontSize{Size: pt}, nil)
}

// ResetFontSize returns the session to the configured size.
func (r *Remote) ResetFontSize() {
	_ = r.c.Call(protocol.TypeFontSize, protocol.FontSize{Reset: true}, nil)
}

// Action asks the server to carry out an action for this session.
func (r *Remote) Action(name string, args ...string) error {
	return r.c.Call(protocol.TypeAction, protocol.Action{Name: name, Args: args}, nil)
}
