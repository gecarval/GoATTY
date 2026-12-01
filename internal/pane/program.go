package pane

import (
	"bytes"
	"io"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/gecarval/GoaTTY/internal/emu"
	"github.com/gecarval/GoaTTY/internal/grid"
	"github.com/gecarval/GoaTTY/internal/input"
)

// Program runs one of GoATTY's own screens (a Bubble Tea model) in this
// process, with no PTY: its output goes into an emulator and keys reach it
// through a pipe, so a window draws it like any terminal (task 1.12).
type Program struct {
	mu   sync.Mutex
	term emu.Emulator
	in   *io.PipeWriter
	prog *tea.Program
	done chan struct{}

	final tea.Model
	err   error
}

// NewProgram starts model at cols×rows. onChange is called after its output
// reached the screen.
func NewProgram(model tea.Model, cols, rows int, onChange func()) *Program {
	cols, rows = max(cols, 1), max(rows, 1)
	inR, inW := io.Pipe()
	p := &Program{
		term: emu.New(cols, rows, 1000),
		in:   inW,
		done: make(chan struct{}),
	}
	out := writerFunc(func(b []byte) (int, error) {
		// A PTY turns \n into \r\n (ONLCR) and Bubble Tea counts on it.
		p.mu.Lock()
		_, err := p.term.Write(bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n")))
		p.mu.Unlock()
		if onChange != nil {
			onChange()
		}
		return len(b), err
	})
	p.prog = tea.NewProgram(model,
		tea.WithInput(inR),
		tea.WithOutput(out),
		tea.WithEnvironment([]string{"TERM=xterm-256color", "COLORTERM=truecolor"}),
		tea.WithColorProfile(colorprofile.TrueColor),
		tea.WithWindowSize(cols, rows),
		tea.WithoutSignalHandler(),
	)
	// The emulator answers the program's terminal queries through its input.
	go func() { _, _ = io.Copy(inW, p.term.Responses()) }()
	go func() {
		p.final, p.err = p.prog.Run()
		_ = inW.Close()
		_ = inR.Close()
		p.mu.Lock()
		_ = p.term.Close()
		p.mu.Unlock()
		close(p.done)
		if onChange != nil {
			onChange()
		}
	}()
	return p
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// Result returns the model the program ended with and its error, after Done.
func (p *Program) Result() (tea.Model, error) {
	<-p.done
	return p.final, p.err
}

// Send sends a message to the model.
func (p *Program) Send(msg tea.Msg) { p.prog.Send(msg) }

func (p *Program) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

func (p *Program) write(b []byte) error {
	if p.exited() {
		return ErrExited
	}
	_, err := p.in.Write(b)
	return err
}

// Key sends a key press.
func (p *Program) Key(k input.Key) error {
	p.mu.Lock()
	s := p.term.EncodeKey(k)
	p.mu.Unlock()
	if s == "" {
		return nil
	}
	return p.write([]byte(s))
}

// Paste sends pasted text.
func (p *Program) Paste(text string) error {
	p.mu.Lock()
	b := p.term.Paste(text)
	p.mu.Unlock()
	return p.write(b)
}

// Mouse sends a mouse event when the program reports the mouse.
func (p *Program) Mouse(m input.Mouse) (bool, error) {
	p.mu.Lock()
	s := p.term.EncodeMouse(m)
	p.mu.Unlock()
	if s == "" {
		return false, nil
	}
	return true, p.write([]byte(s))
}

// Resize resizes the screen and tells the model.
func (p *Program) Resize(cols, rows int) error {
	cols, rows = max(cols, 1), max(rows, 1)
	p.mu.Lock()
	c, r := p.term.Size()
	if c != cols || r != rows {
		p.term.Resize(cols, rows)
	}
	p.mu.Unlock()
	if (c != cols || r != rows) && !p.exited() {
		p.prog.Send(tea.WindowSizeMsg{Width: cols, Height: rows})
	}
	return nil
}

// SetCellSize tells the emulator a cell's size in pixels.
func (p *Program) SetCellSize(w, h int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.term.SetCellSize(w, h)
	return nil
}

// Picture returns an image by id.
func (p *Program) Picture(id uint32) *emu.Picture {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Picture(id)
}

// Screen returns the viewport.
func (p *Program) Screen(scroll int) *grid.Screen {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Screen(scroll)
}

// HistoryLen is the number of scrollback lines.
func (p *Program) HistoryLen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.HistoryLen()
}

// Text returns the text between two positions.
func (p *Program) Text(a, b input.Pos) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Text(a, b)
}

// String returns the screen as plain text.
func (p *Program) String() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.String()
}

// Done is closed when the program ended.
func (p *Program) Done() <-chan struct{} { return p.done }

// Close stops the program.
func (p *Program) Close() {
	if !p.exited() {
		p.prog.Kill()
	}
}
