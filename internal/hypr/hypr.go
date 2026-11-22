// Package hypr talks to Hyprland through hyprctl: which workspace a window
// is on, whether it has focus, and opening a window on a workspace without
// taking focus (VISION §3.2, task 3.7). Without Hyprland every call fails
// with ErrNoHyprland and GoaTTY carries on without workspaces.
package hypr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"time"
)

// ErrNoHyprland is returned outside a Hyprland session.
var ErrNoHyprland = errors.New("not running under Hyprland")

// Client is one window, as `hyprctl clients -j` describes it.
type Client struct {
	Address        string    `json:"address"`
	PID            int       `json:"pid"`
	Title          string    `json:"title"`
	Class          string    `json:"class"`
	Workspace      Workspace `json:"workspace"`
	FocusHistoryID int       `json:"focusHistoryID"` // 0 = the focused window
}

// Workspace is a window's workspace. Special workspaces (scratchpads) have
// no id.
type Workspace struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // "normal" or "special"
}

// Available reports whether Hyprland is running.
func Available() bool { return os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != "" }

// run runs hyprctl with a timeout.
var run = func(args ...string) ([]byte, error) {
	if !Available() {
		return nil, ErrNoHyprland
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "hyprctl", args...).Output()
	if err != nil {
		return out, fmt.Errorf("hyprctl %s: %w", strings.Join(args, " "), err)
	}
	return out, nil
}

// Clients lists every window.
func Clients() ([]Client, error) {
	out, err := run("clients", "-j")
	if err != nil {
		return nil, err
	}
	return ParseClients(out)
}

// ParseClients decodes `hyprctl clients -j`.
func ParseClients(data []byte) ([]Client, error) {
	var cs []Client
	if err := json.Unmarshal(data, &cs); err != nil {
		return nil, fmt.Errorf("hyprctl clients: %w", err)
	}
	return cs, nil
}

// Find returns the window of a process, or with a title, from cs.
func Find(cs []Client, pid int, title string) (Client, bool) {
	for _, c := range cs {
		if pid > 0 && c.PID == pid || title != "" && c.Title == title {
			return c, true
		}
	}
	return Client{}, false
}

// WorkspaceOf returns the normal workspace of a process's window (pid) or of
// a window titled title; 0 when not found or on a special workspace.
func WorkspaceOf(pid int, title string) (int, error) {
	cs, err := Clients()
	if err != nil {
		return 0, err
	}
	c, ok := Find(cs, pid, title)
	if !ok || c.Workspace.Type == "special" {
		return 0, nil
	}
	return c.Workspace.ID, nil
}

// Focused reports whether the window of pid (or titled title) has focus.
func Focused(pid int, title string) (bool, error) {
	cs, err := Clients()
	if err != nil {
		return false, err
	}
	c, ok := Find(cs, pid, title)
	return ok && c.FocusHistoryID == 0, nil
}

// SilentExecRule is the dispatch rule that runs argv on a workspace without
// focusing it.
func SilentExecRule(workspace int, argv []string) string {
	quoted := make([]string, len(argv))
	for i, a := range argv {
		quoted[i] = shellQuote(a)
	}
	cmd := strings.Join(quoted, " ")
	if workspace <= 0 {
		return cmd
	}
	return fmt.Sprintf("[workspace %d silent] %s", workspace, cmd)
}

// OpenSilently runs argv (a goatty command that opens a window) on a
// workspace, leaving focus where it is.
func OpenSilently(workspace int, argv []string) error {
	return dispatch("exec " + SilentExecRule(workspace, argv))
}

// FocusWindow focuses a window by address.
func FocusWindow(address string) error {
	return dispatch("focuswindow address:" + address)
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:=@%+", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// MoveToWorkspace moves a process's window to a workspace without
// following it.
func MoveToWorkspace(pid, workspace int) error {
	return dispatch(fmt.Sprintf("movetoworkspacesilent %d,pid:%d", workspace, pid))
}

// luaMode is set once Hyprland turned out to run a Lua config, whose
// `hyprctl dispatch` takes a Lua expression instead of a dispatcher line.
var luaMode atomic.Bool

// dispatch runs a classic dispatcher line ("exec [workspace 2 silent] cmd",
// "focuswindow address:0x..."). With a Lua config it goes through
// hl.dsp.exec_raw, which takes the same line.
func dispatch(line string) error {
	if !luaMode.Load() {
		out, err := run("dispatch", line)
		if err == nil && !strings.Contains(string(out), "dispatch in lua") {
			return nil
		}
		if !strings.Contains(string(out), "lua") && !strings.Contains(fmt.Sprint(err), "exit status 7") {
			return err
		}
		luaMode.Store(true)
	}
	_, err := run("dispatch", LuaDispatch(line))
	return err
}

// LuaDispatch wraps a dispatcher line for a Lua config.
func LuaDispatch(line string) string {
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(line)
	return `hl.dsp.exec_raw("` + esc + `")`
}
