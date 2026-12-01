package window

import (
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
)

// Input goes, in order of priority, to the overlay on top (overlay.go), to
// a paste waiting for confirmation, to GoATTY's shortcuts, and finally to
// the program in the terminal.

// handleEvents reads this frame's input.
func (ww *Win) handleEvents(gtx contextLike) {
	const allMods = key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper
	filters := []event.Filter{
		key.FocusFilter{Target: ww.tag},
		key.Filter{Focus: ww.tag, Optional: allMods},
		// Gio moves focus with Tab unless it is asked for by name.
		key.Filter{Focus: ww.tag, Name: key.NameTab, Optional: allMods},
		pointer.Filter{
			Target:  ww.tag,
			Kinds:   pointer.Press | pointer.Release | pointer.Drag | pointer.Move | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
		},
		transfer.TargetFilter{Target: ww.tag, Type: "application/text"},
	}
	for {
		ev, ok := gtx.event(filters...)
		if !ok {
			if a := ww.ctxAction; a != "" {
				ww.ctxAction = ""
				ww.runAction(gtx, a)
			}
			return
		}
		switch e := ev.(type) {
		case key.FocusEvent:
			ww.focused = e.Focus
		case key.Event:
			if e.State == key.Press {
				ww.lastInput = time.Now()
				ww.onKey(gtx, e)
			}
		case key.EditEvent:
			ww.onText(e.Text)
			// A terminal has no editable buffer: keep the input method's
			// idea of the text empty.
			gtx.execute(key.SnippetCmd{Tag: ww.tag})
			gtx.execute(key.SelectionCmd{Tag: ww.tag})
		case pointer.Event:
			ww.onPointerEvent(gtx, e)
		case transfer.DataEvent:
			if r := e.Open(); r != nil {
				data, _ := io.ReadAll(io.LimitReader(r, 16<<20))
				r.Close()
				ww.paste(string(data))
			}
		}
	}
}

// onKey routes a key press. Printable keys reach the program as text
// (onText); here they only matter to overlays and shortcuts.
func (ww *Win) onKey(gtx contextLike, e key.Event) {
	if o := ww.topOverlay(); o != nil {
		o.onKey(ww, e)
		return
	}
	if ww.pendPaste != "" {
		ww.confirmPaste(e)
		return
	}
	if a := ww.action(e); a != "" {
		ww.runAction(gtx, a)
		return
	}
	if k, ok := KeyFor(e); ok {
		ww.term.Key(k)
	}
}

// onText routes typed text: to the top overlay, else to the program.
func (ww *Win) onText(text string) {
	if o := ww.topOverlay(); o != nil {
		o.onText(ww, text)
		return
	}
	if ww.pendPaste != "" {
		return
	}
	for _, k := range textKeys(text) {
		ww.term.Key(k)
	}
}

// onPointerEvent routes the mouse: to the top overlay, to the tab bar, else
// to the terminal (mouse.go).
func (ww *Win) onPointerEvent(gtx contextLike, e pointer.Event) {
	if o := ww.topOverlay(); o != nil {
		o.onPointer(ww, e)
		return
	}
	if e.Kind == pointer.Press && int(e.Position.Y) < ww.top && len(ww.tabRects) > 0 {
		if i := ww.tabAt(e.Position); i >= 0 && ww.opt.OnTab != nil {
			go ww.opt.OnTab(i)
		}
		return
	}
	ww.onPointer(gtx, e)
}

// confirmPaste answers the question about a multi-line paste.
func (ww *Win) confirmPaste(e key.Event) {
	switch e.Name {
	case key.NameReturn, key.NameEnter:
		ww.term.Paste(ww.pendPaste)
		ww.pendPaste = ""
	case key.NameEscape:
		ww.pendPaste = ""
		ww.setStatus("paste cancelled")
	}
}

// action returns the shortcut a key press matches, or "".
func (ww *Win) action(e key.Event) string {
	b := ShortcutOf(e)
	for name, bb := range ww.bindings {
		if !bb.Off() && bb == b {
			return name
		}
	}
	return ""
}

// windowActions are the shortcuts the window carries out itself. Any other
// action goes to Options.OnAction.
var windowActions = map[string]func(ww *Win, gtx contextLike){
	"copy":             (*Win).copySelection,
	"paste":            func(ww *Win, gtx contextLike) { gtx.execute(clipboard.ReadCmd{Tag: ww.tag}) },
	"scroll_line_up":   func(ww *Win, _ contextLike) { ww.term.ScrollBy(1) },
	"scroll_line_down": func(ww *Win, _ contextLike) { ww.term.ScrollBy(-1) },
	"scroll_page_up":   func(ww *Win, _ contextLike) { ww.term.ScrollBy(ww.page()) },
	"scroll_page_down": func(ww *Win, _ contextLike) { ww.term.ScrollBy(-ww.page()) },
	"scroll_top":       func(ww *Win, _ contextLike) { ww.term.ScrollTo(1 << 30) },
	"scroll_bottom":    func(ww *Win, _ contextLike) { ww.term.ScrollTo(0) },
	"font_bigger":      func(ww *Win, _ contextLike) { ww.changeFont(1, false) },
	"font_smaller":     func(ww *Win, _ contextLike) { ww.changeFont(-1, false) },
	"font_reset":       func(ww *Win, _ contextLike) { ww.changeFont(0, true) },
}

// runAction carries out a shortcut.
func (ww *Win) runAction(gtx contextLike, a string) {
	if do, ok := windowActions[a]; ok {
		do(ww, gtx)
		return
	}
	if ww.opt.OnAction != nil && ww.opt.OnAction(a) {
		return
	}
	if a == "help" {
		ww.setStatus(helpLine)
		return
	}
	ww.setStatus(strings.ReplaceAll(a, "_", " ") + ": not available here")
}

// page is how many lines a page scroll moves.
func (ww *Win) page() int { return max(ww.rows-1, 1) }

// helpLine is the short help shown when no help menu is available.
const helpLine = "C-S-c copy · C-S-v paste · C-S-↑/↓ scroll · C-S-=/- font · C-S-s sessions"

// copySelection copies the selection to the configured targets.
func (ww *Win) copySelection(gtx contextLike) {
	r := ww.sel.RangeOn(ww.scr)
	if !r.OK {
		return
	}
	text := ww.term.Text(r.A, r.B)
	if text == "" {
		return
	}
	target := ww.cfg.Clipboard.Target
	if target == "clipboard" || target == "both" {
		gtx.execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(text))})
	}
	if target == "primary" || target == "both" {
		go func() { _ = writePrimary(text) }()
	}
	ww.setStatus("copied " + itoa(utf8.RuneCountInString(text)) + " chars")
}

// paste sends text, after confirmation when configured (task 1.11).
func (ww *Win) paste(text string) {
	if text == "" {
		return
	}
	if ww.cfg.Clipboard.ConfirmMultilinePaste && strings.ContainsAny(text, "\r\n") && !ww.scr.Modes.BracketedPaste {
		ww.pendPaste = text
		return
	}
	ww.term.Paste(text)
}
