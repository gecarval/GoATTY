package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// packaging/install-deps.sh installs what the build and GoaTTY need and the
// system lacks, before `make` and `make install` build. These tests give it
// a PATH holding only fakes: the tools "installed", pkg-config answering for
// the libraries "installed", a package manager and sudo that log what they
// were asked to do.

// everything a machine with all dependencies has.
var (
	allTools = []string{"go", "cc", "pkg-config", "wl-copy", "notify-send", "fc-match", "curl", "tar", "xz"}
	allLibs  = []string{"wayland-client", "wayland-cursor", "wayland-egl", "egl", "xkbcommon"}
)

type depsEnv struct {
	bin, log string
}

// depsOpts describes the fake machine.
type depsOpts struct {
	pm          string   // pacman, apt-get, dnf, zypper or ""
	without     []string // tools and libraries it lacks
	vulkanH     bool     // vulkan/vulkan.h is installed
	root        bool     // the script runs as root
	noSudo      bool     // sudo isn't installed
	installFail bool     // the package manager fails
}

func newDepsEnv(t *testing.T, o depsOpts) *depsEnv {
	t.Helper()
	root := t.TempDir()
	e := &depsEnv{bin: filepath.Join(root, "bin"), log: filepath.Join(root, "log")}
	if err := os.Mkdir(e.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	lacks := func(name string) bool {
		for _, w := range o.without {
			if w == name {
				return true
			}
		}
		return false
	}
	logTo := `echo "$(basename "$0") $*" >> "` + e.log + `"`
	for _, tool := range allTools {
		if lacks(tool) {
			continue
		}
		body := "exit 0"
		switch tool {
		case "pkg-config":
			var libs []string
			for _, l := range allLibs {
				if !lacks(l) {
					libs = append(libs, l)
				}
			}
			body = `case " ` + strings.Join(libs, " ") + ` " in *" $2 "*) exit 0 ;; esac; exit 1`
		case "cc":
			if !o.vulkanH {
				body = "exit 1" // the vulkan.h check fails
			}
		}
		fakeTool(t, e.bin, tool, body)
	}
	uid := "1000"
	if o.root {
		uid = "0"
	}
	fakeTool(t, e.bin, "id", "echo "+uid)
	fakeTool(t, e.bin, "basename", `echo "${1##*/}"`)
	if !o.noSudo {
		fakeTool(t, e.bin, "sudo", logTo+`; "$@"`)
	}
	if o.pm != "" {
		status := "0"
		if o.installFail {
			status = "1"
		}
		fakeTool(t, e.bin, o.pm, logTo+"; exit "+status)
	}
	return e
}

func (e *depsEnv) run(t *testing.T, build string) (string, error) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "../../packaging/install-deps.sh", build)
	cmd.Env = []string{"PATH=" + e.bin}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e *depsEnv) calls() string {
	b, _ := os.ReadFile(e.log)
	return strings.TrimSpace(string(b))
}

func TestInstallDeps(t *testing.T) {
	tests := []struct {
		name  string
		build string
		opts  depsOpts
		calls string // what sudo and the package manager were asked, in order
		fails bool
		say   string
	}{
		{
			name:  "everything installed: nothing to do, no sudo",
			build: "opengl",
			opts:  depsOpts{pm: "pacman"},
			say:   "everything GoaTTY needs is installed",
		},
		{
			name:  "pacman, one package for all of wayland",
			build: "opengl",
			opts:  depsOpts{pm: "pacman", without: []string{"wayland-client", "wayland-egl", "wl-copy"}},
			calls: "sudo pacman -S --needed wayland wl-clipboard\npacman -S --needed wayland wl-clipboard",
		},
		{
			name:  "apt names",
			build: "opengl",
			opts:  depsOpts{pm: "apt-get", without: []string{"go", "egl", "xkbcommon", "notify-send", "xz"}},
			calls: "sudo apt-get install golang-go libxkbcommon-dev libegl-dev libnotify-bin xz-utils\napt-get install golang-go libxkbcommon-dev libegl-dev libnotify-bin xz-utils",
		},
		{
			name:  "dnf names",
			build: "opengl",
			opts:  depsOpts{pm: "dnf", without: []string{"pkg-config", "go"}},
			// Without pkg-config every library looks missing too.
			calls: "sudo dnf install golang pkgconf-pkg-config wayland-devel libxkbcommon-devel libglvnd-devel\ndnf install golang pkgconf-pkg-config wayland-devel libxkbcommon-devel libglvnd-devel",
		},
		{
			name:  "zypper names",
			build: "opengl",
			opts:  depsOpts{pm: "zypper", without: []string{"egl", "notify-send"}},
			calls: "sudo zypper install Mesa-libEGL-devel libnotify-tools\nzypper install Mesa-libEGL-devel libnotify-tools",
		},
		{
			name:  "the vulkan build needs the headers",
			build: "vulkan",
			opts:  depsOpts{pm: "pacman"},
			calls: "sudo pacman -S --needed vulkan-headers\npacman -S --needed vulkan-headers",
		},
		{
			name:  "the vulkan build doesn't need EGL",
			build: "vulkan",
			opts:  depsOpts{pm: "pacman", vulkanH: true, without: []string{"egl"}},
			say:   "everything GoaTTY needs is installed",
		},
		{
			name:  "the opengl build doesn't need the vulkan headers",
			build: "opengl",
			opts:  depsOpts{pm: "apt-get"},
			say:   "everything GoaTTY needs is installed",
		},
		{
			name:  "root: no sudo",
			build: "opengl",
			opts:  depsOpts{pm: "pacman", root: true, without: []string{"curl"}},
			calls: "pacman -S --needed curl",
		},
		{
			name:  "no package manager, build dependency missing: fails",
			build: "opengl",
			opts:  depsOpts{without: []string{"go"}},
			fails: true,
			say:   "the build needs: go",
		},
		{
			name:  "no package manager, only a runtime helper missing: warns",
			build: "opengl",
			opts:  depsOpts{without: []string{"wl-copy"}},
			say:   "GoaTTY works without them",
		},
		{
			name:  "no sudo: says what to run as root",
			build: "opengl",
			opts:  depsOpts{pm: "pacman", noSudo: true, without: []string{"xkbcommon"}},
			fails: true,
			say:   "install them as root: pacman -S --needed libxkbcommon",
		},
		{
			name:  "the package manager fails: fails",
			build: "opengl",
			opts:  depsOpts{pm: "pacman", installFail: true, without: []string{"go"}},
			calls: "sudo pacman -S --needed go\npacman -S --needed go",
			fails: true,
			say:   "installing failed",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newDepsEnv(t, tt.opts)
			out, err := e.run(t, tt.build)
			if (err != nil) != tt.fails {
				t.Fatalf("err = %v, want failure %v\n%s", err, tt.fails, out)
			}
			if got := e.calls(); got != tt.calls {
				t.Errorf("calls:\n%s\nwant:\n%s\noutput:\n%s", got, tt.calls, out)
			}
			if tt.say != "" && !strings.Contains(out, tt.say) {
				t.Errorf("output lacks %q:\n%s", tt.say, out)
			}
		})
	}
}

func TestInstallDepsRejectsUnknownBuild(t *testing.T) {
	e := newDepsEnv(t, depsOpts{pm: "pacman"})
	if out, err := e.run(t, "metal"); err == nil {
		t.Fatalf("accepted an unknown build:\n%s", out)
	}
}
