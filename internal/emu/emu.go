// Package emu is GoaTTY's terminal emulator adapter (design rule 2): the only
// package that imports tuios.dev/vt. Everything else sees the Emulator
// interface and the grid and input types, so the emulator can be swapped for
// another one in this package alone.
//
// An Emulator is not safe for concurrent use: its owner (a pane) serialises
// calls with one mutex. Only the Reader returned by Responses may be read from
// another goroutine.
package emu

import (
	"io"

	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

// Callbacks are what the program tells the host while it prints. They run on
// the goroutine calling Write, with the owner's lock held: they must only
// record or send to a channel, never call back into the emulator.
type Callbacks struct {
	Title     func(title string)
	Cwd       func(dir string) // OSC 7
	Bell      func()
	Notify    func(title, body string)  // OSC 9, 99, 777
	Clipboard func(target, text string) // OSC 52 writes; target "c" or "p"
	// Mark is an OSC 133 shell mark: kind 'A' prompt, 'B' input, 'C' command
	// executed (cmd holds the command line), 'D' finished (exit, -1 unknown).
	Mark func(kind byte, line int, cmd string, exit int)
	// Private is an OSC whose number the emulator doesn't know (GoaTTY's own
	// shell integration uses one). data is valid only during the call.
	Private func(n int, data []byte)
}

// Emulator keeps the screen a program draws.
type Emulator interface {
	// Write feeds it what the program printed.
	Write(p []byte) (int, error)
	// Responses returns the replies the emulator sends back to the program
	// (cursor position, device attributes...). Copy it into the PTY from its
	// own goroutine; it returns io.EOF after Close.
	Responses() io.Reader
	// Resize sets the size in cells.
	Resize(cols, rows int)
	// Size returns the size in cells.
	Size() (cols, rows int)
	// Screen returns what a window shows, scrolled back scroll lines (0 =
	// live; clamped to the scrollback).
	Screen(scroll int) *grid.Screen
	// HistoryLen is the number of lines in the scrollback.
	HistoryLen() int
	// Text returns the text from a to b (inclusive, reading order) with
	// trailing spaces trimmed and soft wraps joined.
	Text(a, b input.Pos) string
	// TailText returns the last n rows of the screen that have text.
	TailText(n int) []string
	// String returns the screen as plain text.
	String() string
	// EncodeKey returns the bytes for a key press in the program's current
	// keyboard mode.
	EncodeKey(k input.Key) string
	// EncodeMouse returns the bytes for a mouse event when the program
	// reports the mouse, else "".
	EncodeMouse(m input.Mouse) string
	// Paste returns pasted text ready for the program: control characters
	// removed, wrapped in bracketed paste when the program asked for it.
	Paste(text string) []byte
	// Modes returns the modes a window acts on.
	Modes() grid.Modes
	// SetCellSize tells the emulator a cell's size in pixels.
	SetCellSize(w, h int)
	// Picture returns an image shown in the terminal, by id.
	Picture(id uint32) *Picture
	// SetCallbacks sets the callbacks.
	SetCallbacks(cb Callbacks)
	// Close stops the emulator.
	Close() error
}
