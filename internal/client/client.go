// Package client is the window's side of the server: connecting (and
// starting the server when it isn't running, task 2.4) and Remote, a
// window.Terminal that shows a session living in the server.
package client

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gecarval/GoATTY/internal/config"
	"github.com/gecarval/GoATTY/internal/protocol"
)

// Connect dials the server, starting it in the background when the socket
// is missing.
func Connect(kind string) (*protocol.Client, error) {
	path := config.SocketPath()
	c, err := protocol.Dial(path, kind)
	if err == nil {
		return c, nil
	}
	if err := StartServer(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
		if c, err = protocol.Dial(path, kind); err == nil {
			return c, nil
		}
	}
	return nil, fmt.Errorf("started the goatty server but can't connect to %s: %w (see %s)", path, err, LogPath())
}

// Dial connects to a running server without starting one.
func Dial(kind string) (*protocol.Client, error) {
	c, err := protocol.Dial(config.SocketPath(), kind)
	if err != nil {
		return nil, fmt.Errorf("no goatty server running (%w)", err)
	}
	return c, nil
}

// LogPath is the background server's log file.
func LogPath() string { return filepath.Join(config.StateDir(), "server.log") }

// Executable returns the goatty binary that StartServer runs; tests replace
// it.
var Executable = os.Executable

// StartServer runs `goatty server` in its own session, so closing the
// window that started it never sends it SIGHUP, with its output in the log.
func StartServer() error {
	exe, err := Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(config.StateDir(), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(exe, "server")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	dir, _ := os.UserHomeDir()
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// ErrNoSession is returned when a name matches no session.
var ErrNoSession = errors.New("no such session")
