package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync/atomic"

	"gioui.org/app"

	"github.com/gecarval/GoaTTY/internal/client"
	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/pane"
	"github.com/gecarval/GoaTTY/internal/protocol"
	"github.com/gecarval/GoaTTY/internal/ui"
	"github.com/gecarval/GoaTTY/internal/window"
)

// openWindow is what `goatty`, `goatty new` and `goatty attach` run: a
// window process with its controller (controller.go).

// mode is what a window opens on.
type mode struct {
	auto    bool   // --auto: last touched unattached session, else a new one
	askName bool   // ask for a new session's name
	create  bool   // goatty new
	name    string // the new session's name
	attach  string // goatty attach <name>
	sub     string // --sub
}

// openWindow runs the window side of GoaTTY: connect, choose a session,
// show it. It returns when the window closes.
func openWindow(cfg *config.Config, m mode) error {
	conn, err := client.Connect("window")
	if err != nil {
		return err
	}
	ctl := &controller{cfg: cfg, conn: conn}
	// Fail on the command line, before a window opens, when the session
	// doesn't exist.
	if m.attach != "" {
		var l protocol.Sessions
		if err := conn.Call(protocol.TypeListSessions, nil, &l); err != nil {
			return err
		}
		if find(l.Sessions, m.attach) == nil && find(l.Sessions, m.sub) == nil {
			return fmt.Errorf("no session %q (goatty ls lists them)", m.attach)
		}
	}
	first, err := ctl.start(m)
	if err != nil {
		return err
	}
	return runWindow(func() error {
		ctl.win = window.New(window.Options{
			Config:    cfg,
			Title:     "goatty",
			TitleFunc: ctl.title,
			Status:    ctl.status,
			OnAction:  ctl.onAction,
			OnEnded:   ctl.onEnded,
			Tabs:      ctl.tabs,
			OnTab:     ctl.showTab,
		})
		if cfg.Specialists.Show == "tabs" {
			go ctl.watchTabs()
		}
		return ctl.win.Run(first)
	})
}

// runWindow runs fn on a goroutine and the Gio main loop here.
// A window logs to $XDG_STATE_HOME/goatty/window.log: why it closed, GPU
// errors it survived, and a crash's stack trace (a window started by
// Hyprland has nowhere else to say it).
func runWindow(fn func() error) error {
	logWindow()
	errc := make(chan error, 1)
	go func() {
		err := fn()
		errc <- err
		if err != nil {
			fmt.Fprintln(os.Stderr, "goatty:", err)
			log.Printf("closed with an error: %v", err)
			os.Exit(1)
		}
		os.Exit(0)
	}()
	app.Main()
	return <-errc
}

// openPage shows the under-construction page in a window, in-process.
func openPage(cfg *config.Config) error {
	return runWindow(func() error {
		var local atomic.Pointer[window.Local]
		prog := pane.NewProgram(ui.NewSimplePage("This app is under construction"), 80, 24, func() {
			if l := local.Load(); l != nil {
				l.Changed()
			}
		})
		local.Store(window.NewLocal(prog))
		return window.Run(local.Load(), window.Options{Config: cfg, Title: "goatty"})
	})
}

// logWindow sends this window's log and crash output to window.log.
func logWindow() {
	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "window.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	log.SetOutput(f)
	log.SetPrefix(fmt.Sprintf("goatty window %d: ", os.Getpid()))
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}
