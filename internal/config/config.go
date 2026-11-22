// Package config reads ~/.config/goatty/config.toml. Every option has a
// default (Default), and the file only needs the options a person changes.
// The options are exactly those in DOCUMENTATION.md §12.
package config

import (
	"errors"
	"fmt"
	"image/color"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the whole configuration.
type Config struct {
	Shell         string                 `toml:"shell"`
	SkillsChooser string                 `toml:"skills_chooser"`
	Font          Font                   `toml:"font"`
	Window        Window                 `toml:"window"`
	Colors        Colors                 `toml:"colors"`
	Keys          map[string]string      `toml:"keys"`
	Clipboard     Clipboard              `toml:"clipboard"`
	Resume        Resume                 `toml:"resume"`
	Notify        Notify                 `toml:"notify"`
	Orchestration Orchestration          `toml:"orchestration"`
	Specialists   Specialists            `toml:"specialists"`
	Skills        Skills                 `toml:"skills"`
	Transcripts   Transcripts            `toml:"transcripts"`
	MCP           MCP                    `toml:"mcp"`
	Agents        map[string]AgentConfig `toml:"agents"`
}

// Font is [font].
type Font struct {
	Family    string  `toml:"family"`
	Size      float64 `toml:"size"`
	Ligatures bool    `toml:"ligatures"`
	Emoji     string  `toml:"emoji"`
}

// Window is [window].
type Window struct {
	Padding         int    `toml:"padding"`
	ScrollbackLines int    `toml:"scrollback_lines"`
	CursorShape     string `toml:"cursor_shape"`
	CursorBlink     bool   `toml:"cursor_blink"`
	HelperSplit     string `toml:"helper_split"`
	MaxHelpers      int    `toml:"max_helpers"`
	SwapOnSwitch    bool   `toml:"swap_on_switch"`
}

// Colors is [colors].
type Colors struct {
	Foreground string   `toml:"foreground"`
	Background string   `toml:"background"`
	Cursor     string   `toml:"cursor"`
	Selection  string   `toml:"selection"`
	Palette    []string `toml:"palette"`
}

// Clipboard is [clipboard].
type Clipboard struct {
	CopyOnSelect          bool   `toml:"copy_on_select"`
	CopyKey               string `toml:"copy_key"`
	PasteKey              string `toml:"paste_key"`
	Target                string `toml:"target"`
	ConfirmMultilinePaste bool   `toml:"confirm_multiline_paste"`
}

// Resume is [resume].
type Resume struct {
	Mode            string   `toml:"mode"`
	RelaunchEditors []string `toml:"relaunch_editors"`
	TrustFolders    bool     `toml:"trust_folders"`
}

// Notify is [notify].
type Notify struct {
	On []string `toml:"on"`
}

// Orchestration is [orchestration].
type Orchestration struct {
	MaxOrchestrators int `toml:"max_orchestrators"`
	MaxSpecialists   int `toml:"max_specialists"`
}

// Specialists is [specialists].
type Specialists struct {
	Show  string `toml:"show"`  // "window" | "tabs" | "hidden"
	Trust string `toml:"trust"` // "auto" | "ask"
}

// Skills is [skills].
type Skills struct {
	Sources []string `toml:"sources"`
}

// Transcripts is [transcripts].
type Transcripts struct {
	MaxSize string `toml:"max_size"`
	Redact  Redact `toml:"redact"`
}

// Redact is [transcripts.redact].
type Redact struct {
	Enabled  bool     `toml:"enabled"`
	EnvNames []string `toml:"env_names"`
	Patterns []string `toml:"patterns"`
	Allow    []string `toml:"allow"`
}

// MCP is [mcp].
type MCP struct {
	Listen    string `toml:"listen"`
	Token     string `toml:"token"`
	TokenFile string `toml:"token_file"`
	TokenEnv  string `toml:"token_env"`
}

// AgentConfig is one [agents.<name>] table.
type AgentConfig struct {
	Command  string `toml:"command"`
	Resume   string `toml:"resume"`
	Continue string `toml:"continue"`
}

// DefaultKeys are the [keys] defaults.
var DefaultKeys = map[string]string{
	"goatty_mod":        "ctrl+shift",
	"scroll_line_up":    "goatty_mod+up",
	"scroll_line_down":  "goatty_mod+down",
	"scroll_page_up":    "goatty_mod+page_up",
	"scroll_page_down":  "goatty_mod+page_down",
	"scroll_top":        "goatty_mod+home",
	"scroll_bottom":     "goatty_mod+end",
	"font_bigger":       "goatty_mod+equal",
	"font_smaller":      "goatty_mod+minus",
	"font_reset":        "goatty_mod+backspace",
	"open_helper_pane":  "goatty_mod+enter",
	"close_helper_pane": "goatty_mod+w",
	"next_pane":         "goatty_mod+]",
	"previous_pane":     "goatty_mod+[",
	"session_picker":    "goatty_mod+s",
	"make_orchestrator": "goatty_mod+o",
	"help":              "goatty_mod+f1",
	"next_tab":          "goatty_mod+right",
	"previous_tab":      "goatty_mod+left",
}

// Default returns the configuration with every option at its default.
func Default() *Config {
	keys := make(map[string]string, len(DefaultKeys))
	for k, v := range DefaultKeys {
		keys[k] = v
	}
	return &Config{
		SkillsChooser: "orchestrator",
		Font:          Font{Family: "FiraCode Nerd Font Mono", Size: 11, Ligatures: true, Emoji: "Noto Color Emoji"},
		Window:        Window{Padding: 4, ScrollbackLines: 10000, CursorShape: "block", CursorBlink: true, HelperSplit: "auto", MaxHelpers: 1, SwapOnSwitch: true},
		Colors: Colors{
			Foreground: "#c5c8c6", Background: "#1d1f21", Cursor: "#c5c8c6", Selection: "#373b41",
			Palette: []string{
				"#1d1f21", "#cc6666", "#b5bd68", "#f0c674", "#81a2be", "#b294bb", "#8abeb7", "#c5c8c6",
				"#666666", "#d54e53", "#b9ca4a", "#e7c547", "#7aa6da", "#c397d8", "#70c0b1", "#eaeaea",
			},
		},
		Keys: keys,
		Clipboard: Clipboard{
			CopyOnSelect: true, CopyKey: "goatty_mod+c", PasteKey: "goatty_mod+v", Target: "clipboard",
		},
		Resume:        Resume{Mode: "manual", RelaunchEditors: []string{"nvim", "vim", "hx", "nano"}, TrustFolders: true},
		Specialists:   Specialists{Show: "window", Trust: "auto"},
		Notify:        Notify{On: []string{"blocked", "done"}},
		Skills:        Skills{Sources: []string{"goatty"}},
		Orchestration: Orchestration{},
		Transcripts: Transcripts{
			MaxSize: "1MB",
			Redact: Redact{
				Enabled: true,
				EnvNames: []string{"*TOKEN*", "*SECRET*", "*KEY*", "*PASSWORD*", "*PASSWD*",
					"*CREDENTIAL*", "*AUTH*", "*COOKIE*"},
			},
		},
		MCP: MCP{Listen: "127.0.0.1:7777"},
		Agents: map[string]AgentConfig{
			"claude":   {Command: "claude", Resume: "claude --resume {id}", Continue: "claude --continue"},
			"agy":      {Command: "agy", Resume: "agy --conversation {id}", Continue: "agy --continue"},
			"pi":       {Command: "pi", Resume: "pi --session {id}", Continue: "pi --continue"},
			"codex":    {Command: "codex", Resume: "codex resume {id}", Continue: "codex resume --last"},
			"opencode": {Command: "opencode", Resume: "opencode --session {id}", Continue: "opencode --continue"},
		},
	}
}

// Dir is GoaTTY's config folder: $XDG_CONFIG_HOME/goatty or ~/.config/goatty.
func Dir() string {
	if d := os.Getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "goatty")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "goatty")
}

