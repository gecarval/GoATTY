package packaging_test

import (
	"os/exec"
	"strings"
	"testing"
)

// `make` and `make install` build OpenGL unless asked otherwise: it runs on
// the most machines and needs no Vulkan headers. `make -n` prints the
// commands without running them.
func TestMakeDefaultsToOpenGL(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("needs make")
	}
	for _, target := range [][]string{{}, {"install"}} {
		cmd := exec.Command("make", append([]string{"-n", "-C", "../.."}, target...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("make -n %v: %v\n%s", target, err, out)
		}
		s := string(out)
		if !strings.Contains(s, "-tags novulkan,") {
			t.Errorf("make %v doesn't build OpenGL:\n%s", target, s)
		}
		if strings.Contains(s, "noopengl") {
			t.Errorf("make %v builds Vulkan too:\n%s", target, s)
		}
	}
}
