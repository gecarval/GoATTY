// Package skills loads GoATTY's skills and specialist profiles (VISION §3.5,
// tasks 7.2-7.4): plain SKILL.md folders from the configured sources, the
// tags → subtags taxonomy in tags.yaml, skill → subtags in skills.yaml, and
// SPECIALIST.md profiles. It enforces subtags: a specialist loads only skills
// with its own subtag.
package skills

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed builtin
var builtin embed.FS

// DefaultTags is the built-in taxonomy; tags.yaml adds to it.
var DefaultTags = map[string][]string{
	"frontend": {"ui", "ux", "accessibility", "web", "tui"},
	"backend":  {"api", "database", "auth", "performance"},
	"testing":  {"unit", "integration", "e2e"},
	"devops":   {"ci", "containers", "packaging", "infra"},
	"docs":     {"writing", "reference"},
	"security": {"audit", "secrets"},
	"data":     {"ml", "analytics"},
	"meta":     {"orchestration"},
}

// builtinSubtags tags the skills GoATTY ships.
var builtinSubtags = map[string][]string{"orchestration": {"orchestration"}}

// Skill is one SKILL.md folder.
type Skill struct {
	Name        string
	Description string
	Source      string   // "builtin", "goatty", "claude-global", "claude-project"
	Path        string   // the SKILL.md file ("builtin:..." for shipped ones)
	Subtags     []string // from skills.yaml; empty = untagged
}

// Untagged reports whether no specialist can load the skill yet.
func (s Skill) Untagged() bool { return len(s.Subtags) == 0 }

// Specialist is a SPECIALIST.md profile.
type Specialist struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Subtag      string   `yaml:"subtag"`
	Agent       string   `yaml:"agent"`
	Skills      []string `yaml:"skills"`
	Prompt      string   `yaml:"-"` // the role prompt: the file's body
	Path        string   `yaml:"-"`
}

// Library is everything loaded at one moment.
type Library struct {
	Tags        map[string][]string // tag → subtags
	Skills      map[string]Skill
	Specialists map[string]Specialist
	// Problems are files that couldn't be used; the rest still loads.
	Problems []error
}

// Options say where to look.
type Options struct {
	ConfigDir  string   // ~/.config/goatty
	Sources    []string // [skills] sources
	ProjectDir string   // for claude-project; "" skips it
	Home       string
}

// sourceDirs maps a source to its folder.
func sourceDirs(o Options) map[string]string {
	m := map[string]string{"goatty": filepath.Join(o.ConfigDir, "skills")}
	if o.Home != "" {
		m["claude-global"] = filepath.Join(o.Home, ".claude", "skills")
	}
	if o.ProjectDir != "" {
		m["claude-project"] = filepath.Join(o.ProjectDir, ".claude", "skills")
	}
	return m
}

// Load reads the whole library. A broken tags.yaml is an error; a broken
// single skill or profile goes into Problems.
func Load(o Options) (*Library, error) {
	lib := &Library{Tags: map[string][]string{}, Skills: map[string]Skill{}, Specialists: map[string]Specialist{}}
	for t, subs := range DefaultTags {
		lib.Tags[t] = slices.Clone(subs)
	}
	if err := lib.loadTags(filepath.Join(o.ConfigDir, "tags.yaml")); err != nil {
		return nil, err
	}
	assign := map[string][]string{}
	for k, v := range builtinSubtags {
		assign[k] = v
	}
	if data, err := os.ReadFile(filepath.Join(o.ConfigDir, "skills.yaml")); err == nil {
		var user map[string][]string
		if err := yaml.Unmarshal(data, &user); err != nil {
			return nil, fmt.Errorf("skills.yaml: %w (want skill: [subtag, ...])", err)
		}
		for k, v := range user {
			assign[k] = v
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	subtags := lib.AllSubtags()
	for skill, subs := range assign {
		for _, s := range subs {
			if !slices.Contains(subtags, s) {
				lib.Problems = append(lib.Problems, fmt.Errorf("skills.yaml: %s: subtag %q is not in tags.yaml", skill, s))
			}
		}
	}

	// Shipped skills first, so a person's own skill of the same name wins.
	_ = fs.WalkDir(builtin, "builtin/skills", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "SKILL.md" {
			return nil
		}
		data, _ := builtin.ReadFile(p)
		lib.addSkill(data, "builtin", "builtin:"+p, assign)
		return nil
	})
	dirs := sourceDirs(o)
	for _, src := range o.Sources {
		dir, ok := dirs[src]
		if !ok {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue // a missing folder is no skills
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name(), "SKILL.md")
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			lib.addSkill(data, src, path, assign)
		}
	}

	_ = fs.WalkDir(builtin, "builtin/specialists", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "SPECIALIST.md" {
			return nil
		}
		data, _ := builtin.ReadFile(p)
		lib.addSpecialist(data, "builtin:"+p)
		return nil
	})
	sdir := filepath.Join(o.ConfigDir, "specialists")
	if entries, err := os.ReadDir(sdir); err == nil {
		for _, e := range entries {
			path := filepath.Join(sdir, e.Name(), "SPECIALIST.md")
			if data, err := os.ReadFile(path); err == nil {
				lib.addSpecialist(data, path)
			}
		}
	}
	return lib, nil
}

