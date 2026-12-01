package window_test

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Gio v0.10.3 turns vsync off on Wayland with no EGL context current, so
// the call does nothing and eglSwapBuffers waits for frame callbacks. A
// window on a hidden Hyprland workspace gets none, so its loop froze inside
// a frame and Hyprland reported "Application Not Responding". GoATTY builds
// against a patched copy of Gio (third_party/gioui.org); these tests keep
// that patch in place.

// TestGioPatchedForHiddenWindows checks that the build uses the patched Gio
// and that the patch is still there.
func TestGioPatchedForHiddenWindows(t *testing.T) {
	mod, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "replace gioui.org => ./third_party/gioui.org") {
		t.Fatal("go.mod no longer replaces gioui.org with the patched copy: hidden windows will freeze again")
	}
	src, err := os.ReadFile("../../third_party/gioui.org/app/egl_wayland.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	cur := strings.Index(s, "ctx.MakeCurrent()")
	vsync := strings.Index(s, "ctx.EnableVSync(false)")
	if vsync < 0 {
		t.Fatal("egl_wayland.go no longer turns vsync off")
	}
	if cur < 0 || cur > vsync {
		t.Fatal("egl_wayland.go turns vsync off before making the EGL context current: the call is a no-op")
	}
}

// TestHiddenWindowKeepsResponding hides a window on a Hyprland special
// workspace, resizes it there (which forces frames while hidden), and
// checks that its event loop never stalls. It needs a running Hyprland
// session, so it only runs with GOATTY_HYPRLAND_TEST=1.
func TestHiddenWindowKeepsResponding(t *testing.T) {
	if os.Getenv("GOATTY_HYPRLAND_TEST") != "1" {
		t.Skip("set GOATTY_HYPRLAND_TEST=1 in a Hyprland session")
	}
	bin := filepath.Join(t.TempDir(), "stallprobe")
	build := exec.Command("go", "build", "-tags", "novulkan,nox11", "-o", bin, "./testdata/stallprobe")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the probe: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	lines := bufio.NewScanner(stdout)
	if !lines.Scan() || lines.Text() != "ready" {
		t.Fatalf("probe did not start: %q", lines.Text())
	}

	pid := cmd.Process.Pid
	hypr := func(expr string) {
		if out, err := exec.Command("hyprctl", "dispatch", expr).CombinedOutput(); err != nil {
			t.Fatalf("hyprctl dispatch %s: %v\n%s", expr, err, out)
		}
	}
	raw := func(line string) { hypr(fmt.Sprintf("hl.dsp.exec_raw(%q)", line)) }
	raw(fmt.Sprintf("setfloating pid:%d", pid))
	hypr(fmt.Sprintf(`hl.dsp.window.move({ workspace = "special:goatty-test", follow = false, window = "pid:%d" })`, pid))
	for i := range 6 {
		raw(fmt.Sprintf("resizewindowpixel exact %d 400,pid:%d", 500+20*i, pid))
		time.Sleep(time.Second)
	}
	time.Sleep(3 * time.Second)

	_ = stdin.Close()
	if !lines.Scan() {
		t.Fatal("the probe's loop never returned: it froze while hidden")
	}
	ms, err := strconv.Atoi(strings.TrimPrefix(lines.Text(), "worst "))
	if err != nil {
		t.Fatalf("bad probe output %q", lines.Text())
	}
	if ms > 1000 {
		t.Fatalf("the window's loop stalled for %d ms while hidden; Hyprland would report it as not responding", ms)
	}
}
