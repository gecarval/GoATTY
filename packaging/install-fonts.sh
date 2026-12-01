#!/bin/sh
# install-fonts.sh DIR: install the fonts GoATTY's default config asks for
# into DIR, for the ones fontconfig can't find yet. Run by `make install`.
#
#   FiraCode Nerd Font Mono  the terminal font ([font] family)
#   Noto Color Emoji         the colour emoji font ([font] emoji)
#
# A font that is already installed (by the system's packages or a previous
# run) is left alone. A failed download is reported but doesn't fail the
# install: GoATTY falls back to another monospace font. The download URLs can
# be overridden with GOATTY_FIRACODE_URL and GOATTY_EMOJI_URL.
set -u

dir=${1:?usage: install-fonts.sh DIR}
firacode_url=${GOATTY_FIRACODE_URL:-https://github.com/ryanoasis/nerd-fonts/releases/latest/download/FiraCode.tar.xz}
emoji_url=${GOATTY_EMOJI_URL:-https://raw.githubusercontent.com/googlefonts/noto-emoji/main/2D/fonts/NotoColorEmoji.ttf}

have() { fc-list -q "$1" 2>/dev/null; }

tmp=$(mktemp -d) || exit 1
trap 'rm -rf "$tmp"' EXIT
added=0

if have "FiraCode Nerd Font Mono"; then
	echo "fonts: FiraCode Nerd Font Mono is already installed"
elif curl -fsSL -o "$tmp/firacode.tar.xz" "$firacode_url" &&
	mkdir -p "$tmp/firacode" &&
	tar -xJf "$tmp/firacode.tar.xz" -C "$tmp/firacode" &&
	ls "$tmp"/firacode/FiraCodeNerdFontMono-*.ttf >/dev/null 2>&1; then
	# The archive holds three families; GoATTY uses the Mono one.
	mkdir -p "$dir" && cp "$tmp"/firacode/FiraCodeNerdFontMono-*.ttf "$dir"/ &&
		added=1 && echo "fonts: installed FiraCode Nerd Font Mono in $dir"
else
	echo "fonts: could not download FiraCode Nerd Font Mono; GoATTY will use another monospace font" >&2
fi

if have "Noto Color Emoji"; then
	echo "fonts: Noto Color Emoji is already installed"
elif curl -fsSL -o "$tmp/NotoColorEmoji.ttf" "$emoji_url"; then
	mkdir -p "$dir" && cp "$tmp/NotoColorEmoji.ttf" "$dir"/ &&
		added=1 && echo "fonts: installed Noto Color Emoji in $dir"
else
	echo "fonts: could not download Noto Color Emoji; emoji will show in black and white" >&2
fi

if [ "$added" = 1 ] && command -v fc-cache >/dev/null; then
	fc-cache -f "$dir" >/dev/null 2>&1 || true
fi
exit 0
