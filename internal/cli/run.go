// Package cli is the goatty command: its arguments, subcommands and the
// controller that wires a window to the server. cmd/goatty only calls Main.
package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/gecarval/GoaTTY/internal/config"
)

// Usage is `goatty --help`, word for word as in DOCUMENTATION.md §4.
const Usage = `GoATTY: a terminal emulator for running and managing coding agents.

Usage:
  goatty [options]
  goatty <command> [arguments]

Options:
  -a, --auto              open the most recently touched session that no
                          window shows; if every session is open, create one
                          and name it automatically
      --auto-with-naming  like --auto, but ask for a name when creating one
  -h, --help              show this help; goatty <command> --help for one command

Commands:
  new [name]              create a session (a shell) and open it
  attach <name>           open a session by name or id
  ls                      list sessions as a tree
  log <name>              print a session's transcript
      --sub <name>          a sub-session's transcript instead
      --tail <N>            only the last N entries
      --grep <pattern>      only the entries that match
  kill <name>             end a session and its sub-sessions
  server                  run the server in the foreground (for debugging)
  report-state <state>    for agent hooks: working, idle, blocked or done

With no options, goatty opens the session picker.
Set [resume] mode = "auto" in ~/.config/goatty/config.toml to make it act
like --auto.
`

// commandHelp is `goatty <command> --help`.
var commandHelp = map[string]string{
	"new":          "Usage: goatty new [name]\n\nCreate a session running your shell and open it. Without a name,\nGoATTY asks, with the next default (like C1) filled in.\n",
	"attach":       "Usage: goatty attach <name>\n\nOpen a session by name or id. Attaching to an orchestrator's session\nalso reopens its specialists' windows.\n",
	"ls":           "Usage: goatty ls\n\nList every session as a tree: ★ orchestrators, ◆ specialists,\n● sessions open in a window.\n",
	"log":          "Usage: goatty log <name> [--sub <name>] [--tail <N>] [--grep <pattern>]\n\nPrint a session's transcript.\n",
	"kill":         "Usage: goatty kill <name>\n\nEnd a session, everything running in it, and its sub-sessions.\n",
	"server":       "Usage: goatty server\n\nRun the server in the foreground, logging to the terminal.\n",
	"report-state": "Usage: goatty report-state <working|idle|blocked|done> [--agent NAME] [--session-id ID]\n\nFor agent hooks: tell GoATTY the state of the agent in this terminal.\nA hook's JSON on stdin (Claude Code's session_id) is read too.\n",
}

// errUsage marks a command-line mistake (exit code 2).
type errUsage string

func (e errUsage) Error() string { return string(e) }

// Main runs goatty with the process arguments and exits with its status:
// 2 for a command-line mistake, 1 for any other error.
func Main() {
	err := Run(os.Args[1:])
	var ue errUsage
	switch {
	case err == nil:
	case errors.As(err, &ue):
		fmt.Fprintln(os.Stderr, "goatty:", err)
		fmt.Fprintln(os.Stderr, "Run 'goatty --help' for usage.")
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "goatty:", err)
		os.Exit(1)
	}
}

func Run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "-h", "--help", "help":
			fmt.Print(Usage)
			return nil
		}
	}
	cfg, err := config.Load(config.Path())
	if err != nil {
		return err
	}
	if len(args) == 0 {
		if cfg.Resume.Mode == "auto" {
			return openWindow(cfg, mode{auto: true})
		}
		return openWindow(cfg, mode{})
	}
	cmd, rest := args[0], args[1:]
	if len(rest) > 0 && (rest[0] == "-h" || rest[0] == "--help") {
		if h, ok := commandHelp[cmd]; ok {
			fmt.Print(h)
			return nil
		}
	}
	switch cmd {
	case "-a", "--auto":
		return openWindow(cfg, mode{auto: true})
	case "--auto-with-naming":
		return openWindow(cfg, mode{auto: true, askName: true})
	case "new":
		if len(rest) > 1 {
			return errUsage("new takes at most one name")
		}
		m := mode{create: true, askName: true}
		if len(rest) == 1 {
			m.name, m.askName = rest[0], false
		}
		return openWindow(cfg, m)
	case "attach":
		name, sub, err := AttachArgs(rest)
		if err != nil {
			return err
		}
		return openWindow(cfg, mode{attach: name, sub: sub})
	case "ls":
		return cmdLs()
	case "kill":
		if len(rest) != 1 {
			return errUsage("kill needs one session name")
		}
		return cmdKill(rest[0])
	case "log":
		return cmdLog(rest)
	case "server":
		return cmdServer(cfg)
	case "report-state":
		return cmdReportState(rest)
	case "page": // GoATTY's under-construction page, for trying the window
		return openPage(cfg)
	}
	return errUsage(fmt.Sprintf("unknown command %q", cmd))
}

// AttachArgs reads `attach <name> [--sub <name>]`.
func AttachArgs(args []string) (name, sub string, err error) {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--sub" && i+1 < len(args):
			sub = args[i+1]
			i++
		case name == "" && len(a) > 0 && a[0] != '-':
			name = a
		default:
			return "", "", errUsage(fmt.Sprintf("attach: unexpected %q", a))
		}
	}
	if name == "" {
		return "", "", errUsage("attach needs a session name")
	}
	return name, sub, nil
}
