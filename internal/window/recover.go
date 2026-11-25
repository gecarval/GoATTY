package window

import (
	"fmt"
	"image"
	"log"
	"runtime/debug"
	"time"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
)

// A window must never take its session down, and must not vanish. Two
// things can go wrong while drawing:
//
//   - GoaTTY's own drawing code panics on an odd screen: safeFrame drops
//     that frame and draws again;
//   - Gio panics in its GPU code, or the window is destroyed with an error,
//     when the GPU device is lost (Vulkan's VK_ERROR_DEVICE_LOST, seen while
//     a tiling compositor resizes windows very fast): failed opens a new
//     window on the same terminal, which gets a new device.

// safeFrame draws a frame; a panic while drawing costs that frame, not the
// window.
func (ww *win) safeFrame(gtx layout.Context, size image.Point) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("window: frame panicked: %v\n%s", r, debug.Stack())
			gtx.Ops.Reset()
			ww.redraw.Kick()
		}
	}()
	ww.frame(gtx.Ops, contextLike{gtx}, size)
}

// present hands a frame to Gio, turning a panic in its GPU code into an
// error.
func present(e app.FrameEvent, ops *op.Ops) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("drawing failed: %v", r)
		}
	}()
	e.Frame(ops)
	return nil
}

// failed handles a broken Gio window: it reports whether the window was
// reopened on the same terminal. A window GoaTTY closed itself, or one that
// broke too often this minute, is left to close.
func (ww *win) failed(err error) bool {
	if err == nil || ww.closing.Load() {
		return false
	}
	if !ww.reopens.allow(time.Now()) {
		log.Printf("window: %v; too many failures in a minute, closing", err)
		return false
	}
	log.Printf("window: %v; reopening on the same session", err)
	old := ww.gw()
	ww.reopen()
	retire(old)
	return true
}

// reopen replaces the Gio window with a new one on the same terminal.
func (ww *win) reopen() {
	nw := newGioWindow(ww.title)
	ww.aw.Store(nw)
	ww.focusAsked = false
	ww.cols, ww.rows = 0, 0 // the new window sends its size
	nw.Invalidate()
}

// retire closes a broken window off the loop. Its events are drained on
// their own goroutine (an undrained Gio window blocks) and the close is
// asked for there too, so the loop never waits on it.
func retire(old *app.Window) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, ok := old.Event().(app.DestroyEvent); ok {
				return
			}
		}
	}()
	go func() {
		old.Perform(system.ActionClose)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Printf("window: the broken window didn't close")
		}
	}()
}

// reopenLimit allows a few reopens a minute, so a window that can't draw
// at all closes instead of reopening forever.
type reopenLimit struct{ times []time.Time }

// maxReopens is how many reopens a minute allows.
const maxReopens = 5

func (r *reopenLimit) allow(now time.Time) bool {
	kept := r.times[:0]
	for _, t := range r.times {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	r.times = kept
	if len(r.times) >= maxReopens {
		return false
	}
	r.times = append(r.times, now)
	return true
}
