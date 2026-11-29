package window

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"gioui.org/io/key"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/input"
)

// specialKeys maps Gio's names of non-printing keys to key codes.
var specialKeys = map[key.Name]rune{
	key.NameLeftArrow: uv.KeyLeft, key.NameRightArrow: uv.KeyRight,
	key.NameUpArrow: uv.KeyUp, key.NameDownArrow: uv.KeyDown,
	key.NameReturn: uv.KeyEnter, key.NameEnter: uv.KeyKpEnter,
	key.NameEscape: uv.KeyEscape, key.NameHome: uv.KeyHome, key.NameEnd: uv.KeyEnd,
	key.NameDeleteBackward: uv.KeyBackspace, key.NameDeleteForward: uv.KeyDelete,
	key.NamePageUp: uv.KeyPgUp, key.NamePageDown: uv.KeyPgDown, key.NameInsert: uv.KeyInsert,
	key.NameTab: uv.KeyTab, key.NameSpace: uv.KeySpace,
	key.NameF1: uv.KeyF1, key.NameF2: uv.KeyF2, key.NameF3: uv.KeyF3, key.NameF4: uv.KeyF4,
	key.NameF5: uv.KeyF5, key.NameF6: uv.KeyF6, key.NameF7: uv.KeyF7, key.NameF8: uv.KeyF8,
	key.NameF9: uv.KeyF9, key.NameF10: uv.KeyF10, key.NameF11: uv.KeyF11, key.NameF12: uv.KeyF12,
}

// shortcutNames maps Gio's names of non-printing keys to config key names.
var shortcutNames = map[key.Name]string{
	key.NameLeftArrow: "left", key.NameRightArrow: "right",
	key.NameUpArrow: "up", key.NameDownArrow: "down",
	key.NameReturn: "enter", key.NameEnter: "enter", key.NameEscape: "escape",
	key.NameHome: "home", key.NameEnd: "end",
	key.NameDeleteBackward: "backspace", key.NameDeleteForward: "delete",
	key.NamePageUp: "page_up", key.NamePageDown: "page_down", key.NameInsert: "insert",
	key.NameTab: "tab", key.NameSpace: "space",
}

// Arrow key codes, for the mouse wheel in full-screen programs.
const (
	keyUp   = uv.KeyUp
	keyDown = uv.KeyDown
)

// unshifted maps the symbols Shift makes on a US layout back to their key, so
// Ctrl+Shift+= matches "equal" although the key arrives as "+".
var unshifted = map[rune]rune{
	'!': '1', '@': '2', '#': '3', '$': '4', '%': '5', '^': '6', '&': '7', '*': '8',
	'(': '9', ')': '0', '_': '-', '+': '=', '{': '[', '}': ']', '|': '\\',
	':': ';', '"': '\'', '<': ',', '>': '.', '?': '/', '~': '`',
}

// isModifierKey reports whether the key is a modifier pressed on its own.
func isModifierKey(n key.Name) bool {
	switch n {
	case key.NameCtrl, key.NameShift, key.NameAlt, key.NameSuper, key.NameCommand:
		return true
	}
	return false
}

// printable returns the rune of a key that types a character, and true.
func printable(n key.Name) (rune, bool) {
	r, size := utf8.DecodeRuneInString(string(n))
	if size == len(n) && r != utf8.RuneError && unicode.IsPrint(r) {
		return r, true
	}
	return 0, false
}

// configMods converts Gio modifiers to config modifiers.
func configMods(m key.Modifiers) config.Mods {
	var c config.Mods
	if m.Contain(key.ModCtrl) {
		c |= config.Ctrl
	}
	if m.Contain(key.ModShift) {
		c |= config.Shift
	}
	if m.Contain(key.ModAlt) {
		c |= config.Alt
	}
	if m.Contain(key.ModSuper) || m.Contain(key.ModCommand) {
		c |= config.Super
	}
	return c
}

// shortcutOf returns the config binding a key press would match.
func shortcutOf(e key.Event) config.Binding {
	b := config.Binding{Mods: configMods(e.Modifiers)}
	if s, ok := shortcutNames[e.Name]; ok {
		b.Key = s
		return b
	}
	if r, ok := printable(e.Name); ok {
		if u, ok := unshifted[r]; ok {
			r = u
		}
		b.Key = config.NormalizeKey(strings.ToLower(string(r)))
		return b
	}
	b.Key = strings.ToLower(string(e.Name)) // F1..F12
	return b
}

// inputMods converts Gio modifiers to input modifiers.
func inputMods(m key.Modifiers) input.Mod {
	var mod input.Mod
	if m.Contain(key.ModCtrl) {
		mod |= input.ModCtrl
	}
	if m.Contain(key.ModShift) {
		mod |= input.ModShift
	}
	if m.Contain(key.ModAlt) {
		mod |= input.ModAlt
	}
	if m.Contain(key.ModSuper) {
		mod |= input.ModSuper
	}
	return mod
}

// keyFor converts a Gio key press to a key for the program. It returns false
// for presses the program gets as text instead (key.EditEvent): printable
// keys without Ctrl, Alt or Super.
func keyFor(e key.Event) (input.Key, bool) {
	if isModifierKey(e.Name) {
		return input.Key{}, false
	}
	mod := inputMods(e.Modifiers)
	if code, ok := specialKeys[e.Name]; ok {
		if code == uv.KeySpace && mod&^input.ModShift == 0 {
			return input.Key{}, false // typed as text
		}
		return input.Key{Code: code, Mod: mod}, true
	}
	r, ok := printable(e.Name)
	if !ok || mod&(input.ModCtrl|input.ModAlt) == 0 {
		return input.Key{}, false
	}
	k := input.Key{Code: unicode.ToLower(r), Mod: mod}
	if u, ok := unshifted[r]; ok {
		k.Code = u
	}
	if mod.Contains(input.ModShift) {
		k.ShiftedCode = r
	}
	return k, true
}

// textKeys turns typed text into key presses, one per character.
func textKeys(s string) []input.Key {
	keys := make([]input.Key, 0, len(s))
	for _, r := range s {
		keys = append(keys, input.Key{Code: r, Text: string(r)})
	}
	return keys
}
