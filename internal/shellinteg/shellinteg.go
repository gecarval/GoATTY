// Package shellinteg makes the zsh and bash that GoaTTY starts print shell
// integration marks (OSC 133 "semantic prompt": A prompt, B input, C command
// runs, D;<exit> finished) and their folder (OSC 7), so transcripts know
// where each command and its output start and end (task 6.2).
//
// zsh also reports the exact command line through a private OSC, Number;
// bash's comes from the screen between its B and C marks.
//
// The user's own startup files still run: zsh through a ZDOTDIR whose files
// source the originals, bash through --rcfile sourcing ~/.bashrc.
package shellinteg

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
)

// Number is the private OSC that carries a command line: ESC ] 6767 ;
// cmd=<base64> BEL.
const Number = 6767

// DecodeCommand reads a private OSC body ("6767;cmd=<base64>").
func DecodeCommand(data []byte) (string, bool) {
	_, rest, ok := strings.Cut(string(data), ";")
	if !ok || !strings.HasPrefix(rest, "cmd=") {
		return "", false
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "cmd="))
	if err != nil {
		return "", false
	}
	return string(b), true
}

const zshHooks = `
# GoaTTY shell integration: OSC 133 marks and the command line.
__goatty_precmd() {
  local ret=$?
  if [[ -n $__goatty_ran ]]; then printf '\e]133;D;%s\a' $ret; fi
  __goatty_ran=
  printf '\e]7;file://%s%s\a' "${HOST:-localhost}" "$PWD"
  printf '\e]133;A\a'
  [[ $PS1 == *'133;B'* ]] || PS1="$PS1"$'%{\e]133;B\a%}'
}
__goatty_preexec() {
  __goatty_ran=1
  printf '\e]6767;cmd=%s\a' "$(printf '%s' "$1" | base64 | tr -d '\n')"
  printf '\e]133;C\a'
}
# A history file per GoaTTY session, so up-arrow in a resumed session shows
# its own commands.
if [[ -n $GOATTY_HISTFILE ]]; then
  HISTFILE=$GOATTY_HISTFILE
  (( SAVEHIST > 0 )) || SAVEHIST=10000
  (( HISTSIZE >= SAVEHIST )) || HISTSIZE=$SAVEHIST
  setopt inc_append_history
fi
# Commands that look like they carry a secret stay out of the history file.
__goatty_addhistory() {
  emulate -L zsh
  setopt extendedglob
  [[ $1 == (#i)*(token|secret|key|passw|credential|auth|cookie)[a-z0-9_]#=* ||
     $1 == (#i)*authorization:* || $1 == *://[^/[:space:]]#:[^/[:space:]]#@* ||
     $1 == (#i)*--(pass|token|secret)* ]] && return 1
  return 0
}
typeset -ga zshaddhistory_functions
zshaddhistory_functions+=(__goatty_addhistory)
typeset -ga precmd_functions preexec_functions
precmd_functions=(__goatty_precmd ${precmd_functions:#__goatty_precmd})
preexec_functions+=(__goatty_preexec)
`

// zshFile is one of GoaTTY's zsh startup files: it runs the user's own file
// of the same name from the user's ZDOTDIR, then comes back.
func zshFile(name string, last bool) string {
	s := `# GoaTTY: run your own ` + name + `, then GoaTTY's part.
__goatty_dir=$ZDOTDIR
ZDOTDIR=${__goatty_user_zdotdir:-${GOATTY_ORIG_ZDOTDIR:-$HOME}}
[[ -r $ZDOTDIR/` + name + ` ]] && source $ZDOTDIR/` + name + `
__goatty_user_zdotdir=$ZDOTDIR
ZDOTDIR=$__goatty_dir
`
	if last {
		s += zshHooks + `
ZDOTDIR=$__goatty_user_zdotdir
[[ -z $GOATTY_ORIG_ZDOTDIR ]] && [[ $ZDOTDIR == $HOME ]] && unset ZDOTDIR
unset __goatty_dir __goatty_user_zdotdir GOATTY_ORIG_ZDOTDIR
`
	}
	return s
}

const bashRC = `# GoaTTY shell integration: OSC 133 marks for bash.
[ -r ~/.bashrc ] && . ~/.bashrc
if [ -n "$GOATTY_HISTFILE" ]; then HISTFILE=$GOATTY_HISTFILE; fi
# Commands that look like they carry a secret stay out of the history file.
HISTIGNORE="${HISTIGNORE:+$HISTIGNORE:}*[Tt][Oo][Kk][Ee][Nn]*=*:*[Ss][Ee][Cc][Rr][Ee][Tt]*=*:*[Kk][Ee][Yy]*=*:*[Pp][Aa][Ss][Ss][Ww]*=*:*[Aa][Uu][Tt][Hh]*:*://*:*@*:*--pass*:*--token*:*--secret*"
__goatty_first() {
  __goatty_ret=$?
  [ -n "$GOATTY_HISTFILE" ] && history -a
  if [ -n "$__goatty_started" ]; then printf '\033]133;D;%s\007' "$__goatty_ret"; fi
  __goatty_started=1
  printf '\033]7;file://%s%s\007' "${HOSTNAME:-localhost}" "$PWD"
}
__goatty_last() {
  case "$PS1" in *'133;A'*) ;; *) PS1='\[\033]133;A\007\]'"$PS1"'\[\033]133;B\007\]' ;; esac
  return $__goatty_ret
}
PROMPT_COMMAND="__goatty_first${PROMPT_COMMAND:+;$PROMPT_COMMAND};__goatty_last"
PS0=$'\033]133;C\007'"${PS0:-}"
`

// Prepare writes the integration files into dir and returns how to start
// shell with them: its arguments and extra environment. Shells other than
// zsh and bash are left as they are.
func Prepare(dir string, argv []string) ([]string, []string, error) {
	if len(argv) == 0 {
		return argv, nil, nil
	}
	switch filepath.Base(argv[0]) {
	case "zsh":
		zd := filepath.Join(dir, "zsh")
		if err := os.MkdirAll(zd, 0o700); err != nil {
			return nil, nil, err
		}
		for _, f := range []struct {
			name string
			last bool
		}{{".zshenv", false}, {".zprofile", false}, {".zshrc", true}, {".zlogin", false}} {
			// .zlogin runs after .zshrc for login shells, from the user's own
			// ZDOTDIR by then; this copy only matters if it is ever reached.
			if err := os.WriteFile(filepath.Join(zd, f.name), []byte(zshFile(f.name, f.last)), 0o600); err != nil {
				return nil, nil, err
			}
		}
		env := []string{"ZDOTDIR=" + zd}
		if orig := os.Getenv("ZDOTDIR"); orig != "" {
			env = append(env, "GOATTY_ORIG_ZDOTDIR="+orig)
		}
		return argv, env, nil
	case "bash":
		if len(argv) > 1 {
			return argv, nil, nil // bash running a script or with its own options
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, nil, err
		}
		rc := filepath.Join(dir, "bashrc")
		if err := os.WriteFile(rc, []byte(bashRC), 0o600); err != nil {
			return nil, nil, err
		}
		return []string{argv[0], "--rcfile", rc, "-i"}, nil, nil
	}
	return argv, nil, nil
}
