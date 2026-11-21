// Command gio-spike is the task 1.1 spike: a Gio window that draws a grid of
// monospace cells and logs key presses and typed text. It stays in the tree
// to try the Vulkan and OpenGL builds until internal/window exists (task 1.4).
//
// Build it with `make vulkan` or `make opengl`; the window title says which
// renderer the binary was built with.
package main

import (
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"gioui.org/app"
	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget/material"
)

const cols, rows = 80, 24

func main() {
	// The Wayland app id; Hyprland matches it as class:goatty.
	app.ID = "goatty"
	go func() {
		w := new(app.Window)
		w.Option(
			app.Title("goatty: spike ("+renderer+")"),
			app.Size(unit.Dp(900), unit.Dp(500)),
		)
		if err := run(w); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}

// newGrid returns rows of dots with a title on the first row.
func newGrid() [][]rune {
	grid := make([][]rune, rows)
	for r := range grid {
		grid[r] = []rune(strings.Repeat(".", cols))
	}
	setRow(grid, 0, "GoaTTY spike ("+renderer+"): type here; ctrl+shift+c copies this row")
	return grid
}

// setRow writes s into row r, padded or cut to the grid width.
func setRow(grid [][]rune, r int, s string) {
	copy(grid[r], []rune(fmt.Sprintf("%-*.*s", cols, cols, s)))
}

func run(w *app.Window) error {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	grid := newGrid()
	tag := new(int) // the key-focus target
	var ops op.Ops
	var lastFrame time.Duration
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			return e.Err
		case app.FrameEvent:
			start := time.Now()
			gtx := app.NewContext(&ops, e)
			for {
				ev, ok := gtx.Event(
					key.Filter{Focus: tag, Optional: key.ModShift | key.ModCtrl},
					key.FocusFilter{Target: tag},
				)
				if !ok {
					break
				}
				switch ev := ev.(type) {
				case key.Event:
					if ev.State != key.Press {
						continue
					}
					log.Printf("key %q mods=%v", ev.Name, ev.Modifiers)
					if ev.Name == "C" && ev.Modifiers == key.ModCtrl|key.ModShift {
						gtx.Execute(clipboard.WriteCmd{
							Type: "application/text",
							Data: io.NopCloser(strings.NewReader(strings.TrimRight(string(grid[0]), "."))),
						})
					}
				case key.EditEvent:
					// Typed and input-method text arrives here, not as key.Event.
					log.Printf("text %q", ev.Text)
					setRow(grid, 1, "typed: "+ev.Text)
				}
			}

			paint.FillShape(gtx.Ops, th.Bg, clip.Rect{Max: gtx.Constraints.Max}.Op())
			area := clip.Rect(image.Rectangle{Max: gtx.Constraints.Max}).Push(gtx.Ops)
			event.Op(gtx.Ops, tag)
			gtx.Execute(key.FocusCmd{Tag: tag})
			area.Pop()

			setRow(grid, 2, fmt.Sprintf("last frame: %v", lastFrame))
			lines := make([]layout.FlexChild, rows)
			for r := range grid {
				row := string(grid[r])
				lines[r] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Body1(th, row)
					l.Font = font.Font{Typeface: "Go Mono"}
					l.MaxLines = 1
					return l.Layout(gtx)
				})
			}
			layout.Flex{Axis: layout.Vertical}.Layout(gtx, lines...)
			e.Frame(gtx.Ops)
			lastFrame = time.Since(start)
		}
	}
}
