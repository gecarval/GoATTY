package window

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
)

// Gio has no primary selection (task 1.10), so GoaTTY writes and reads it
// with wl-clipboard's wl-copy and wl-paste. Without them, primary selection
// is skipped.

// writePrimary copies text to the Wayland primary selection.
func writePrimary(text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "wl-copy", "--primary", "--type", "text/plain;charset=utf-8")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}

// readPrimary returns the primary selection's text.
func readPrimary() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "wl-paste", "--primary", "--no-newline")
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}
