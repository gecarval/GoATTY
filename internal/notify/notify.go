// Package notify sends desktop notifications with notify-send: normal
// urgency, hidden after 10 seconds (never critical: swaync keeps those).
package notify

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// NotifySend runs notify-send; tests replace it.
var NotifySend = func(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	return exec.CommandContext(ctx, "notify-send", args...).Output()
}

// Args returns notify-send's arguments for a notification.
func Args(title, body string, withOpen bool) []string {
	args := []string{"-a", "GoATTY", "-u", "normal", "-t", "10000"}
	if withOpen {
		args = append(args, "-A", "focus=Open")
	}
	return append(args, title, body)
}

// Send shows a notification without waiting.
func Send(title, body string) {
	go func() { _, _ = NotifySend(Args(title, body, false)...) }()
}

// SendWithOpen shows a notification with an Open button; onOpen runs when it
// is clicked.
func SendWithOpen(title, body string, onOpen func()) {
	go func() {
		out, err := NotifySend(Args(title, body, true)...)
		if err == nil && strings.TrimSpace(string(out)) == "focus" && onOpen != nil {
			onOpen()
		}
	}()
}