// Path is the config file's path.
func Path() string { return filepath.Join(Dir(), "config.toml") }

// Load reads the config file at path over the defaults. A missing file gives
// the defaults.
func Load(path string) (*Config, error) {
	c := Default()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := Parse(c, string(data)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// Parse decodes TOML text over c and validates the result.
func Parse(c *Config, text string) error {
	userKeys := map[string]string{}
	keys := c.Keys
	c.Keys = userKeys
	md, err := toml.Decode(text, c)
	for k, v := range userKeys {
		keys[k] = v
	}
	c.Keys = keys
	if err != nil {
		return err
	}
	if und := md.Undecoded(); len(und) > 0 {
		names := make([]string, len(und))
		for i, k := range und {
			names[i] = k.String()
		}
		return fmt.Errorf("unknown options: %s", strings.Join(names, ", "))
	}
	return c.Validate()
}

// Validate checks values that TOML types can't.
func (c *Config) Validate() error {
	var errs []error
	oneOf := func(name, v string, ok ...string) {
		if !slices.Contains(ok, v) {
			errs = append(errs, fmt.Errorf("%s = %q: want one of %s", name, v, strings.Join(ok, ", ")))
		}
	}
	oneOf("skills_chooser", c.SkillsChooser, "orchestrator", "user")
	oneOf("window.cursor_shape", c.Window.CursorShape, "block", "beam", "underline")
	oneOf("clipboard.target", c.Clipboard.Target, "clipboard", "primary", "both")
	oneOf("resume.mode", c.Resume.Mode, "manual", "auto")
	oneOf("window.helper_split", c.Window.HelperSplit, "auto", "down", "right")
	oneOf("specialists.show", c.Specialists.Show, "window", "tabs", "hidden")
	oneOf("specialists.trust", c.Specialists.Trust, "auto", "ask")
	for _, s := range c.Notify.On {
		oneOf("notify.on", s, "working", "idle", "blocked", "done")
	}
	for _, s := range c.Skills.Sources {
		oneOf("skills.sources", s, "goatty", "claude-global", "claude-project")
	}
	if c.Font.Size <= 0 {
		errs = append(errs, fmt.Errorf("font.size = %v: must be above 0", c.Font.Size))
	}
	if c.Window.ScrollbackLines < 0 || c.Window.Padding < 0 || c.Window.MaxHelpers < 0 {
		errs = append(errs, errors.New("window.padding and window.scrollback_lines can't be negative"))
	}
	if c.Orchestration.MaxOrchestrators < 0 || c.Orchestration.MaxSpecialists < 0 {
		errs = append(errs, errors.New("orchestration limits can't be negative (0 = no limit)"))
	}
	for _, name := range []string{"foreground", "background", "cursor", "selection"} {
		v := map[string]string{"foreground": c.Colors.Foreground, "background": c.Colors.Background,
			"cursor": c.Colors.Cursor, "selection": c.Colors.Selection}[name]
		if _, err := ParseColor(v); err != nil {
			errs = append(errs, fmt.Errorf("colors.%s: %w", name, err))
		}
	}
	if len(c.Colors.Palette) != 16 {
		errs = append(errs, fmt.Errorf("colors.palette has %d colours, want 16", len(c.Colors.Palette)))
	}
	for i, v := range c.Colors.Palette {
		if _, err := ParseColor(v); err != nil {
			errs = append(errs, fmt.Errorf("colors.palette[%d]: %w", i, err))
		}
	}
	for name := range c.Keys {
		if _, ok := DefaultKeys[name]; !ok {
			errs = append(errs, fmt.Errorf("keys.%s: no such shortcut", name))
		}
	}
	if _, err := ParseMods(c.Keys["goatty_mod"]); err != nil {
		errs = append(errs, fmt.Errorf("keys.goatty_mod: %w", err))
	}
	for name, v := range c.Keys {
		if name == "goatty_mod" {
			continue
		}
		if _, err := c.Binding(v); err != nil {
			errs = append(errs, fmt.Errorf("keys.%s: %w", name, err))
		}
	}
	for name, v := range map[string]string{"clipboard.copy_key": c.Clipboard.CopyKey, "clipboard.paste_key": c.Clipboard.PasteKey} {
		if _, err := c.Binding(v); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
	}
	if _, err := ParseSize(c.Transcripts.MaxSize); err != nil {
		errs = append(errs, fmt.Errorf("transcripts.max_size: %w", err))
	}
	if err := c.MCP.validate(); err != nil {
		errs = append(errs, err)
	}
	for name, a := range c.Agents {
		if a.Command == "" {
			errs = append(errs, fmt.Errorf("agents.%s.command is empty", name))
		}
	}
	return errors.Join(errs...)
}

func (m MCP) validate() error {
	n := 0
	for _, v := range []string{m.Token, m.TokenFile, m.TokenEnv} {
		if v != "" {
			n++
		}
	}
	if n > 1 {
		return errors.New("mcp: set at most one of token, token_file and token_env")
	}
	host, _, err := net.SplitHostPort(m.Listen)
	if err != nil {
		return fmt.Errorf("mcp.listen = %q: %w", m.Listen, err)
	}
	if n == 0 && !IsLoopback(host) {
		return fmt.Errorf("mcp.listen = %q is not localhost: set a token", m.Listen)
	}
	return nil
}

// IsLoopback reports whether host names this machine only.
func IsLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// MCPToken returns the configured MCP token, or "" for none.
func (c *Config) MCPToken() (string, error) {
	switch {
	case c.MCP.Token != "":
		return c.MCP.Token, nil
	case c.MCP.TokenFile != "":
		data, err := os.ReadFile(ExpandHome(c.MCP.TokenFile))
		if err != nil {
			return "", fmt.Errorf("mcp.token_file: %w", err)
		}
		return strings.TrimSpace(string(data)), nil
	case c.MCP.TokenEnv != "":
		v := os.Getenv(c.MCP.TokenEnv)
		if v == "" {
			return "", fmt.Errorf("mcp.token_env: $%s is empty", c.MCP.TokenEnv)
		}
		return v, nil
	}
	return "", nil
}

// ExpandHome replaces a leading ~/ with the home folder.
func ExpandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}

// ParseSize reads sizes such as "1MB", "512KB" or "2048" (bytes).
func ParseSize(s string) (int64, error) {
	t := strings.ToUpper(strings.TrimSpace(s))
	mult := int64(1)
	for _, u := range []struct {
		suffix string
		mult   int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if strings.HasSuffix(t, u.suffix) {
			t, mult = strings.TrimSpace(strings.TrimSuffix(t, u.suffix)), u.mult
			break
		}
	}
	n, err := strconv.ParseFloat(t, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%q is not a size like \"1MB\"", s)
	}
	return int64(n * float64(mult)), nil
}

