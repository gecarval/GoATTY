package window

import (
	"log"
	"time"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
)

// The window runs on one goroutine, its loop, which owns every field of
// win that isn't marked as shared. Other goroutines never touch that state:
// they post a task, and the loop runs it before drawing its next frame.

// post runs fn on the loop before its next frame. Any goroutine.
func (ww *Win) post(fn func(*Win)) {
	ww.tasksMu.Lock()
	ww.tasks = append(ww.tasks, fn)
	ww.tasksMu.Unlock()
	ww.gw().Invalidate()
}

// runTasks runs the posted tasks, in order. Loop only.
func (ww *Win) runTasks() {
	ww.tasksMu.Lock()
	tasks := ww.tasks
	ww.tasks = nil
	ww.tasksMu.Unlock()
	for _, fn := range tasks {
		fn(ww)
	}
}

// loop handles the Gio window's events until it closes.
func (ww *Win) loop() error {
	var ops op.Ops
	defer close(ww.stop)
	go ww.blinker(ww.stop)
	for {
		switch e := ww.gw().Event().(type) {
		case app.DestroyEvent:
			if ww.failed(e.Err) {
				continue // reopened on the same terminal
			}
			if e.Err != nil {
				log.Printf("window closed: %v", e.Err)
			}
			ww.term.Close()
			if ww.opt.OnClose != nil {
				ww.opt.OnClose()
			}
			return e.Err
		case app.FrameEvent:
			if t := ww.pending.Swap(nil); t != nil {
				ww.install(*t)
			}
			ww.runTasks()
			gtx := app.NewContext(&ops, e)
			ww.safeFrame(gtx, e.Size)
			if err := Present(e, gtx.Ops); err != nil && !ww.failed(err) {
				return err
			}
		}
	}
}

// install makes t the window's terminal. Loop only (or before the loop).
func (ww *Win) install(t Terminal) {
	if ww.term != nil {
		ww.term.SetNotify(nil)
	}
	ww.term = t
	ww.current.Store(&t)
	ww.cols, ww.rows = 0, 0 // the next frame sends the size
	ww.sel = Selection{}
	ww.pendPaste = ""
	t.SetNotify(ww.redraw.Kick)
	go ww.watch(t)
	ww.gw().Invalidate()
}

// watch waits for t to end; then OnEnded may give the next terminal, or the
// window closes (task 1.8).
func (ww *Win) watch(t Terminal) {
	select {
	case <-t.Done():
	case <-ww.stop:
		return
	}
	if cur := ww.current.Load(); cur == nil || *cur != t {
		return // switched away already
	}
	if ww.pending.Load() != nil {
		return // being replaced: the window shows the next one
	}
	if ww.opt.OnEnded != nil {
		if next := ww.opt.OnEnded(t); next != nil {
			ww.pending.Store(&next)
			ww.gw().Invalidate()
			return
		}
	}
	ww.closing.Store(true)
	ww.gw().Perform(system.ActionClose)
}

// blinker redraws for the cursor's blink while the window is open.
func (ww *Win) blinker(stop <-chan struct{}) {
	if !ww.cfg.Window.CursorBlink {
		return
	}
	t := time.NewTicker(blinkInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			ww.gw().Invalidate()
		}
	}
}

// blinkInterval is how long the cursor stays on, and off.
const blinkInterval = 530 * time.Millisecond
