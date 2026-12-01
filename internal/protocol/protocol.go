// Package protocol is the client⇄server protocol: newline-delimited JSON over
// the Unix socket (VISION §3.4, task 2.1).
//
// Every line is a Msg. A request carries an ID; the server answers it with a
// "reply" Msg of the same ID. Frames and session events arrive unasked, with
// no ID. The first message of a connection is a hello carrying the protocol
// version, so an old client fails clearly instead of misreading.
package protocol

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
)

// Version is the protocol version in hello.
const Version = 1

// Message types.
const (
	// Requests (client → server).
	TypeHello         = "hello"
	TypeListSessions  = "list_sessions"
	TypeCreateSession = "create_session"
	TypeAttach        = "attach"
	TypeDetach        = "detach"
	TypeInput         = "input"
	TypeResize        = "resize"
	TypeScroll        = "scroll"
	TypeSelectText    = "select_text"
	TypeFontSize      = "font_size"
	TypeKillSession   = "kill_session"
	TypeReportState   = "report_state"
	TypeAction        = "action"
	TypeImage         = "image"

	// Server → client.
	TypeReply        = "reply"
	TypeFrame        = "frame"
	TypeSessionEvent = "session_event"
)

// Msg is one line on the socket.
type Msg struct {
	Type    string          `json:"type"`
	ID      int64           `json:"id,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// New builds a Msg with payload p encoded.
func New(typ string, id int64, p any) (Msg, error) {
	m := Msg{Type: typ, ID: id}
	if p != nil {
		b, err := json.Marshal(p)
		if err != nil {
			return Msg{}, err
		}
		m.Payload = b
	}
	return m, nil
}

// Decode reads the payload into p.
func (m Msg) Decode(p any) error {
	if len(m.Payload) == 0 {
		return nil
	}
	if err := json.Unmarshal(m.Payload, p); err != nil {
		return fmt.Errorf("%s payload: %w", m.Type, err)
	}
	return nil
}

// Hello opens a connection, in both directions.
type Hello struct {
	Proto   int    `json:"proto"`
	Client  string `json:"client,omitempty"` // "window", "cli", "hook"
	Version string `json:"version,omitempty"`
	PID     int    `json:"pid,omitempty"`
}

// Reply answers a request. Error is set when it failed; Payload holds the
// result otherwise.
type Reply struct {
	Error   string          `json:"error,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Err returns the reply's error, or nil.
func (r Reply) Err() error {
	if r.Error == "" {
		return nil
	}
	return errors.New(r.Error)
}

// SessionInfo describes a session or sub-session.
type SessionInfo struct {
	ID          string        `json:"id"`
	Letter      string        `json:"letter"`
	Name        string        `json:"name"`
	Kind        string        `json:"kind"` // "free", "orchestrator", "specialist"
	Parent      string        `json:"parent,omitempty"`
	Specialist  string        `json:"specialist,omitempty"`
	CreatedAt   time.Time     `json:"created_at"`
	LastTouched time.Time     `json:"last_touched_at"`
	Clients     int           `json:"attached_clients"`
	Command     string        `json:"command,omitempty"` // foreground program
	Agent       string        `json:"agent,omitempty"`
	State       string        `json:"state,omitempty"` // working, idle, blocked, done, unknown
	Cwd         string        `json:"cwd,omitempty"`
	Workspace   int           `json:"workspace,omitempty"`
	Sleeping    bool          `json:"sleeping,omitempty"` // saved, not running (after a reboot)
	Subs        []SessionInfo `json:"subs,omitempty"`
}

// Sessions is the reply to list_sessions.
type Sessions struct {
	Sessions []SessionInfo `json:"sessions"`
}

// CreateSession asks for a new session. With an empty Name and AutoName
// false the server uses the next default name; the client asks the person
// first when it should.
type CreateSession struct {
	Name    string   `json:"name,omitempty"`
	Cwd     string   `json:"cwd,omitempty"`
	Command []string `json:"command,omitempty"`
}

// Attach shows a session (or one of its sub-sessions) in this connection's
// window. Cols and Rows are the window's size in cells.
type Attach struct {
	Session string `json:"session"`
	Sub     string `json:"sub,omitempty"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	// Workspace is the Hyprland workspace the window is on, when known.
	Workspace int `json:"workspace,omitempty"`
	// Swap is set when the person switches this window to another session:
	// a window that shows that session takes this window's old one
	// ([window] swap_on_switch).
	Swap bool `json:"swap,omitempty"`
}

// Input is something typed into the attached terminal. Exactly one of Key,
// Paste and Mouse is set.
type Input struct {
	Key   *input.Key   `json:"key,omitempty"`
	Paste *string      `json:"paste,omitempty"`
	Mouse *input.Mouse `json:"mouse,omitempty"`
}

// Resize is the window's new size in cells.
type Resize struct {
	Cols  int `json:"cols"`
	Rows  int `json:"rows"`
	CellW int `json:"cell_w,omitempty"` // a cell's size in pixels, for images
	CellH int `json:"cell_h,omitempty"`
}

// Image asks for a picture shown in the attached terminal.
type Image struct {
	ID uint32 `json:"id"`
}

// ImageData is the reply: the picture as PNG.
type ImageData struct {
	PNG  []byte `json:"png"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// Scroll moves this window's viewport: by By lines, or to To when ToSet.
type Scroll struct {
	By    int  `json:"by,omitempty"`
	To    int  `json:"to,omitempty"`
	ToSet bool `json:"to_set,omitempty"`
}

// SelectText asks for the text between two positions.
type SelectText struct {
	A input.Pos `json:"a"`
	B input.Pos `json:"b"`
}

// Text is the reply to select_text.
type Text struct {
	Text string `json:"text"`
}

// FontSize changes the attached session's font size: set Size, or Delta, or
// Reset.
type FontSize struct {
	Size  float64 `json:"size,omitempty"`
	Delta float64 `json:"delta,omitempty"`
	Reset bool    `json:"reset,omitempty"`
}

// KillSession ends a session and its sub-sessions.
type KillSession struct {
	Session string `json:"session"`
}

// ReportState is sent by `goatty report-state` from an agent's hook.
type ReportState struct {
	PaneID       string `json:"pane_id"`
	State        string `json:"state"`
	Agent        string `json:"agent,omitempty"`
	AgentSession string `json:"agent_session,omitempty"`
	Transcript   string `json:"transcript,omitempty"` // the agent's own conversation log
	Event        string `json:"event,omitempty"`      // the hook's event name
	Prompt       string `json:"prompt,omitempty"`     // the prompt just submitted
	Message      string `json:"message,omitempty"`
}

// Action asks the server to do something for the attached session, such as
// "make_orchestrator".
type Action struct {
	Name string   `json:"name"`
	Args []string `json:"args,omitempty"`
}

// Frame is a screen update for the attached terminal.
type Frame struct {
	grid.Frame
	FontSize float64     `json:"font_size,omitempty"`
	Session  SessionInfo `json:"session"`
}

// SessionEvent tells a window about its session.
type SessionEvent struct {
	Kind    string      `json:"kind"` // "ended", "message", "ask", "choose_skills"
	Session SessionInfo `json:"session"`
	Message string      `json:"message,omitempty"`
	// Action is sent back (as an Action request) when the person answers
	// yes to an "ask".
	Action string `json:"action,omitempty"`
	// Options and Selected are the skills offered and pre-checked in
	// "choose_skills".
	Options  []string `json:"options,omitempty"`
	Selected []string `json:"selected,omitempty"`
}
