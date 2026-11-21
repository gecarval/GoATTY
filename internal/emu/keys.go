package emu

import (
	"strconv"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"

	"github.com/gecarval/GoaTTY/internal/input"
)

// keyModes are the terminal modes that change how keys are encoded.
type keyModes struct {
	kittyFlags      int  // kitty keyboard protocol flags; 0 = off
	modifyOtherKeys int  // xterm modifyOtherKeys level; 0 = off
	appCursor       bool // DECCKM: arrows as ESC O A
}

// encodeKey returns the bytes a program receives for a key press: the kitty
// keyboard protocol or modifyOtherKeys when the program asked for them,
// otherwise xterm's legacy encoding. It returns "" for keys with no encoding.
func encodeKey(k input.Key, m keyModes) string {
	if s := vt.EncodePaneKey(vt.KeyPressEvent(k), m.kittyFlags, m.modifyOtherKeys); s != "" {
		return s
	}
	return legacyKey(k, m.appCursor)
}

// modParam is xterm's modifier parameter: 1 + shift(1) + alt(2) + ctrl(4) + meta(8).
func modParam(mod input.Mod) int {
	p := 1
	if mod.Contains(uv.ModShift) {
		p++
	}
	if mod.Contains(uv.ModAlt) {
		p += 2
	}
	if mod.Contains(uv.ModCtrl) {
		p += 4
	}
	if mod.Contains(uv.ModMeta) || mod.Contains(uv.ModSuper) {
		p += 8
	}
	return p
}

// tildeKeys are the keys sent as CSI <n> ~.
var tildeKeys = map[rune]int{
	uv.KeyInsert: 2, uv.KeyDelete: 3, uv.KeyPgUp: 5, uv.KeyPgDown: 6,
	uv.KeyF5: 15, uv.KeyF6: 17, uv.KeyF7: 18, uv.KeyF8: 19,
	uv.KeyF9: 20, uv.KeyF10: 21, uv.KeyF11: 23, uv.KeyF12: 24,
}

// letterKeys are the keys sent as SS3/CSI with a final letter.
var letterKeys = map[rune]byte{
	uv.KeyUp: 'A', uv.KeyDown: 'B', uv.KeyRight: 'C', uv.KeyLeft: 'D',
	uv.KeyHome: 'H', uv.KeyEnd: 'F', uv.KeyBegin: 'E',
	uv.KeyF1: 'P', uv.KeyF2: 'Q', uv.KeyF3: 'R', uv.KeyF4: 'S',
}

// legacyKey is xterm's default key encoding.
func legacyKey(k input.Key, appCursor bool) string {
	mod := k.Mod &^ (uv.ModCapsLock | uv.ModNumLock | uv.ModScrollLock)
	alt := mod.Contains(uv.ModAlt)
	ctrl := mod.Contains(uv.ModCtrl)
	shift := mod.Contains(uv.ModShift)
	withAlt := func(s string) string {
		if alt && s != "" {
			return "\x1b" + s
		}
		return s
	}

	if n, ok := tildeKeys[k.Code]; ok {
		if mod == 0 {
			return "\x1b[" + strconv.Itoa(n) + "~"
		}
		return "\x1b[" + strconv.Itoa(n) + ";" + strconv.Itoa(modParam(mod)) + "~"
	}
	if c, ok := letterKeys[k.Code]; ok {
		if mod != 0 {
			return "\x1b[1;" + strconv.Itoa(modParam(mod)) + string(c)
		}
		isFn := k.Code >= uv.KeyF1 && k.Code <= uv.KeyF4
		if isFn || appCursor {
			return "\x1bO" + string(c)
		}
		return "\x1b[" + string(c)
	}

	switch k.Code {
	case uv.KeyEnter, uv.KeyKpEnter:
		return withAlt("\r")
	case uv.KeyTab:
		if shift {
			return "\x1b[Z"
		}
		return withAlt("\t")
	case uv.KeyBackspace:
		if ctrl {
			return withAlt("\x08")
		}
		return withAlt("\x7f")
	case uv.KeyEscape:
		return withAlt("\x1b")
	case uv.KeySpace:
		if ctrl {
			return withAlt("\x00")
		}
		return withAlt(" ")
	}

	if ctrl {
		if c, ok := ctrlByte(k.Code); ok {
			return withAlt(string(rune(c)))
		}
	}
	if k.Text != "" {
		return withAlt(k.Text)
	}
	if k.Code > 0 && k.Code < uv.KeyExtended && (alt || ctrl) {
		s := string(k.Code)
		if shift && k.ShiftedCode != 0 {
			s = string(k.ShiftedCode)
		}
		return withAlt(s)
	}
	return ""
}

// ctrlByte is the control character Ctrl+<c> sends in xterm.
func ctrlByte(c rune) (byte, bool) {
	switch {
	case c >= 'a' && c <= 'z':
		return byte(c-'a') + 1, true
	case c >= 'A' && c <= 'Z':
		return byte(c-'A') + 1, true
	}
	switch c {
	case '@', '2', ' ':
		return 0x00, true
	case '[', '3':
		return 0x1b, true
	case '\\', '4':
		return 0x1c, true
	case ']', '5':
		return 0x1d, true
	case '^', '6', '~':
		return 0x1e, true
	case '_', '7', '/', '-':
		return 0x1f, true
	case '8', '?':
		return 0x7f, true
	}
	return 0, false
}
