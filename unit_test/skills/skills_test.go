package skills_test

import (
	"context"
	"github.com/gecarval/GoATTY/internal/skills"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skill(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\nallowed-tools: Read\n---\n# " + name + "\n"
}

func setup(t *testing.T) skills.Options {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "goatty")
	write(t, filepath.Join(cfg, "skills", "bubbletea", "SKILL.md"), skill("bubbletea", "Bubble Tea views"))
	write(t, filepath.Join(cfg, "skills", "go-testing", "SKILL.md"), skill("go-testing", "table tests"))
	write(t, filepath.Join(cfg, "skills", "loose", "SKILL.md"), skill("loose", "no tags yet"))
	write(t, filepath.Join(cfg, "skills.yaml"), "bubbletea: [tui, ui]\ngo-testing: [unit]\n")
	write(t, filepath.Join(dir, "home", ".claude", "skills", "claude-only", "SKILL.md"), skill("claude-only", "x"))
	return skills.Options{ConfigDir: cfg, Sources: []string{"goatty"}, Home: filepath.Join(dir, "home")}
}

func TestLoadTagsAndUntagged(t *testing.T) {
	lib, err := skills.Load(setup(t))
	if err != nil {
		t.Fatal(err)
	}
	if !lib.Skills["loose"].Untagged() || lib.Skills["bubbletea"].Untagged() {
		t.Fatal("untagged detection")
	}
	if _, ok := lib.Skills["claude-only"]; ok {
		t.Fatal("claude-global loaded without being a source")
	}
	if _, ok := lib.Skills["orchestration"]; !ok {
		t.Fatal("the shipped orchestration skill is missing")
	}
	if lib.TagOf("tui") != "frontend" {
		t.Fatal("default tags")
	}
	for _, name := range []string{"go-tester", "ui-builder"} {
		if _, ok := lib.Specialists[name]; !ok {
			t.Fatalf("shipped specialist %s missing: %v", name, lib.Problems)
		}
	}
}

func TestNestedSubtagRejected(t *testing.T) {
	o := setup(t)
	write(t, filepath.Join(o.ConfigDir, "tags.yaml"), "frontend:\n  ui: [buttons]\n")
	if _, err := skills.Load(o); err == nil || !strings.Contains(err.Error(), "subtags can't have subtags") {
		t.Fatalf("nested subtag: %v", err)
	}
	write(t, filepath.Join(o.ConfigDir, "tags.yaml"), "backend: [ui]\n")
	if _, err := skills.Load(o); err == nil || !strings.Contains(err.Error(), `subtag "ui" is under both`) {
		t.Fatalf("duplicate subtag: %v", err)
	}
	write(t, filepath.Join(o.ConfigDir, "tags.yaml"), "games: [godot]\n")
	lib, err := skills.Load(o)
	if err != nil || lib.TagOf("godot") != "games" {
		t.Fatalf("user tag: %v", err)
	}
}

func TestSpecialistValidation(t *testing.T) {
	o := setup(t)
	write(t, filepath.Join(o.ConfigDir, "specialists", "bad", "SPECIALIST.md"),
		"---\nname: bad\nsubtag: ui\nagent: claude\nskills: [go-testing]\n---\nrole\n")
	write(t, filepath.Join(o.ConfigDir, "specialists", "typo", "SPECIALIST.md"),
		"---\nname: typo\nsubtagg: ui\nagent: claude\n---\n")
	write(t, filepath.Join(o.ConfigDir, "specialists", "good", "SPECIALIST.md"),
		"---\nname: good\ndescription: d\nsubtag: tui\nagent: codex\nskills: [bubbletea]\n---\nYou build UIs.\n")
	lib, err := skills.Load(o)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := lib.Specialists["bad"]; ok {
		t.Fatal("a profile with skills outside its subtag passed")
	}
	if _, ok := lib.Specialists["typo"]; ok {
		t.Fatal("an unknown frontmatter field passed")
	}
	g := lib.Specialists["good"]
	if g.Prompt != "You build UIs." || g.Agent != "codex" {
		t.Fatalf("good: %+v", g)
	}
	if len(lib.Problems) != 2 {
		t.Fatalf("problems: %v", lib.Problems)
	}
}

func TestCheckSkillsAndSearch(t *testing.T) {
	lib, _ := skills.Load(setup(t))
	if err := lib.CheckSkills("tui", []string{"bubbletea"}); err != nil {
		t.Fatal(err)
	}
	err := lib.CheckSkills("tui", []string{"go-testing"})
	if err == nil || !strings.Contains(err.Error(), "allowed: bubbletea") {
		t.Fatalf("outside subtag: %v", err)
	}
	if got := lib.Search("frontend", "", ""); len(got) != 1 || got[0].Name != "bubbletea" {
		t.Fatalf("by tag: %+v", got)
	}
	if got := lib.Search("", "", "table"); len(got) != 1 || got[0].Name != "go-testing" {
		t.Fatalf("by text: %+v", got)
	}
	if text, err := lib.Read("orchestration"); err != nil || !strings.Contains(text, "Catching up") {
		t.Fatalf("read builtin: %v", err)
	}
}

func TestWatch(t *testing.T) {
	o := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	changed := make(chan struct{}, 4)
	if err := skills.Watch(ctx, o, func() { changed <- struct{}{} }); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(o.ConfigDir, "skills", "new-one", "SKILL.md"), skill("new-one", "x"))
	select {
	case <-changed:
	case <-time.After(3 * time.Second):
		t.Fatal("no reload")
	}
}
