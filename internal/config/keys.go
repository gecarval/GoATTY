package config

import (
	"fmt"
	"strings"
)

// Mods is a set of modifiers in a shortcut.
type Mods uint8

// Modifiers.
const (
	Ctrl Mods = 1 << iota
	Shift
	Alt
	Super
)

// Binding is one shortcut: modifiers and a key name. A zero Binding (Key "")
// is a shortcut turned off.
type Binding struct {
	Mods Mods
	Key  string // normalised: "c", "up", "page_up", "equal", "f1", "]"...
}

// Off reports whether the shortcut is turned off.
func (b Binding) Off() bool { return b.Key == "" }

// ParseMods reads "ctrl+shift" style modifier lists.
func ParseMods(s string) (Mods, error) {
	var m Mods
	for _, part := range strings.Split(strings.ToLower(strings.TrimSpace(s)), "+") {
		switch part {
		case "ctrl", "control":
			m |= Ctrl
		case "shift":
			m |= Shift
		case "alt", "opt", "option":
			m |= Alt
		case "super", "cmd", "logo", "meta":
			m |= Super
		default:
			return 0, fmt.Errorf("%q is not a modifier (ctrl, shift, alt, super)", part)
		}
	}
	return m, nil
}

// keyAliases maps the names people write to one name per key.
var keyAliases = map[string]string{
	"=": "equal", "plus": "equal", "+": "equal",
	"-": "minus", "_": "minus",
	"pageup": "page_up", "pgup": "page_up", "prior": "page_up",
	"pagedown": "page_down", "pgdn": "page_down", "next": "page_down",
	"return": "enter", "esc": "escape", "del": "delete", "ins": "insert",
	"bs": "backspace", "{": "[", "}": "]", " ": "space",
}

// NormalizeKey returns the one name for a key.
func NormalizeKey(k string) string {
	k = strings.ToLower(k)
	if a, ok := keyAliases[k]; ok {
		return a
	}
	return k
}

// Binding parses a shortcut such as "goatty_mod+c" or "ctrl+alt+p", with
// goatty_mod replaced by [keys] goatty_mod. "" is a shortcut turned off.
func (c *Config) Binding(s string) (Binding, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Binding{}, nil
	}
	// The key is after the last "+", unless the key itself is "+".
	var keyName, modPart string
	if strings.HasSuffix(s, "++") || s == "+" {
		keyName, modPart = "+", strings.TrimSuffix(strings.TrimSuffix(s, "+"), "+")
	} else if i := strings.LastIndex(s, "+"); i >= 0 {
		keyName, modPart = s[i+1:], s[:i]
	} else {
		keyName = s
	}
	if keyName == "" {
		return Binding{}, fmt.Errorf("%q has no key", s)
	}
	var b Binding
	b.Key = NormalizeKey(keyName)
	if modPart == "" {
		return b, nil
	}
	for _, part := range strings.Split(modPart, "+") {
		if strings.EqualFold(part, "goatty_mod") {
			m, err := ParseMods(c.Keys["goatty_mod"])
			if err != nil {
				return Binding{}, err
			}
			b.Mods |= m
			continue
		}
		m, err := ParseMods(part)
		if err != nil {
			return Binding{}, fmt.Errorf("%q: %w", s, err)
		}
		b.Mods |= m
	}
	return b, nil
}

// Bindings returns every shortcut by action name, including copy and paste
// from [clipboard]. Call it on a validated config.
func (c *Config) Bindings() map[string]Binding {
	out := make(map[string]Binding, len(c.Keys)+2)
	for name, v := range c.Keys {
		if name == "goatty_mod" {
			continue
		}
		b, _ := c.Binding(v)
		out[name] = b
	}
	out["copy"], _ = c.Binding(c.Clipboard.CopyKey)
	out["paste"], _ = c.Binding(c.Clipboard.PasteKey)
	return out
}
