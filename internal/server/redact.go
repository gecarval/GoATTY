package server

import (
	"os"

	"github.com/gecarval/GoATTY/internal/redact"
)

// newRedactor builds the redactor from [transcripts.redact], knowing the
// server's environment (which every shell inherits) and the MCP token.
func (s *Server) newRedactor() {
	r, err := redact.New(redact.Options{
		Enabled:  s.cfg.Transcripts.Redact.Enabled,
		EnvNames: s.cfg.Transcripts.Redact.EnvNames,
		Patterns: s.cfg.Transcripts.Redact.Patterns,
		Allow:    s.cfg.Transcripts.Redact.Allow,
	})
	if err != nil {
		s.log.Printf("redaction: %v (using the defaults)", err)
		r, _ = redact.New(redact.Options{Enabled: true, EnvNames: s.cfg.Transcripts.Redact.EnvNames})
	}
	r.AddEnv(os.Environ())
	if s.mcpToken != "" {
		r.AddValue("GOATTY_MCP_TOKEN", s.mcpToken)
	}
	s.redactor = r
}

// redactText removes secrets from text that leaves the server (task 6.9).
func (s *Server) redactText(text string) string { return s.redactor.Redact(text) }

// learn remembers the secrets a command sets.
func (s *Server) learn(cmd string) { s.redactor.Learn(cmd) }
