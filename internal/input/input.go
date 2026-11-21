// Package input holds the input events a window sends to a terminal: keys,
// typed text, the mouse and pastes. They are plain values, so they travel over
// the client⇄server socket unchanged (task 2.1).
package input

import uv "github.com/charmbracelet/ultraviolet"

// Key is a key press. Code is a printable rune (the unshifted key) or one of
// the special keys of package ultraviolet (uv.KeyUp, uv.KeyF1, ...); Text is
// what the key types, empty for special keys and Ctrl or Alt combinations.
type Key = uv.Key

// Mod is a set of modifier keys.
type Mod = uv.KeyMod

// Modifier keys.
const (
	ModShift = uv.ModShift
	ModAlt   = uv.ModAlt
	ModCtrl  = uv.ModCtrl
	ModSuper = uv.ModSuper
)

// MouseKind says what the mouse did.
type MouseKind uint8

// Mouse event kinds.
const (
	MousePress MouseKind = iota
	MouseRelease
	MouseMotion
	MouseWheel
)

// Button is a mouse button, as numbered by X11 (1 left, 2 middle, 3 right,
// 4/5 wheel up/down).
type Button = uv.MouseButton

// Mouse buttons.
const (
	ButtonNone      = uv.MouseNone
	ButtonLeft      = uv.MouseLeft
	ButtonMiddle    = uv.MouseMiddle
	ButtonRight     = uv.MouseRight
	ButtonWheelUp   = uv.MouseWheelUp
	ButtonWheelDown = uv.MouseWheelDown
)

// Mouse is a mouse event at a cell of the screen.
type Mouse struct {
	Kind   MouseKind `json:"kind"`
	X      int       `json:"x"`
	Y      int       `json:"y"`
	Button Button    `json:"button,omitempty"`
	Mod    Mod       `json:"mod,omitempty"`
}

// Pos is a position in a terminal's text: Line counts from the oldest
// scrollback line (0), through the scrollback and on into the screen.
type Pos struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// Before reports whether p comes before q in reading order.
func (p Pos) Before(q Pos) bool {
	return p.Line < q.Line || p.Line == q.Line && p.Col < q.Col
}
