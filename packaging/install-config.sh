#!/bin/sh
# install-config.sh EXAMPLE DIR: give the user a config to edit. Run by
# `make install`.
#
# DIR/config.toml is written from EXAMPLE (docs/config.example.toml, which
# the tests keep equal to the built-in defaults) only when there is none: a
# config the user has is never touched. DIR/config.example.toml is always
# refreshed with the current defaults, so options added since the user's
# config was written are easy to find and copy over.
set -u

example=${1:?usage: install-config.sh EXAMPLE DIR}
dir=${2:?usage: install-config.sh EXAMPLE DIR}

if [ "$(id -u)" = 0 ]; then
	echo "config: running as root; your config goes in your own home: run make config as yourself"
	exit 0
fi
mkdir -p "$dir" || exit 1
cp "$example" "$dir/config.example.toml" || exit 1
chmod 644 "$dir/config.example.toml"
if [ -e "$dir/config.toml" ]; then
	echo "config: kept your $dir/config.toml; the current defaults are in $dir/config.example.toml"
else
	cp "$example" "$dir/config.toml" || exit 1
	chmod 644 "$dir/config.toml"
	echo "config: wrote the default config to $dir/config.toml"
fi
