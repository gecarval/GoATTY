package hypr_test

import (
	"errors"
	"github.com/gecarval/GoaTTY/internal/hypr"
	"strings"
	"testing"
)

const sample = `[
 {"address":"0x1","pid":10,"title":"goatty: api-work","class":"goatty",
  "workspace":{"address":"1","id":1,"type":"normal","name":"1"},"focusHistoryID":1},
 {"address":"0x2","pid":20,"title":"scratch","class":"kitty",
  "workspace":{"type":"special","name":"special:magic"},"focusHistoryID":0},
 {"address":"0x3","pid":30,"title":"goatty: B1","class":"goatty",
  "workspace":{"id":3,"type":"normal","name":"3"},"focusHistoryID":2}
]`

func fake(t *testing.T, out string) *[][]string {
	t.Helper()
	var calls [][]string
	old := hypr.Run
	hypr.Run = func(args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte(out), nil
	}
	t.Cleanup(func() { hypr.Run = old })
	return &calls
}

func TestWorkspaceOf(t *testing.T) {
	fake(t, sample)
	if ws, err := hypr.WorkspaceOf(30, ""); err != nil || ws != 3 {
		t.Fatalf("by pid: %d %v", ws, err)
	}
	if ws, _ := hypr.WorkspaceOf(0, "goatty: api-work"); ws != 1 {
		t.Fatalf("by title: %d", ws)
	}
	if ws, _ := hypr.WorkspaceOf(20, ""); ws != 0 {
		t.Fatalf("special workspace gave %d", ws)
	}
	if f, _ := hypr.Focused(10, ""); f {
		t.Fatal("pid 10 is not focused")
	}
	if f, _ := hypr.Focused(20, ""); !f {
		t.Fatal("pid 20 is focused")
	}
}

func TestSilentExec(t *testing.T) {
	calls := fake(t, "ok")
	if err := hypr.OpenSilently(1, []string{"/usr/bin/goatty", "attach", "api work", "--sub", "A2"}); err != nil {
		t.Fatal(err)
	}
	got := strings.Join((*calls)[0], " ")
	want := "dispatch exec [workspace 1 silent] /usr/bin/goatty attach 'api work' --sub A2"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestNoHyprland(t *testing.T) {
	t.Setenv("HYPRLAND_INSTANCE_SIGNATURE", "")
	if _, err := hypr.Clients(); !errors.Is(err, hypr.ErrNoHyprland) {
		t.Fatalf("err = %v", err)
	}
}

func TestLuaConfigFallback(t *testing.T) {
	hypr.LuaMode.Store(false)
	defer hypr.LuaMode.Store(false)
	var calls [][]string
	old := hypr.Run
	hypr.Run = func(args ...string) ([]byte, error) {
		calls = append(calls, args)
		if len(calls) == 1 { // a Lua config refuses the classic line
			return []byte("error: ... dispatch in lua is a shorthand for hl.dispatch(...)"), errors.New("exit status 7")
		}
		return []byte("ok"), nil
	}
	defer func() { hypr.Run = old }()
	if err := hypr.OpenSilently(1, []string{"goatty", "attach", "say \"hi\""}); err != nil {
		t.Fatal(err)
	}
	want := `hl.dsp.exec_raw("exec [workspace 1 silent] goatty attach 'say \"hi\"'")`
	if len(calls) != 2 || calls[1][1] != want {
		t.Fatalf("calls %q\nwant %s", calls, want)
	}
	// Later calls go straight to the Lua form.
	hypr.FocusWindow("0x1")
	if len(calls) != 3 || calls[2][1] != `hl.dsp.exec_raw("focuswindow address:0x1")` {
		t.Fatalf("calls %q", calls)
	}
}
