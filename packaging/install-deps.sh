#!/bin/sh
# install-deps.sh opengl|vulkan: install what building and running GoATTY
# needs and this machine lacks, with the system's package manager (pacman,
# apt, dnf or zypper). Run by `make` and `make install` before building.
#
# Everything is checked first; when nothing is missing it does nothing (and
# never asks for a password). Missing packages are installed in one command,
# through sudo unless run as root, and the package manager asks before it
# changes anything. It fails only when something the build needs is still
# missing; a missing runtime helper (clipboard, notifications, the font
# downloader's tools) only warns.
set -u

build=${1:-opengl}
case $build in
opengl | vulkan) ;;
*)
	echo "usage: install-deps.sh opengl|vulkan" >&2
	exit 2
	;;
esac

# The package manager, and what it calls each dependency.
pm=
for p in pacman apt-get dnf zypper; do
	if command -v "$p" >/dev/null 2>&1; then
		pm=$p
		break
	fi
done

# pkg NAME: the package that provides dependency NAME for $pm.
pkg() {
	case $pm:$1 in
	pacman:go) echo go ;;
	apt-get:go) echo golang-go ;;
	dnf:go) echo golang ;;
	zypper:go) echo go ;;
	*:gcc) echo gcc ;;
	pacman:pkgconf | zypper:pkgconf) echo pkgconf ;;
	apt-get:pkgconf) echo pkg-config ;;
	dnf:pkgconf) echo pkgconf-pkg-config ;;
	pacman:wayland) echo wayland ;;
	apt-get:wayland) echo libwayland-dev ;;
	dnf:wayland | zypper:wayland) echo wayland-devel ;;
	pacman:egl) echo libglvnd ;;
	apt-get:egl) echo libegl-dev ;;
	dnf:egl) echo libglvnd-devel ;;
	zypper:egl) echo Mesa-libEGL-devel ;;
	pacman:xkbcommon) echo libxkbcommon ;;
	apt-get:xkbcommon) echo libxkbcommon-dev ;;
	dnf:xkbcommon | zypper:xkbcommon) echo libxkbcommon-devel ;;
	apt-get:vulkan-headers) echo libvulkan-dev ;;
	*:vulkan-headers) echo vulkan-headers ;;
	apt-get:libnotify) echo libnotify-bin ;;
	zypper:libnotify) echo libnotify-tools ;;
	*:libnotify) echo libnotify ;;
	apt-get:xz) echo xz-utils ;;
	*) echo "$1" ;; # wl-clipboard, fontconfig, curl, tar, xz
	esac
}

need_build= # dependencies the build can't do without
need_run=   # helpers GoATTY uses while running
add_build() { case " $need_build " in *" $1 "*) ;; *) need_build="$need_build $1" ;; esac; }
add_run() { case " $need_run " in *" $1 "*) ;; *) need_run="$need_run $1" ;; esac; }
has() { command -v "$1" >/dev/null 2>&1; }
has_pc() { has pkg-config && pkg-config --exists "$1" 2>/dev/null; }

# Building: Go with cgo, pkg-config, and the C libraries Gio links.
has go || add_build go
has cc || has gcc || add_build gcc
has pkg-config || add_build pkgconf
for m in wayland-client wayland-cursor wayland-egl; do
	has_pc "$m" || add_build wayland
done
has_pc xkbcommon || add_build xkbcommon
if [ "$build" = opengl ]; then
	has_pc egl || add_build egl
else
	# vulkan.pc comes with the loader; the build needs the headers.
	printf '#include <vulkan/vulkan.h>\n' | cc -E - >/dev/null 2>&1 || add_build vulkan-headers
fi

# Running: the clipboard, notifications, font lookup, and the font
# installer's downloader.
has wl-copy || add_run wl-clipboard
has notify-send || add_run libnotify
has fc-match || add_run fontconfig
for c in curl tar xz; do
	has "$c" || add_run "$c"
done

if [ -z "$need_build$need_run" ]; then
	echo "deps: everything GoATTY needs is installed"
	exit 0
fi

pkgs=
for d in $need_build $need_run; do
	p=$(pkg "$d")
	case " $pkgs " in *" $p "*) ;; *) pkgs="$pkgs $p" ;; esac
done
pkgs=${pkgs# }

fail() {
	if [ -n "$need_build" ]; then
		echo "deps: the build needs:$need_build" >&2
		exit 1
	fi
	echo "deps: GoATTY works without them, minus the features they give" >&2
	exit 0
}

if [ -z "$pm" ]; then
	echo "deps: missing:$need_build$need_run; no pacman, apt, dnf or zypper here to install them" >&2
	fail
fi
case $pm in
pacman) set -- pacman -S --needed $pkgs ;;
apt-get) set -- apt-get install $pkgs ;;
dnf) set -- dnf install $pkgs ;;
zypper) set -- zypper install $pkgs ;;
esac
if [ "$(id -u)" != 0 ]; then
	if ! has sudo; then
		echo "deps: missing:$need_build$need_run; install them as root: $*" >&2
		fail
	fi
	set -- sudo "$@"
fi
echo "deps: installing $pkgs"
echo "+ $*"
if ! "$@"; then
	echo "deps: installing failed; run it yourself: $*" >&2
	fail
fi
exit 0
