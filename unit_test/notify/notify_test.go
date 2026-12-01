package notify_test

import (
	"github.com/gecarval/GoaTTY/internal/notify"
	"slices"
	"testing"
	"time"
)

func TestArgsNeverCritical(t *testing.T) {
	a := notify.Args("api-work · claude", "is waiting", true)
	want := []string{"-a", "GoaTTY", "-u", "normal", "-t", "10000", "-A", "focus=Open", "api-work · claude", "is waiting"}
	if !slices.Equal(a, want) {
		t.Fatalf("args %q", a)
	}
}

func TestOpenRunsOnClick(t *testing.T) {
	old := notify.NotifySend
	defer func() { notify.NotifySend = old }()
	notify.NotifySend = func(args ...string) ([]byte, error) { return []byte("focus\n"), nil }
	opened := make(chan bool, 1)
	notify.SendWithOpen("t", "b", func() { opened <- true })
	select {
	case <-opened:
	case <-time.After(time.Second):
		t.Fatal("Open did not run")
	}
}
