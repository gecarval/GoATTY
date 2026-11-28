// Command stallprobe opens a Gio window that redraws all the time and
// reports how long its event loop ever went without returning. The opt-in
// test TestHiddenWindowKeepsResponding hides and resizes it on Hyprland.
//
// It prints "ready" once the window drew its first frame, and, when stdin
// closes, "worst <milliseconds>" before exiting.
package main

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"sync/atomic"
	"time"

	"gioui.org/app"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
)

func main() {
	app.ID = "goatty-stallprobe"
	w := new(app.Window)
	w.Option(app.Title("goatty stall probe"))
	var beat, worst atomic.Int64
	var ready atomic.Bool
	beat.Store(time.Now().UnixNano())
	go func() { // keep asking for frames, like terminal output does
		for range time.Tick(50 * time.Millisecond) {
			w.Invalidate()
		}
	}()
	go func() { // watch the loop's heartbeat
		for range time.Tick(20 * time.Millisecond) {
			if !ready.Load() {
				continue
			}
			gap := time.Now().UnixNano() - beat.Load()
			if gap > worst.Load() {
				worst.Store(gap)
			}
		}
	}()
	go func() {
		_, _ = io.Copy(io.Discard, os.Stdin)
		fmt.Printf("worst %d\n", worst.Load()/int64(time.Millisecond))
		os.Exit(0)
	}()
	go func() {
		var ops op.Ops
		n := 0
		for {
			e := w.Event()
			beat.Store(time.Now().UnixNano())
			switch e := e.(type) {
			case app.DestroyEvent:
				fmt.Fprintln(os.Stderr, "closed:", e.Err)
				os.Exit(1)
			case app.FrameEvent:
				n++
				ops.Reset()
				paint.FillShape(&ops, color.NRGBA{R: uint8(n), B: 80, A: 255}, clip.Rect{Max: e.Size}.Op())
				e.Frame(&ops)
				beat.Store(time.Now().UnixNano())
				if !ready.Swap(true) {
					fmt.Println("ready")
				}
			}
		}
	}()
	app.Main()
}
