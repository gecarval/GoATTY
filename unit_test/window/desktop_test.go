package window_test

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"

	"github.com/gecarval/GoATTY/internal/window"
)

// The launcher shows GoATTY's icon on its windows only when the desktop
// entry's StartupWMClass is the app id the windows carry, and the entry
// names an icon that is installed.

func desktopEntry(t *testing.T) map[string]string {
	t.Helper()
	b, err := os.ReadFile("../../packaging/goatty.desktop")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			keys[k] = v
		}
	}
	return keys
}

func TestDesktopEntry(t *testing.T) {
	e := desktopEntry(t)
	tests := []struct{ key, want string }{
		{"Type", "Application"},
		{"Name", "GoATTY"},
		{"Icon", "goatty"},
		{"StartupWMClass", window.AppID},
		{"Terminal", "false"},
	}
	for _, tt := range tests {
		if got := e[tt.key]; got != tt.want {
			t.Errorf("%s = %q, want %q", tt.key, got, tt.want)
		}
	}
	// make install rewrites this prefix to the installed binary's path.
	if !strings.HasPrefix(e["Exec"], "goatty ") {
		t.Errorf("Exec = %q, want it to start with \"goatty \"", e["Exec"])
	}
}

func TestIconIsSquareSVG(t *testing.T) {
	f, err := os.Open("../../packaging/" + desktopEntry(t)["Icon"] + ".svg")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var svg struct {
		XMLName xml.Name `xml:"svg"`
		ViewBox string   `xml:"viewBox,attr"`
	}
	if err := xml.NewDecoder(f).Decode(&svg); err != nil {
		t.Fatalf("the icon is not valid SVG: %v", err)
	}
	if svg.ViewBox != "0 0 128 128" {
		t.Errorf("viewBox = %q, want a square 0 0 128 128", svg.ViewBox)
	}
}
