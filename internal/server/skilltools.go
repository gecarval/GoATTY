package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/gecarval/GoATTY/internal/session"
	"github.com/gecarval/GoATTY/internal/skills"
)

// The skill tools: the library, hot reload, and what each caller may see
// (VISION §3.5, tasks 7.2–7.7).

// loadSkills (re)reads the skills library. Loop only.
func (s *Server) loadSkills() {
	home, _ := os.UserHomeDir()
	lib, err := skills.Load(skills.Options{ConfigDir: s.configDir, Sources: s.cfg.Skills.Sources, Home: home})
	if err != nil {
		s.log.Printf("skills: %v", err)
		if s.lib == nil {
			s.lib = &skills.Library{Skills: map[string]skills.Skill{}, Specialists: map[string]skills.Specialist{}}
		}
		return
	}
	for _, p := range lib.Problems {
		s.log.Printf("skills: %v", p)
	}
	s.lib = lib
}

// watchSkills reloads the library when its files change.
func (s *Server) watchSkills(ctx context.Context) {
	home, _ := os.UserHomeDir()
	o := skills.Options{ConfigDir: s.configDir, Sources: s.cfg.Skills.Sources, Home: home}
	if err := skills.Watch(ctx, o, func() { s.post(s.loadSkills) }); err != nil {
		s.log.Printf("skills watcher: %v", err)
	}
}

// SkillScope says which skills a caller may see.
type SkillScope struct {
	Kind   session.Kind
	Skills []string // a specialist's own skills
}

// scope returns the caller's skill scope.
func (s *Server) scope(ctx context.Context, callerKey string) (SkillScope, error) {
	if callerKey == "" {
		return SkillScope{Kind: session.Free}, nil
	}
	caller, err := s.ResolveCaller(ctx, callerKey)
	if err != nil {
		return SkillScope{}, err
	}
	var sc SkillScope
	err = s.ask(ctx, func() {
		if se := s.find(caller.SessionID); se != nil {
			sc = SkillScope{Kind: se.meta.Kind, Skills: slices.Clone(se.skills)}
		}
	})
	return sc, err
}

// SkillOut is a skill in list_skills and search_skills.
type SkillOut struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Subtags     []string `json:"subtags,omitempty"`
}

func toSkillOuts(ss []skills.Skill) []SkillOut {
	out := []SkillOut{}
	for _, s := range ss {
		out = append(out, SkillOut{Name: s.Name, Description: s.Description, Subtags: s.Subtags})
	}
	return out
}

// library returns the current skills library.
func (s *Server) library(ctx context.Context) (*skills.Library, error) {
	var lib *skills.Library
	err := s.ask(ctx, func() { lib = s.lib })
	return lib, err
}

// ListSkills: a specialist gets the skills it loaded; others the skills with
// subtag (the orchestration ones when no subtag is given) (task 7.7).
func (s *Server) ListSkills(ctx context.Context, callerKey, subtag string) ([]SkillOut, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return nil, err
	}
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	if sc.Kind == session.Specialist {
		var mine []skills.Skill
		for _, n := range sc.Skills {
			if sk, ok := lib.Skills[n]; ok {
				mine = append(mine, sk)
			}
		}
		return toSkillOuts(mine), nil
	}
	if subtag == "" {
		subtag = "orchestration"
	}
	return toSkillOuts(lib.WithSubtag(subtag)), nil
}

// ReadSkill returns a skill's SKILL.md when the caller may load it.
func (s *Server) ReadSkill(ctx context.Context, callerKey, name string) (string, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return "", err
	}
	if sc.Kind == session.Specialist && !slices.Contains(sc.Skills, name) {
		return "", fmt.Errorf("skill %q is not one of yours (%s)", name, strings.Join(sc.Skills, ", "))
	}
	lib, err := s.library(ctx)
	if err != nil {
		return "", err
	}
	return lib.Read(name)
}

// SearchSkills finds skills for orchestrators (and free agents).
func (s *Server) SearchSkills(ctx context.Context, callerKey, tag, subtag, text string) ([]SkillOut, error) {
	sc, err := s.scope(ctx, callerKey)
	if err != nil {
		return nil, err
	}
	if sc.Kind == session.Specialist {
		return nil, errors.New("specialists use list_skills: their skills are set when they start")
	}
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	return toSkillOuts(lib.Search(tag, subtag, text)), nil
}

// SpecialistOut is a profile in list_specialists.
type SpecialistOut struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Subtag      string   `json:"subtag"`
	Agent       string   `json:"agent"`
	Skills      []string `json:"default_skills"`
}

// ListSpecialists lists the specialist profiles.
func (s *Server) ListSpecialists(ctx context.Context) ([]SpecialistOut, error) {
	lib, err := s.library(ctx)
	if err != nil {
		return nil, err
	}
	out := []SpecialistOut{}
	for _, sp := range lib.Specialists {
		out = append(out, SpecialistOut{Name: sp.Name, Description: sp.Description, Subtag: sp.Subtag, Agent: sp.Agent, Skills: sp.Skills})
	}
	slices.SortFunc(out, func(a, b SpecialistOut) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}
