package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/gecarval/GoaTTY/internal/config"
	"github.com/gecarval/GoaTTY/internal/transcript"
)

// logCommand prints a transcript: goatty log <name> [--sub NAME] [--tail N]
// [--grep PATTERN] (task 6.4). It reads the file, so it works with the
// server stopped too.
func logCommand(args []string) error {
	var name, sub, grep string
	tail := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", errUsage("log: " + a + " needs a value")
			}
			i++
			return args[i], nil
		}
		var err error
		switch {
		case a == "--sub":
			sub, err = next()
		case a == "--grep":
			grep, err = next()
		case a == "--tail":
			var v string
			if v, err = next(); err == nil {
				if tail, err = strconv.Atoi(v); err != nil || tail < 0 {
					err = errUsage("log: --tail needs a number")
				}
			}
		case name == "" && len(a) > 0 && a[0] != '-':
			name = a
		default:
			err = errUsage(fmt.Sprintf("log: unexpected %q", a))
		}
		if err != nil {
			return err
		}
	}
	if name == "" {
		return errUsage("log needs a session name")
	}
	path := filepath.Join(config.StateDir(), "sessions", name)
	if sub != "" {
		path = filepath.Join(path, "subs", sub)
	}
	path = filepath.Join(path, "transcript.log")
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("no transcript for %s (%s)", name, path)
	}
	text, err := transcript.Show(path, tail, grep)
	if err != nil {
		return err
	}
	fmt.Print(text)
	return nil
}
