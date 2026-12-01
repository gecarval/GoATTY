// Package pane runs one program on a pseudo-terminal and keeps its screen in
// an emulator: the three-part machine behind every session, sub-session and
// helper pane (SERVER_API_GUIDE §0).
//
// One goroutine reads the PTY and feeds the emulator, another copies the
// emulator's replies back into the PTY. Every other read of the screen goes
// through the pane's methods, which hold the same lock.
package pane

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/creack/pty"

	"github.com/gecarval/GoATTY/internal/emu"
	"github.com/gecarval/GoATTY/internal/grid"
	"github.com/gecarval/GoATTY/internal/input"
)

// Options describe the program a pane runs.
type Options struct {
	Command    []string // program and arguments; empty = $SHELL (or /bin/sh)
	Dir        string   // working directory; "" = the current one
	Env        []string // added to the environment (GOATTY_SESSION=..., ...)
	Cols, Rows int      // size in cells
	Scrollback int      // history lines; 0 = the emulator's default
	CellW      int      // a cell's size in pixels, when known
	CellH      int

	// OnChange is called after new output reached the screen, from the
	// reader goroutine without the lock held. It must not block.
	OnChange func()
	// OnExit is called once, after the program exited and its output was
	// read to the end.
	OnExit func(code int)
	// Callbacks are passed to the emulator (title, cwd, OSC 133 marks...).
	Callbacks emu.Callbacks
}

// Pane is a program on a PTY with its screen.
type Pane struct {
	mu   sync.Mutex
	term emu.Emulator
	ptmx *os.File
	cmd  *exec.Cmd

	done     chan struct{}
	exitCode int
	closing  sync.Once

	cellW, cellH int // a cell's size in pixels, when a window told us
}

// DefaultCommand is the user's shell, or /bin/sh.
func DefaultCommand() []string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return []string{sh}
	}
	return []string{"/bin/sh"}
}

// New starts the program and returns its pane.
func New(o Options) (*Pane, error) {
	if len(o.Command) == 0 {
		o.Command = DefaultCommand()
	}
	o.Cols, o.Rows = max(o.Cols, 1), max(o.Rows, 1)

	cmd := exec.Command(o.Command[0], o.Command[1:]...)
	cmd.Dir = o.Dir
	cmd.Env = append(baseEnv(), o.Env...)

	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(o.Cols), Rows: uint16(o.Rows),
		X: uint16(o.Cols * o.CellW), Y: uint16(o.Rows * o.CellH)})
	if err != nil {
		return nil, fmt.Errorf("start %s: %w", o.Command[0], err)
	}
	p := &Pane{
		term: emu.New(o.Cols, o.Rows, o.Scrollback),
		ptmx: ptmx,
		cmd:  cmd,
		done: make(chan struct{}),
	}
	p.term.SetCallbacks(o.Callbacks)
	if o.CellW > 0 && o.CellH > 0 {
		p.cellW, p.cellH = o.CellW, o.CellH
		p.term.SetCellSize(o.CellW, o.CellH)
	}

	go func() { _, _ = io.Copy(ptmx, p.term.Responses()) }()
	go p.readLoop(o.OnChange, o.OnExit)
	return p, nil
}

// baseEnv is the environment every program in GoATTY gets, before the
// caller's additions.
func baseEnv() []string {
	env := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		switch {
		case hasKey(kv, "TERM"), hasKey(kv, "COLORTERM"), hasKey(kv, "TERM_PROGRAM"),
			hasKey(kv, "KITTY_WINDOW_ID"), hasKey(kv, "KITTY_PID"):
			continue
		}
		env = append(env, kv)
	}
	return append(env, "TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=goatty")
}

func hasKey(kv, key string) bool {
	return len(kv) > len(key) && kv[:len(key)] == key && kv[len(key)] == '='
}

// readLoop feeds the program's output into the emulator until the PTY
// closes, then waits for the program.
func (p *Pane) readLoop(onChange func(), onExit func(int)) {
	buf := make([]byte, 64*1024)
	for {
		n, err := p.ptmx.Read(buf)
		if n > 0 {
			p.mu.Lock()
			_, _ = p.term.Write(buf[:n])
			p.mu.Unlock()
			if onChange != nil {
				onChange()
			}
		}
		if err != nil {
			break // EIO once the program and its children closed the PTY
		}
	}
	code := 0
	if err := p.cmd.Wait(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	p.exitCode = code
	p.mu.Lock()
	_ = p.term.Close()
	p.mu.Unlock()
	_ = p.ptmx.Close()
	close(p.done)
	if onExit != nil {
		onExit(code)
	}
}

// Pid returns the program's process id (also its process group).
func (p *Pane) Pid() int { return p.cmd.Process.Pid }

// Done is closed when the program has exited.
func (p *Pane) Done() <-chan struct{} { return p.done }

// ExitCode is the program's exit code, valid after Done is closed.
func (p *Pane) ExitCode() int { return p.exitCode }

// Exited reports whether the program has exited.
func (p *Pane) Exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// ErrExited is returned when writing to a pane whose program has exited.
var ErrExited = errors.New("pane: the program has exited")

// Write sends raw bytes to the program, as if typed.
func (p *Pane) Write(b []byte) error {
	if p.Exited() {
		return ErrExited
	}
	_, err := p.ptmx.Write(b)
	return err
}

// Key sends a key press, encoded for the program's keyboard mode.
func (p *Pane) Key(k input.Key) error {
	p.mu.Lock()
	s := p.term.EncodeKey(k)
	p.mu.Unlock()
	if s == "" {
		return nil
	}
	return p.Write([]byte(s))
}

// Paste sends pasted text: control characters removed, bracketed when the
// program asked for it.
func (p *Pane) Paste(text string) error {
	p.mu.Lock()
	b := p.term.Paste(text)
	p.mu.Unlock()
	return p.Write(b)
}

// Mouse sends a mouse event when the program reports the mouse; it returns
// false when the program doesn't (the window then selects text instead).
func (p *Pane) Mouse(m input.Mouse) (bool, error) {
	p.mu.Lock()
	s := p.term.EncodeMouse(m)
	p.mu.Unlock()
	if s == "" {
		return false, nil
	}
	return true, p.Write([]byte(s))
}

// Resize resizes the PTY and the emulator together.
func (p *Pane) Resize(cols, rows int) error {
	cols, rows = max(cols, 1), max(rows, 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, r := p.term.Size(); c == cols && r == rows {
		return nil
	}
	p.term.Resize(cols, rows)
	return p.setsizeLocked()
}

// setsizeLocked tells the PTY the size in cells and pixels.
func (p *Pane) setsizeLocked() error {
	if p.Exited() {
		return nil
	}
	cols, rows := p.term.Size()
	return pty.Setsize(p.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows),
		X: uint16(cols * p.cellW), Y: uint16(rows * p.cellH)})
}

