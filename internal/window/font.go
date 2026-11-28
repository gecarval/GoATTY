package window

import (
	"math"
	"os/exec"
	"strings"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/text"
	"golang.org/x/image/math/fixed"
)

// resolveFamily turns a fontconfig pattern ("monospace", "JetBrains Mono")
// into the family name fontconfig picks, so Gio's font scanner finds the same
// font the rest of the desktop uses. It falls back to Go Mono.
func resolveFamily(pattern string) string {
	if pattern == "" {
		pattern = "monospace"
	}
	out, err := exec.Command("fc-match", "-f", "%{family}", pattern).Output()
	if err != nil {
		return "Go Mono"
	}
	if names := familyNames(string(out)); names != "" {
		return names
	}
	return "Go Mono"
}

// familyNames turns fontconfig's family list ("JetBrainsMono Nerd Font
// Mono,JetBrainsMono NFM") into a Gio typeface list with every name.
//
// All of them are needed: fontconfig and Gio's font scanner (go-text) can
// know one font by different names. Nerd Fonts v3, for one, carry two
// typographic family records, "JetBrainsMono Nerd Font Mono" (en-US) and
// "JetBrainsMono NFM" (en-GB); fontconfig lists the first name, go-text
// indexes the second. Asking Gio for the first name only made it fall back
// to a proportional font, drawn spaced out in cells measured for another.
func familyNames(list string) string {
	var names []string
	seen := map[string]bool{}
	// fontconfig escapes a comma inside a name as "\,".
	list = strings.ReplaceAll(strings.TrimSpace(list), `\,`, "\x00")
	for _, n := range strings.Split(list, ",") {
		n = strings.TrimSpace(strings.ReplaceAll(n, "\x00", ","))
		if n == "" || seen[strings.ToLower(n)] || strings.Contains(n, ",") {
			continue // a Gio typeface list can't hold a name with a comma
		}
		seen[strings.ToLower(n)] = true
		names = append(names, n)
	}
	return strings.Join(names, ", ")
}

// newShaper returns a shaper with the system fonts (for the chosen family
// and fallbacks such as emoji and CJK) and Go Mono as the last resort.
func newShaper() *text.Shaper {
	return text.NewShaper(text.WithCollection(gofont.Collection()))
}

// metrics is the size of one cell, in pixels, for a font at a size.
type metrics struct {
	pxPerEm  fixed.Int26_6
	cellW    int // advance of one column
	cellH    int // line height
	baseline int // from the top of a cell to the baseline
}

// faces are the four styles of the terminal font.
type faces struct {
	regular, bold, italic, boldItalic font.Font
}

// fallbackFonts are tried for characters the terminal font lacks (⏵ and
// other symbols), before Gio's own search, which misses some of them.
const fallbackFonts = "Noto Sans Symbols 2, Noto Sans Symbols, Noto Sans CJK JP, DejaVu Sans Mono, Adwaita Mono"

// emoji is the colour emoji font tried after the terminal font.
func newFaces(family, emoji string) faces {
	list := family
	if emoji != "" {
		list += ", " + emoji
	}
	f := font.Font{Typeface: font.Typeface(list + ", " + fallbackFonts + ", Go Mono")}
	b, i, bi := f, f, f
	b.Weight = font.Bold
	i.Style = font.Italic
	bi.Weight, bi.Style = font.Bold, font.Italic
	return faces{regular: f, bold: b, italic: i, boldItalic: bi}
}

func (f faces) pick(bold, italic bool) font.Font {
	switch {
	case bold && italic:
		return f.boldItalic
	case bold:
		return f.bold
	case italic:
		return f.italic
	}
	return f.regular
}

// measure shapes "M" to find the cell size.
func measure(sh *text.Shaper, f font.Font, pxPerEm float32) metrics {
	m := metrics{pxPerEm: fixed.Int26_6(math.Round(float64(pxPerEm) * 64))}
	sh.LayoutString(text.Parameters{Font: f, PxPerEm: m.pxPerEm, MaxWidth: 1 << 20, MaxLines: 1}, "M")
	g, ok := sh.NextGlyph()
	for _, more := sh.NextGlyph(); more; _, more = sh.NextGlyph() {
	}
	if !ok {
		w := int(math.Ceil(float64(pxPerEm) * 0.6))
		return metrics{pxPerEm: m.pxPerEm, cellW: w, cellH: int(pxPerEm * 1.25), baseline: int(pxPerEm)}
	}
	m.cellW = max(g.Advance.Ceil(), 1)
	m.baseline = g.Ascent.Ceil()
	m.cellH = max(m.baseline+g.Descent.Ceil(), 1)
	return m
}