// loadTags merges tags.yaml into the defaults and checks the two-level rule
// and unique subtags.
func (lib *Library) loadTags(path string) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return lib.checkTags()
	}
	if err != nil {
		return err
	}
	var user map[string][]string
	if err := yaml.Unmarshal(data, &user); err != nil {
		return fmt.Errorf("tags.yaml: %w (tags hold a list of subtags; subtags can't have subtags)", err)
	}
	for t, subs := range user {
		for _, s := range subs {
			if !slices.Contains(lib.Tags[t], s) {
				lib.Tags[t] = append(lib.Tags[t], s)
			}
		}
	}
	return lib.checkTags()
}

func (lib *Library) checkTags() error {
	seen := map[string]string{}
	tags := make([]string, 0, len(lib.Tags))
	for t := range lib.Tags {
		tags = append(tags, t)
	}
	sort.Strings(tags)
	for _, t := range tags {
		for _, s := range lib.Tags[t] {
			if other, dup := seen[s]; dup {
				return fmt.Errorf("tags.yaml: subtag %q is under both %q and %q", s, other, t)
			}
			seen[s] = t
		}
	}
	return nil
}

// AllSubtags lists every subtag.
func (lib *Library) AllSubtags() []string {
	var out []string
	for _, subs := range lib.Tags {
		out = append(out, subs...)
	}
	sort.Strings(out)
	return out
}

// TagOf returns the tag a subtag belongs to.
func (lib *Library) TagOf(subtag string) string {
	for t, subs := range lib.Tags {
		if slices.Contains(subs, subtag) {
			return t
		}
	}
	return ""
}

// splitFrontmatter separates YAML frontmatter from the body.
func splitFrontmatter(b []byte) (meta, body []byte, err error) {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	const fence = "---\n"
	if !bytes.HasPrefix(b, []byte(fence)) {
		return nil, b, errors.New("no frontmatter")
	}
	rest := b[len(fence):]
	end := bytes.Index(rest, []byte("\n---"))
	if end < 0 {
		return nil, b, errors.New("frontmatter not closed")
	}
	body = rest[end+len("\n---"):]
	body = bytes.TrimPrefix(body, []byte("\n"))
	return rest[:end+1], body, nil
}

func (lib *Library) addSkill(data []byte, source, path string, assign map[string][]string) {
	meta, _, err := splitFrontmatter(data)
	var m struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err == nil {
		err = yaml.Unmarshal(meta, &m) // not strict: Claude Code skills may carry other fields
	}
	if err != nil || m.Name == "" {
		name := filepath.Base(filepath.Dir(path))
		if err == nil {
			err = errors.New("no name")
		}
		lib.Problems = append(lib.Problems, fmt.Errorf("skill %s (%s): %w", name, path, err))
		return
	}
	lib.Skills[m.Name] = Skill{Name: m.Name, Description: m.Description, Source: source, Path: path,
		Subtags: slices.Clone(assign[m.Name])}
}

