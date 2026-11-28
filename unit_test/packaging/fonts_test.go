package packaging_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// packaging/install-fonts.sh installs the default fonts that fontconfig
// lacks. These tests run it against a fake fontconfig (fc-list, fc-cache)
// and local file:// downloads, so they need no network.

// stub writes an executable shell script named name into dir.
func stub(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// fontEnv is a fake system: the fonts fontconfig "has", and the downloads.
type fontEnv struct {
	bin, dest, log string
	env            []string
}

func newFontEnv(t *testing.T, installed ...string) *fontEnv {
	for _, tool := range []string{"curl", "tar", "xz"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("needs %s", tool)
		}
	}
	root := t.TempDir()
	e := &fontEnv{bin: filepath.Join(root, "bin"), dest: filepath.Join(root, "fonts"), log: filepath.Join(root, "log")}
	if err := os.Mkdir(e.bin, 0o755); err != nil {
		t.Fatal(err)
	}
	have := filepath.Join(root, "have")
	if err := os.WriteFile(have, []byte(strings.Join(installed, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stub(t, e.bin, "fc-list", `grep -qxF "$2" "`+have+`"`)
	stub(t, e.bin, "fc-cache", `echo "fc-cache $*" >> "`+e.log+`"`)

	// The Nerd Fonts archive holds three families; only Mono is wanted.
	src := filepath.Join(root, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"FiraCodeNerdFontMono-Regular.ttf", "FiraCodeNerdFontMono-Bold.ttf", "FiraCodeNerdFont-Regular.ttf", "FiraCodeNerdFontPropo-Regular.ttf", "README.md"} {
		if err := os.WriteFile(filepath.Join(src, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(root, "FiraCode.tar.xz")
	if out, err := exec.Command("tar", "-cJf", archive, "-C", src, ".").CombinedOutput(); err != nil {
		t.Fatalf("making the archive: %v\n%s", err, out)
	}
	emoji := filepath.Join(root, "NotoColorEmoji.ttf")
	if err := os.WriteFile(emoji, []byte("emoji"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.env = append(os.Environ(),
		"PATH="+e.bin+":"+os.Getenv("PATH"),
		"GOATTY_FIRACODE_URL=file://"+archive,
		"GOATTY_EMOJI_URL=file://"+emoji,
	)
	return e
}

func (e *fontEnv) run(t *testing.T, extra ...string) string {
	t.Helper()
	cmd := exec.Command("sh", "../../packaging/install-fonts.sh", e.dest)
	cmd.Env = append(e.env, extra...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install-fonts.sh failed: %v\n%s", err, out)
	}
	return string(out)
}

func (e *fontEnv) files(t *testing.T) []string {
	t.Helper()
	ents, err := os.ReadDir(e.dest)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range ents {
		names = append(names, d.Name())
	}
	return names
}

func (e *fontEnv) cacheRuns(t *testing.T) int {
	b, _ := os.ReadFile(e.log)
	return strings.Count(string(b), "fc-cache")
}

func TestInstallFonts(t *testing.T) {
	tests := []struct {
		name      string
		installed []string
		extra     []string
		want      []string
		cache     int
		say       string
	}{
		{
			name:  "nothing installed",
			want:  []string{"FiraCodeNerdFontMono-Bold.ttf", "FiraCodeNerdFontMono-Regular.ttf", "NotoColorEmoji.ttf"},
			cache: 1,
			say:   "installed FiraCode Nerd Font Mono",
		},
		{
			name:      "only the emoji missing",
			installed: []string{"FiraCode Nerd Font Mono"},
			want:      []string{"NotoColorEmoji.ttf"},
			cache:     1,
			say:       "FiraCode Nerd Font Mono is already installed",
		},
		{
			name:      "everything installed: no download",
			installed: []string{"FiraCode Nerd Font Mono", "Noto Color Emoji"},
			// Downloads that would fail prove nothing is fetched.
			extra: []string{"GOATTY_FIRACODE_URL=file:///nonexistent", "GOATTY_EMOJI_URL=file:///nonexistent"},
			say:   "Noto Color Emoji is already installed",
		},
		{
			name:  "offline: warns, doesn't fail",
			extra: []string{"GOATTY_FIRACODE_URL=file:///nonexistent", "GOATTY_EMOJI_URL=file:///nonexistent"},
			say:   "could not download FiraCode Nerd Font Mono",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newFontEnv(t, tt.installed...)
			out := e.run(t, tt.extra...)
			got := e.files(t)
			slices.Sort(got)
			if !slices.Equal(got, tt.want) {
				t.Errorf("installed %v, want %v\n%s", got, tt.want, out)
			}
			if n := e.cacheRuns(t); n != tt.cache {
				t.Errorf("fc-cache ran %d times, want %d", n, tt.cache)
			}
			if !strings.Contains(out, tt.say) {
				t.Errorf("output lacks %q:\n%s", tt.say, out)
			}
		})
	}
}

// A second run after a successful one changes nothing.
func TestInstallFontsTwice(t *testing.T) {
	e := newFontEnv(t)
	e.run(t)
	first := e.files(t)
	stub(t, e.bin, "fc-list", `exit 0`) // fontconfig now knows the fonts
	e.run(t, "GOATTY_FIRACODE_URL=file:///nonexistent", "GOATTY_EMOJI_URL=file:///nonexistent")
	if got := e.files(t); !slices.Equal(got, first) {
		t.Fatalf("second run changed the fonts: %v, then %v", first, got)
	}
}