// SetCellSize tells the program a cell's size in pixels (TIOCGWINSZ and
// size reports), which image programs such as kitten icat need.
func (p *Pane) SetCellSize(w, h int) error {
	if w <= 0 || h <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cellW == w && p.cellH == h {
		return nil
	}
	p.cellW, p.cellH = w, h
	p.term.SetCellSize(w, h)
	return p.setsizeLocked()
}

// Picture returns an image shown in the terminal, by id.
func (p *Pane) Picture(id uint32) *emu.Picture {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Picture(id)
}

// Size returns the size in cells.
func (p *Pane) Size() (cols, rows int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Size()
}

// Screen returns the viewport scrolled back scroll lines.
func (p *Pane) Screen(scroll int) *grid.Screen {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Screen(scroll)
}

// Text returns the text between two positions (see emu.Emulator.Text).
func (p *Pane) Text(a, b input.Pos) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Text(a, b)
}

// HistoryLen is the number of scrollback lines.
func (p *Pane) HistoryLen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.HistoryLen()
}

// TailText returns the last n rows of the screen that have text.
func (p *Pane) TailText(n int) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.TailText(n)
}

// String returns the screen as plain text.
func (p *Pane) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.String()
}

// Do runs fn with the emulator under the pane's lock, for reads the methods
// above don't cover.
func (p *Pane) Do(fn func(e emu.Emulator)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn(p.term)
}

// Close hangs up the program: SIGHUP to every process group in its session,
// like a terminal window closing. Every group, not only the shell's: a shell
// with job control puts background jobs in groups of their own, and some
// shells (dash) don't pass the hangup on, so those jobs would outlive the
// pane. It returns at once; Done closes when the program is gone.
func (p *Pane) Close() {
	p.closing.Do(func() {
		if !p.Exited() {
			for _, g := range sessionGroups(p.Pid()) {
				_ = syscall.Kill(-g, syscall.SIGHUP)
			}
		}
	})
}

// sessionGroups returns the process groups in session sid, starting with
// sid's own: the program runs as the leader of its session (pty.Start sets
// Setsid). Processes that left with setsid aren't in it any more.
func sessionGroups(sid int) []int {
	groups := []int{sid}
	seen := map[int]bool{sid: true}
	dirs, _ := os.ReadDir("/proc")
	for _, d := range dirs {
		if _, err := strconv.Atoi(d.Name()); err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp session ...; comm may hold spaces and ")".
		s := string(b)
		i := strings.LastIndexByte(s, ')')
		if i < 0 {
			continue
		}
		f := strings.Fields(s[i+1:])
		if len(f) < 4 {
			continue
		}
		pgrp, err1 := strconv.Atoi(f[2])
		session, err2 := strconv.Atoi(f[3])
		if err1 != nil || err2 != nil || session != sid || seen[pgrp] {
			continue
		}
		seen[pgrp] = true
		groups = append(groups, pgrp)
	}
	return groups
}

// Kill ends the program's process group with SIGKILL.
func (p *Pane) Kill() {
	if !p.Exited() {
		_ = syscall.Kill(-p.Pid(), syscall.SIGKILL)
	}
}

// Bottom returns the last n rows of the screen as text, blank rows
// included, top first: what an agent shows at the bottom (its input box,
// a question), for state detection.
func (p *Pane) Bottom(n int) []string {
	scr := p.Screen(0)
	from := max(scr.Rows-n, 0)
	out := make([]string, 0, scr.Rows-from)
	for y := from; y < scr.Rows; y++ {
		var b strings.Builder
		for _, c := range scr.Row(y) {
			switch {
			case c.Cont:
			case c.Text == "":
				b.WriteByte(' ')
			default:
				b.WriteString(c.Text)
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return out
}

// Lines returns every line as plain and as styled text (see emu.VT.Lines).
func (p *Pane) Lines() (plain, styled []string, wrapped []bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if v, ok := p.term.(interface {
		Lines() ([]string, []string, []bool)
	}); ok {
		return v.Lines()
	}
	return nil, nil, nil
}
