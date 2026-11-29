// SPDX-License-Identifier: Unlicense OR MIT

//go:build (linux && !android) || freebsd || openbsd

package xkb

import (
	"testing"

	"gioui.org/io/key"
)

// TestConvertKeysymEditingKeys covers the editing keys above the arrows.
// Insert used to be dropped, so vim never saw it (GoaTTY addition).
func TestConvertKeysymEditingKeys(t *testing.T) {
	// Test files cannot use cgo, so the keysyms (from xkbcommon-keysyms.h)
	// are passed as untyped constants, which convert to C.xkb_keysym_t.
	cases := []struct {
		name string
		conv func() (key.Name, bool)
		want key.Name
	}{
		{"Insert", func() (key.Name, bool) { return convertKeysym(0xff63) }, key.NameInsert},
		{"KP_Insert", func() (key.Name, bool) { return convertKeysym(0xff9e) }, key.NameInsert},
		{"Delete", func() (key.Name, bool) { return convertKeysym(0xffff) }, key.NameDeleteForward},
		{"KP_Delete", func() (key.Name, bool) { return convertKeysym(0xff9f) }, key.NameDeleteForward},
		{"Home", func() (key.Name, bool) { return convertKeysym(0xff50) }, key.NameHome},
		{"End", func() (key.Name, bool) { return convertKeysym(0xff57) }, key.NameEnd},
		{"Page_Up", func() (key.Name, bool) { return convertKeysym(0xff55) }, key.NamePageUp},
		{"Page_Down", func() (key.Name, bool) { return convertKeysym(0xff56) }, key.NamePageDown},
	}
	for _, c := range cases {
		if got, ok := c.conv(); !ok || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
}
