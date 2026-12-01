package config_test

import (
	"github.com/BurntSushi/toml"
	"github.com/gecarval/GoATTY/internal/config"

	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	if err := config.Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestMissingFileGivesDefaults(t *testing.T) {
	c, err := config.Load(filepath.Join(t.TempDir(), "none.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Font.Size != 11 || c.MCP.Listen != "127.0.0.1:7777" {
		t.Fatalf("defaults not applied: %+v", c.Font)
	}
}

// TestDocumentedExampleParses keeps DOCUMENTATION.md §12 and this package in
// step: the documented file must parse and equal the defaults.
func TestDocumentedExampleParses(t *testing.T) {
	doc, err := os.ReadFile("../../docs/DOCUMENTATION.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)```toml\n(# ~/.config/goatty/config.toml.*?)```").FindSubmatch(doc)
	if m == nil {
		t.Fatal("no config example in DOCUMENTATION.md")
	}
	c := config.Default()
	if err := config.Parse(c, string(m[1])); err != nil {
		t.Fatalf("documented config: %v", err)
	}
	d := config.Default()
	if c.Font != d.Font || c.Window != d.Window || c.Clipboard != d.Clipboard ||
		c.MCP != d.MCP || len(c.Keys) != len(d.Keys) || len(c.Agents) != len(d.Agents) {
		t.Fatal("documented config differs from the defaults")
	}
	for k, v := range d.Keys {
		if c.Keys[k] != v {
			t.Errorf("keys.%s = %q in the docs, %q in the code", k, c.Keys[k], v)
		}
	}
}

func TestUserValuesOverDefaults(t *testing.T) {
	c := config.Default()
	err := config.Parse(c, `
[font]
size = 14
[keys]
goatty_mod = "ctrl+alt"
help = ""
`)
	if err != nil {
		t.Fatal(err)
	}
	if c.Font.Size != 14 || c.Font.Family != "FiraCode Nerd Font Mono" {
		t.Fatalf("font = %+v", c.Font)
	}
	b := c.Bindings()
	if !b["help"].Off() {
		t.Fatal("help not turned off")
	}
	if b["copy"] != (config.Binding{Mods: config.Ctrl | config.Alt, Key: "c"}) {
		t.Fatalf("copy = %+v", b["copy"])
	}
	if b["font_bigger"] != (config.Binding{Mods: config.Ctrl | config.Alt, Key: "equal"}) {
		t.Fatalf("font_bigger = %+v", b["font_bigger"])
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"nope = 1", "unknown options: nope"},
		{"[keys]\nfly = \"ctrl+f\"", "keys.fly: no such shortcut"},
		{"[clipboard]\ntarget = \"x\"", "clipboard.target"},
		{"[mcp]\ntoken = \"a\"\ntoken_env = \"B\"", "at most one"},
		{"[mcp]\nlisten = \"0.0.0.0:7777\"", "set a token"},
		{"[transcripts]\nmax_size = \"lots\"", "max_size"},
		{"[colors]\nforeground = \"red\"", "colors.foreground"},
	} {
		err := config.Parse(config.Default(), tc.text)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: error %v, want %q", tc.text, err, tc.want)
		}
	}
	if err := config.Parse(config.Default(), "[mcp]\nlisten = \"0.0.0.0:7777\"\ntoken = \"x\""); err != nil {
		t.Errorf("token with a public listen address: %v", err)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"1MB": 1 << 20, "512KB": 512 << 10, "2048": 2048, "1.5MB": 3 << 19} {
		if got, err := config.ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestMCPToken(t *testing.T) {
	c := config.Default()
	t.Setenv("GOATTY_TEST_TOKEN", "abc")
	c.MCP.TokenEnv = "GOATTY_TEST_TOKEN"
	if tok, err := c.MCPToken(); err != nil || tok != "abc" {
		t.Fatalf("token_env: %q %v", tok, err)
	}
	f := filepath.Join(t.TempDir(), "key")
	os.WriteFile(f, []byte("from-file\n"), 0o600)
	c.MCP = config.MCP{Listen: c.MCP.Listen, TokenFile: f}
	if tok, err := c.MCPToken(); err != nil || tok != "from-file" {
		t.Fatalf("token_file: %q %v", tok, err)
	}
}

// docExample returns the config block of DOCUMENTATION.md §12.
func docExample(t *testing.T) string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/DOCUMENTATION.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)```toml\n(# ~/.config/goatty/config.toml.*?)```").FindSubmatch(doc)
	if m == nil {
		t.Fatal("no config example in DOCUMENTATION.md")
	}
	return string(m[1])
}

// TestExampleFileMatchesDocs keeps docs/config.example.toml and the guide's
// §12 the same text.
func TestExampleFileMatchesDocs(t *testing.T) {
	file, err := os.ReadFile("../../docs/config.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	if string(file) != docExample(t) {
		t.Fatal("docs/config.example.toml differs from DOCUMENTATION.md §12: copy one over the other")
	}
}

// TestExampleListsEveryOption fails when an option exists in the code but
// not in the documented example (the MCP token, documented as comments,
// excepted).
func TestExampleListsEveryOption(t *testing.T) {
	var buf strings.Builder
	if err := toml.NewEncoder(&buf).Encode(config.Default()); err != nil {
		t.Fatal(err)
	}
	var defaults, example map[string]any
	if _, err := toml.Decode(buf.String(), &defaults); err != nil {
		t.Fatal(err)
	}
	if _, err := toml.Decode(docExample(t), &example); err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, k := range keyPaths("", example) {
		have[k] = true
	}
	skip := map[string]bool{"mcp.token": true, "mcp.token_file": true, "mcp.token_env": true}
	for _, k := range keyPaths("", defaults) {
		if !have[k] && !skip[k] {
			t.Errorf("option %s is missing from the documented example", k)
		}
	}
}

// keyPaths flattens a decoded TOML document into dotted option names.
func keyPaths(prefix string, m map[string]any) []string {
	var out []string
	for k, v := range m {
		name := k
		if prefix != "" {
			name = prefix + "." + k
		}
		if sub, ok := v.(map[string]any); ok {
			out = append(out, keyPaths(name, sub)...)
			continue
		}
		out = append(out, name)
	}
	return out
}
