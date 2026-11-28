package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packaging/install-config.sh writes ~/.config/goatty/config.toml from the
// example on make install, when there is none, and always refreshes
// config.example.toml beside it. A config the user has is never touched.

const example = "../../docs/config.example.toml"

func runInstallConfig(t *testing.T, dir string, env ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("sh", "../../packaging/install-config.sh", example, dir)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInstallConfigFresh(t *testing.T) {
	want := readFile(t, example)
	dir := filepath.Join(t.TempDir(), "goatty") // doesn't exist yet
	out, err := runInstallConfig(t, dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, f := range []string{"config.toml", "config.example.toml"} {
		if got := readFile(t, filepath.Join(dir, f)); got != want {
			t.Errorf("%s isn't the default config", f)
		}
	}
	if !strings.Contains(out, "wrote the default config") {
		t.Errorf("output: %s", out)
	}
}

func TestInstallConfigKeepsTheUsers(t *testing.T) {
	dir := t.TempDir()
	mine := "shell = \"/usr/bin/zsh\"\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	// An old reference copy gets the current defaults.
	if err := os.WriteFile(filepath.Join(dir, "config.example.toml"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 { // and reinstalling changes nothing more
		out, err := runInstallConfig(t, dir)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if !strings.Contains(out, "kept your") {
			t.Errorf("output: %s", out)
		}
	}
	if got := readFile(t, filepath.Join(dir, "config.toml")); got != mine {
		t.Fatalf("the user's config changed to:\n%s", got)
	}
	if got := readFile(t, filepath.Join(dir, "config.example.toml")); got != readFile(t, example) {
		t.Fatal("config.example.toml wasn't refreshed")
	}
	fi, err := os.Stat(filepath.Join(dir, "config.toml"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the user's config mode changed: %v %v", fi.Mode(), err)
	}
}

func TestInstallConfigSkipsRoot(t *testing.T) {
	bin := t.TempDir()
	fakeTool(t, bin, "id", "echo 0")
	dir := filepath.Join(t.TempDir(), "goatty")
	out, err := runInstallConfig(t, dir, "PATH="+bin+":"+os.Getenv("PATH"))
	if err != nil || !strings.Contains(out, "running as root") {
		t.Fatalf("err %v, output: %s", err, out)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("wrote a config as root")
	}
}
