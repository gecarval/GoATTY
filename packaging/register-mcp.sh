#!/bin/sh
# register-mcp.sh add|remove URL [TOKEN_FILE]: add GoATTY's MCP server to
# the coding agents installed for this user, or remove it. Run by
# `make install` and `make uninstall`.
#
# Today that is Claude Code (`claude mcp add --scope user`), so every
# project's Claude sees GoATTY's tools. A server already named "goatty" is
# left as it is, so a registration made by hand (another URL, a token)
# survives a reinstall. With TOKEN_FILE, the server is added with an
# Authorization header holding the token from that file. Nothing here fails
# the install: an agent that isn't installed or refuses is reported.
set -u

action=${1:?usage: register-mcp.sh add|remove URL [TOKEN_FILE]}
url=${2:?usage: register-mcp.sh add|remove URL [TOKEN_FILE]}
token_file=${3:-}

if [ "$(id -u)" = 0 ]; then
	echo "mcp: running as root; register GoATTY's MCP server as your own user with: make mcp"
	exit 0
fi
if ! command -v claude >/dev/null 2>&1; then
	echo "mcp: Claude Code isn't installed; nothing to register (add $url to your agent's MCP settings)"
	exit 0
fi

registered() { claude mcp get goatty >/dev/null 2>&1; }

case $action in
add)
	if registered; then
		echo "mcp: Claude Code already has a 'goatty' MCP server; left as it is"
		exit 0
	fi
	if [ -n "$token_file" ]; then
		if [ ! -r "$token_file" ]; then
			echo "mcp: can't read the token file $token_file; not registering" >&2
			exit 0
		fi
		token=$(cat "$token_file")
		set -- -H "Authorization: Bearer $token"
	else
		set --
	fi
	if claude mcp add --scope user --transport http "$@" goatty "$url" >/dev/null 2>&1; then
		echo "mcp: added GoATTY's MCP server ($url) to Claude Code, for every project"
	else
		echo "mcp: Claude Code refused to add the server; add it by hand: claude mcp add --scope user --transport http goatty $url" >&2
	fi
	;;
remove)
	if registered && claude mcp remove goatty --scope user >/dev/null 2>&1; then
		echo "mcp: removed GoATTY's MCP server from Claude Code"
	fi
	;;
*)
	echo "usage: register-mcp.sh add|remove URL [TOKEN_FILE]" >&2
	exit 2
	;;
esac
exit 0
