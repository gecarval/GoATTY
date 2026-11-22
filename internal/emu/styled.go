package emu

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

// Lines returns every line, scrollback first, both as plain text and with
// its colours and attributes as SGR sequences (for scrollback snapshots that
// come back looking the same). Trailing blanks are trimmed; pictures are
// left out.
// wrapped[i] says line i soft-wraps into the next.
func (v *VT) Lines() (plain, styled []string, wrapped []bool) {
	hist := v.t.ScrollbackLen()
	cols, rows := v.Size()
	for n := 0; n < hist+rows; n++ {
		var line []uv.Cell
		var w bool
		if n < hist {
			line = v.t.ScrollbackLine(n)
			w, _ = v.t.ScrollbackSoftWrapped(n)
		} else {
			w, _ = v.t.RowSoftWrapped(n - hist)
			line = make([]uv.Cell, cols)
			for x := range cols {
				if c := v.t.CellAt(x, n-hist); c != nil {
					line[x] = *c
				}
			}
		}
		p, s := renderLine(line)
		plain, styled, wrapped = append(plain, p), append(styled, s), append(wrapped, w)
	}
	return plain, styled, wrapped
}

// renderLine renders cells as plain text and as styled text.
func renderLine(line []uv.Cell) (string, string) {
	// Drop trailing cells that show nothing and have no background.
	end := len(line)
	for end > 0 {
		c := &line[end-1]
		if (c.Content == "" || c.Content == " ") && c.Style.Bg == nil && c.Style.Attrs&uv.AttrReverse == 0 {
			end--
			continue
		}
		break
	}
	var p, s strings.Builder
	var cur uv.Style
	styled := false
	for i := 0; i < end; i++ {
		c := &line[i]
		text := c.Content
		if vt.IsSixelMarker(text) {
			text = " "
		}
		if text == "" {
			if c.Width == 0 && i > 0 {
				continue // the second half of a wide character
			}
			text = " "
		}
		if !c.Style.Equal(&cur) {
			s.WriteString("\x1b[0m")
			if !c.Style.IsZero() {
				s.WriteString(c.Style.String())
			}
			cur, styled = c.Style, !c.Style.IsZero()
		}
		p.WriteString(text)
		s.WriteString(text)
	}
	if styled {
		s.WriteString("\x1b[0m")
	}
	return p.String(), s.String()
}
