package pane_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gecarval/GoATTY/internal/pane"
)

// TestCloseHangsUpBackgroundJobs: a background job a shell put in its own
// process group (job control, as dash does without passing SIGHUP on) still
// gets the hangup when the pane closes, so it doesn't outlive the pane.
func TestCloseHangsUpBackgroundJobs(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	script := "set -m; sleep 303 & echo $! > " + pidFile + "; wait"
	p, err := pane.New(pane.Options{Command: []string{"/bin/sh", "-c", script}, Cols: 40, Rows: 5})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Kill)
	var pid int
	waitUntil(t, "the background job", func() bool {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return pid > 0
	})
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if pgid, _ := syscall.Getpgid(pid); pgid == p.Pid() {
		t.Fatalf("the job shares the shell's process group %d; the test needs its own", pgid)
	}
	p.Close()
	waitUntil(t, "the background job to end", func() bool {
		return syscall.Kill(pid, 0) != nil || isZombie(pid)
	})
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// isZombie reports whether pid has ended but not been reaped yet.
func isZombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	return i >= 0 && i+2 < len(s) && s[i+2] == 'Z'
}
