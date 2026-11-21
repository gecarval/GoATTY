package pane

import (
	"bytes"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Process is a program running in a pane.
type Process struct {
	PID  int      // the foreground process group's leader
	Comm string   // short name from /proc/<pid>/comm ("claude", "nvim", "node")
	Args []string // the command line from /proc/<pid>/cmdline
	Cwd  string   // its working directory
}

// Foreground returns the pane's foreground process: the program the person
// is using, or the shell itself at its prompt.
func (p *Pane) Foreground() (Process, error) {
	if p.Exited() {
		return Process{}, ErrExited
	}
	// SyscallConn, not Fd: Fd would switch the PTY to blocking mode and races
	// with Close.
	rc, err := p.ptmx.SyscallConn()
	if err != nil {
		return Process{}, err
	}
	var pgid int
	var ierr error
	if err := rc.Control(func(fd uintptr) { pgid, ierr = unix.IoctlGetInt(int(fd), unix.TIOCGPGRP) }); err != nil {
		return Process{}, err
	}
	if ierr != nil {
		return Process{}, ierr
	}
	return ReadProcess(pgid)
}

// ReadProcess reads a process's name, command line and folder from /proc.
func ReadProcess(pid int) (Process, error) {
	dir := "/proc/" + strconv.Itoa(pid)
	comm, err := os.ReadFile(dir + "/comm")
	if err != nil {
		return Process{}, err
	}
	pr := Process{PID: pid, Comm: strings.TrimSpace(string(comm))}
	if cmdline, err := os.ReadFile(dir + "/cmdline"); err == nil {
		for _, a := range bytes.Split(bytes.TrimRight(cmdline, "\x00"), []byte{0}) {
			pr.Args = append(pr.Args, string(a))
		}
	}
	pr.Cwd, _ = os.Readlink(dir + "/cwd")
	return pr, nil
}

// IsShell reports whether the foreground process is the pane's own program
// (the shell at its prompt).
func (p *Pane) IsShell(pr Process) bool { return pr.PID == p.Pid() }
