// Package grid is GoaTTY's own model of a terminal screen: cells, the cursor
// and the modes a window needs to draw it and send input to it. It has no
// emulator in it, so the same values travel from the server to a window
// (task 2.3) and a window never depends on the emulator library.
//
// A Screen is one picture of the viewport; a Frame is what changed between
// two Screens. The server makes Frames with Diff, the window applies them with
// Screen.Apply.
package grid

// Color is a cell colour: the default colour, a palette index or an RGB value.
// The kind lives in the top byte so a Color is one comparable word.
type Color uint32

// Colour kinds, in the top byte of a Color.
const (
	kindDefault = 0
	kindIndexed = 1
	kindRGB     = 2
)

// Default is the terminal's default foreground or background colour.
const Default Color = 0

// Indexed returns palette colour i (0-15 the ANSI colours, 16-255 the cube and
// greys).
func Indexed(i uint8) Color { return Color(kindIndexed<<24 | uint32(i)) }

// RGB returns a 24-bit colour.
func RGB(r, g, b uint8) Color {
	return Color(kindRGB<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b))
}

// IsDefault reports whether c is the default colour.
func (c Color) IsDefault() bool { return c>>24 == kindDefault }

// Index returns the palette index and true when c is a palette colour.
func (c Color) Index() (uint8, bool) { return uint8(c), c>>24 == kindIndexed }

// RGB returns the red, green and blue parts and true when c is an RGB colour.
func (c Color) RGB() (r, g, b uint8, ok bool) {
	return uint8(c >> 16), uint8(c >> 8), uint8(c), c>>24 == kindRGB
}

// Attr is a set of text attributes.
type Attr uint16

// Text attributes.
const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Blink
	Reverse
	Conceal
	Strike
	Underline       // single underline
	DoubleUnderline // the underline styles below replace Underline
	CurlyUnderline
	DottedUnderline
	DashedUnderline
)

// AnyUnderline is every underline style.
const AnyUnderline = Underline | DoubleUnderline | CurlyUnderline | DottedUnderline | DashedUnderline

// Cell is one column of the screen. A wide character (an emoji, CJK) takes
// its own cell with Wide set and the next cell with Cont set.
type Cell struct {
	Text string `json:"t,omitempty"` // one grapheme; "" is a blank
	FG   Color  `json:"f,omitempty"`
	BG   Color  `json:"b,omitempty"`
	UL   Color  `json:"u,omitempty"` // underline colour; Default = the text colour
	Attr Attr   `json:"a,omitempty"`
	Wide bool   `json:"w,omitempty"` // the first half of a two-column character
	Cont bool   `json:"c,omitempty"` // the second half: draw nothing
	// Img is set on cells an image covers: the image's id and which of its
	// cells this is (row IR, column IC from its top-left).
	Img uint32 `json:"i,omitempty"`
	IR  uint16 `json:"ir,omitempty"`
	IC  uint16 `json:"ic,omitempty"`
}

// Blank reports whether the cell shows nothing and has no background.
func (c Cell) Blank() bool {
	return (c.Text == "" || c.Text == " ") && c.BG.IsDefault() && c.Attr&(Reverse|AnyUnderline|Strike) == 0
}

// CursorShape is how the cursor is drawn.
type CursorShape uint8

// Cursor shapes.
const (
	CursorBlock CursorShape = iota
	CursorUnderline
	CursorBar
)

// Cursor is where the cursor is and how it looks.
type Cursor struct {
	X       int         `json:"x"`
	Y       int         `json:"y"`
	Visible bool        `json:"v,omitempty"`
	Shape   CursorShape `json:"s,omitempty"`
	Blink   bool        `json:"k,omitempty"`
}

// Modes are the terminal modes a window acts on.
type Modes struct {
	Mouse          bool `json:"mouse,omitempty"`     // the program reports the mouse itself
	AltScreen      bool `json:"alt,omitempty"`       // a full-screen program runs
	BracketedPaste bool `json:"bracketed,omitempty"` // the program wants bracketed paste
}
