package protocol

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

// MaxLine is the longest message accepted, to bound memory per connection.
const MaxLine = 64 << 20

// Conn sends and receives Msgs on a stream. Send is safe from several
// goroutines; Recv must be called from one.
type Conn struct {
	rw  io.ReadWriteCloser
	sc  *bufio.Scanner
	mu  sync.Mutex
	enc *json.Encoder
}

// NewConn wraps a stream.
func NewConn(rw io.ReadWriteCloser) *Conn {
	sc := bufio.NewScanner(rw)
	sc.Buffer(make([]byte, 64<<10), MaxLine)
	return &Conn{rw: rw, sc: sc, enc: json.NewEncoder(rw)}
}

// Send writes one message.
func (c *Conn) Send(m Msg) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enc.Encode(m)
}

// SendTyped encodes p and writes it as a message.
func (c *Conn) SendTyped(typ string, id int64, p any) error {
	m, err := New(typ, id, p)
	if err != nil {
		return err
	}
	return c.Send(m)
}

// Recv reads one message.
func (c *Conn) Recv() (Msg, error) {
	if !c.sc.Scan() {
		if err := c.sc.Err(); err != nil {
			return Msg{}, err
		}
		return Msg{}, io.EOF
	}
	var m Msg
	if err := json.Unmarshal(c.sc.Bytes(), &m); err != nil {
		return Msg{}, fmt.Errorf("bad message: %w", err)
	}
	return m, nil
}

// Close closes the stream.
func (c *Conn) Close() error { return c.rw.Close() }

// ErrClosed is returned by calls on a client whose connection ended.
var ErrClosed = errors.New("connection to the goatty server closed")

// Client is the client side of a connection: requests with replies, and a
// handler for what the server sends unasked (frames, session events).
type Client struct {
	conn *Conn

	mu      sync.Mutex
	next    int64
	pending map[int64]chan Msg
	onEvent func(Msg)
	done    chan struct{}
	err     error

	// Timeout bounds every Call; 0 means 10 s.
	Timeout time.Duration
}

// Dial connects to the server at a socket path and says hello.
func Dial(path, client string) (*Client, error) {
	c, err := net.Dial("unix", path)
	if err != nil {
		return nil, err
	}
	cl := NewClient(NewConn(c))
	var h Hello
	if err := cl.Call(TypeHello, Hello{Proto: Version, Client: client}, &h); err != nil {
		cl.Close()
		return nil, err
	}
	if h.Proto != Version {
		cl.Close()
		return nil, fmt.Errorf("server speaks protocol %d, this goatty speaks %d: restart the server", h.Proto, Version)
	}
	return cl, nil
}

// NewClient starts reading the connection.
func NewClient(conn *Conn) *Client {
	c := &Client{conn: conn, pending: map[int64]chan Msg{}, done: make(chan struct{})}
	go c.readLoop()
	return c
}

// OnEvent sets the handler for unasked messages. It runs on the reading
// goroutine: replies wait while it runs.
func (c *Client) OnEvent(fn func(Msg)) {
	c.mu.Lock()
	c.onEvent = fn
	c.mu.Unlock()
}

func (c *Client) readLoop() {
	var err error
	for {
		var m Msg
		m, err = c.conn.Recv()
		if err != nil {
			break
		}
		if m.Type == TypeReply {
			c.mu.Lock()
			ch := c.pending[m.ID]
			delete(c.pending, m.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		c.mu.Lock()
		fn := c.onEvent
		c.mu.Unlock()
		if fn != nil {
			fn(m)
		}
	}
	c.mu.Lock()
	c.err = err
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
}

// Done is closed when the connection ended.
func (c *Client) Done() <-chan struct{} { return c.done }

// Call sends a request and decodes the reply's payload into resp (which may
// be nil).
func (c *Client) Call(typ string, req, resp any) error {
	c.mu.Lock()
	if c.err != nil || isClosed(c.done) {
		c.mu.Unlock()
		return ErrClosed
	}
	c.next++
	id := c.next
	ch := make(chan Msg, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	if err := c.conn.SendTyped(typ, id, req); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return err
	}
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		var r Reply
		if err := m.Decode(&r); err != nil {
			return err
		}
		if err := r.Err(); err != nil {
			return err
		}
		if resp != nil && len(r.Payload) > 0 {
			return json.Unmarshal(r.Payload, resp)
		}
		return nil
	case <-time.After(timeout):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: no answer from the goatty server after %v", typ, timeout)
	}
}

// Notify sends a message that gets no reply (input, resize, scroll).
func (c *Client) Notify(typ string, p any) error {
	if isClosed(c.done) {
		return ErrClosed
	}
	return c.conn.SendTyped(typ, 0, p)
}

// Close ends the connection.
func (c *Client) Close() error { return c.conn.Close() }

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// ReplyTo builds the reply to request m: payload p, or err.
func ReplyTo(m Msg, p any, err error) Msg {
	r := Reply{}
	if err != nil {
		r.Error = err.Error()
	} else if p != nil {
		b, merr := json.Marshal(p)
		if merr != nil {
			r.Error = merr.Error()
		} else {
			r.Payload = b
		}
	}
	out, _ := New(TypeReply, m.ID, r)
	return out
}