func (lib *Library) addSpecialist(data []byte, path string) {
	sp, err := ParseSpecialist(data)
	if err == nil {
		err = lib.ValidateSpecialist(sp)
	}
	if err != nil {
		lib.Problems = append(lib.Problems, fmt.Errorf("specialist %s: %w", path, err))
		return
	}
	sp.Path = path
	lib.Specialists[sp.Name] = sp
}

// ParseSpecialist reads a SPECIALIST.md (strict: unknown fields are errors).
func ParseSpecialist(data []byte) (Specialist, error) {
	meta, body, err := splitFrontmatter(data)
	if err != nil {
		return Specialist{}, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(meta))
	dec.KnownFields(true)
	var sp Specialist
	if err := dec.Decode(&sp); err != nil {
		return Specialist{}, fmt.Errorf("frontmatter: %w", err)
	}
	sp.Prompt = strings.TrimSpace(string(body))
	if sp.Name == "" || sp.Subtag == "" || sp.Agent == "" {
		return Specialist{}, errors.New("name, subtag and agent are required")
	}
	return sp, nil
}

// ValidateSpecialist checks a profile's subtag and default skills (task 7.3).
func (lib *Library) ValidateSpecialist(sp Specialist) error {
	if lib.TagOf(sp.Subtag) == "" {
		return fmt.Errorf("subtag %q is not in tags.yaml", sp.Subtag)
	}
	if bad := lib.outside(sp.Subtag, sp.Skills); len(bad) > 0 {
		return fmt.Errorf("default skills outside subtag %q: %s", sp.Subtag, strings.Join(bad, ", "))
	}
	return nil
}

// outside returns the skills that don't exist or lack the subtag.
func (lib *Library) outside(subtag string, names []string) []string {
	var bad []string
	for _, n := range names {
		s, ok := lib.Skills[n]
		if !ok || !slices.Contains(s.Subtags, subtag) {
			bad = append(bad, n)
		}
	}
	return bad
}

// CheckSkills enforces the subtag rule for a specialist's skills: every one
// must carry the subtag. The error lists the allowed ones (task 7.4).
func (lib *Library) CheckSkills(subtag string, names []string) error {
	bad := lib.outside(subtag, names)
	if len(bad) == 0 {
		return nil
	}
	var allowed []string
	for _, s := range lib.WithSubtag(subtag) {
		allowed = append(allowed, s.Name)
	}
	list := "none yet: tag skills in skills.yaml"
	if len(allowed) > 0 {
		list = strings.Join(allowed, ", ")
	}
	return fmt.Errorf("skills outside subtag %q: %s; allowed: %s", subtag, strings.Join(bad, ", "), list)
}

// WithSubtag lists the skills with a subtag, by name.
func (lib *Library) WithSubtag(subtag string) []Skill {
	var out []Skill
	for _, s := range lib.Skills {
		if slices.Contains(s.Subtags, subtag) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Search finds skills by tag (every subtag under it), subtag or text in the
// name or description; empty filters match everything.
func (lib *Library) Search(tag, subtag, text string) []Skill {
	text = strings.ToLower(text)
	var out []Skill
	for _, s := range lib.Skills {
		if subtag != "" && !slices.Contains(s.Subtags, subtag) {
			continue
		}
		if tag != "" {
			hit := false
			for _, st := range s.Subtags {
				if lib.TagOf(st) == tag {
					hit = true
				}
			}
			if !hit {
				continue
			}
		}
		if text != "" && !strings.Contains(strings.ToLower(s.Name+" "+s.Description), text) {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Read returns a skill's SKILL.md.
func (lib *Library) Read(name string) (string, error) {
	s, ok := lib.Skills[name]
	if !ok {
		return "", fmt.Errorf("no skill %q", name)
	}
	if p, ok := strings.CutPrefix(s.Path, "builtin:"); ok {
		b, err := builtin.ReadFile(p)
		return string(b), err
	}
	b, err := os.ReadFile(s.Path)
	return string(b), err
}
