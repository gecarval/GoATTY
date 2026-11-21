// Command goatty is GoaTTY: a terminal emulator for running and managing
// coding agents.
package main

import (
	"fmt"
	"os"
	"sync/atomic"

	"gioui.org/app"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/ui"
	"github.com/gecarval/GoaTTY/internal/window"
)

func main() {
	cfg, err := config.Load(config.Path())
	if err != nil {
		fmt.Fprintln(os.Stderr, "goatty:", err)
		os.Exit(2)
	}
	screen := len(os.Args) > 1 && os.Args[1] == "page"

	go func() {
		if err := run(cfg, screen); err != nil {
			fmt.Fprintln(os.Stderr, "goatty:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
}

// run opens one window on a new shell, or on the under-construction page.
func run(cfg *config.Config, page bool) error {
	var local atomic.Pointer[window.Local] // set once the source exists
	changed := func() {
		if l := local.Load(); l != nil {
			l.Changed()
		}
	}
	var src window.Source
	if page {
		src = pane.NewProgram(ui.NewSimplePage("This app is under construction"), 80, 24, changed)
	} else {
		var cmd []string
		if cfg.Shell != "" {
			cmd = []string{cfg.Shell}
		}
		p, err := pane.New(pane.Options{
			Command:    cmd,
			Cols:       80,
			Rows:       24,
			Scrollback: cfg.Window.ScrollbackLines,
			OnChange:   changed,
		})
		if err != nil {
			return err
		}
		src = p
	}
	local.Store(window.NewLocal(src))
	return window.Run(local.Load(), window.Options{
		Config: cfg,
		Title:  "goatty",
		TitleFunc: func(t string) string {
			if t == "" {
				return "goatty"
			}
			return "goatty: " + t
		},
	})
}
