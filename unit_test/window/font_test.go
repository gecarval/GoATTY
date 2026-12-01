package window_test

import (
	"os"
	"path/filepath"
	"testing"

	"gioui.org/font"
	"gioui.org/text"
	"github.com/gecarval/GoATTY/internal/window"
	"golang.org/x/image/math/fixed"
)

// The configured font has to reach Gio under every name fontconfig knows it
// by: Nerd Fonts v3 are listed by fontconfig as "JetBrainsMono Nerd Font
// Mono" but indexed by Gio's scanner as "JetBrainsMono NFM". Asking for the
// first name only drew a proportional fallback, spaced out across the cells.

func TestFamilyNames(t *testing.T) {
	tests := []struct{ in, want string }{
		{"JetBrainsMono Nerd Font Mono,JetBrainsMono NFM", "JetBrainsMono Nerd Font Mono, JetBrainsMono NFM"},
		{"FiraCode Nerd Font Mono", "FiraCode Nerd Font Mono"},
		{"FiraCode Nerd Font Mono\n", "FiraCode Nerd Font Mono"},
		{"A,a,B", "A, B"},             // duplicates, any case, once
		{" A , ,B ", "A, B"},          // blanks and spaces
		{`Odd\, Name,Plain`, "Plain"}, // a name with a comma can't go in a typeface list
		{"", ""},
	}
	for _, tt := range tests {
		if got := window.FamilyNames(tt.in); got != tt.want {
			t.Errorf("familyNames(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// resolveFamily passes on every name fc-match gives, and falls back to Go
// Mono when fontconfig isn't there or says nothing.
func TestResolveFamily(t *testing.T) {
	tests := []struct {
		name, fcMatch, want string
	}{
		{"all names", `printf 'JetBrainsMono Nerd Font Mono,JetBrainsMono NFM'`, "JetBrainsMono Nerd Font Mono, JetBrainsMono NFM"},
		{"no answer", `exit 0`, "Go Mono"},
		{"fails", `exit 1`, "Go Mono"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "fc-match"), []byte("#!/bin/sh\n"+tt.fcMatch+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
			if got := window.ResolveFamily("JetBrainsMono Nerd Font Mono"); got != tt.want {
				t.Fatalf("resolveFamily = %q, want %q", got, tt.want)
			}
		})
	}
	t.Run("no fontconfig", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got := window.ResolveFamily("monospace"); got != "Go Mono" {
			t.Fatalf("resolveFamily = %q, want Go Mono", got)
		}
	})
}

// On a machine with a Nerd Font v3 installed, the real lookup must give a
// monospace face: "i" as wide as "W". It skips where no such font exists.
func TestInstalledNerdFontIsMonospace(t *testing.T) {
	for _, family := range []string{"JetBrainsMono Nerd Font Mono", "FiraCode Nerd Font Mono"} {
		t.Run(family, func(t *testing.T) {
			names := window.ResolveFamily(family)
			if names == "Go Mono" || !containsName(names, family) {
				t.Skipf("%s isn't installed (fontconfig gives %q)", family, names)
			}
			sh := window.NewShaper()
			f := font.Font{Typeface: font.Typeface(names)}
			if w, i := advance(sh, f, "W"), advance(sh, f, "i"); w != i || w == 0 {
				t.Fatalf("%s (%q): W is %v wide, i is %v: not the monospace font", family, names, w, i)
			}
		})
	}
}

func containsName(list, name string) bool {
	return len(list) >= len(name) && list[:len(name)] == name
}

// advance shapes s at 20 px and returns its width.
func advance(sh *text.Shaper, f font.Font, s string) fixed.Int26_6 {
	sh.LayoutString(text.Parameters{Font: f, PxPerEm: fixed.I(20), MaxLines: 1, MaxWidth: 1 << 20}, s)
	var w fixed.Int26_6
	for {
		g, ok := sh.NextGlyph()
		if !ok {
			return w
		}
		w += g.Advance
	}
}