// ParseColor reads "#rrggbb" (or "#rgb").
func ParseColor(s string) (color.NRGBA, error) {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 || !strings.HasPrefix(s, "#") {
		return color.NRGBA{}, fmt.Errorf("%q is not a colour like \"#1d1f21\"", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("%q is not a colour like \"#1d1f21\"", s)
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}, nil
}

// RuntimeDir holds the socket: $XDG_RUNTIME_DIR/goatty, or a per-user folder
// in the temp dir.
func RuntimeDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "goatty")
	}
	return filepath.Join(os.TempDir(), "goatty-"+strconv.Itoa(os.Getuid()))
}

// SocketPath is the server's Unix socket; $GOATTY_SOCKET overrides it (each
// program GoaTTY starts has it set, so `goatty report-state` finds its server).
func SocketPath() string {
	if p := os.Getenv("GOATTY_SOCKET"); p != "" {
		return p
	}
	return filepath.Join(RuntimeDir(), "goatty.sock")
}

// StateDir holds sessions, transcripts and the server log:
// $XDG_STATE_HOME/goatty or ~/.local/state/goatty. $GOATTY_STATE_DIR
// overrides it.
func StateDir() string {
	if d := os.Getenv("GOATTY_STATE_DIR"); d != "" {
		return d
	}
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "goatty")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "goatty")
}
