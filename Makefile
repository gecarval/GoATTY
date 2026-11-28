# GoaTTY builds. Gio draws with OpenGL (EGL) or Vulkan: each build compiles
# in exactly one of them. With both compiled in, Gio on Wayland tries OpenGL
# first, so a Vulkan build has to leave OpenGL out.
#
# Every build also leaves Gio's X11 backend out (nox11): GoaTTY is
# Wayland-only, and without it the build needs no X11 development files
# (xkbcommon-x11, x11-xcb), so it works on machines where you can't install
# packages.

GO   ?= go
CMDS := ./cmd/goatty
TAGS := nox11

# make install: RENDERER picks the build (opengl or vulkan). PREFIX defaults
# to ~/.local, which needs no root; use PREFIX=/usr/local with sudo for a
# system install. DESTDIR stages files for a package.
RENDERER ?= opengl
PREFIX   ?= $(HOME)/.local
BINDIR   ?= $(PREFIX)/bin
MANDIR   ?= $(PREFIX)/share/man/man1
APPDIR   ?= $(PREFIX)/share/applications
ICONDIR  ?= $(PREFIX)/share/icons/hicolor/scalable/apps

.PHONY: all vulkan opengl check clean install install-vulkan install-opengl uninstall

all: vulkan opengl

# Vulkan only. Needs the vulkan-headers package.
vulkan:
	$(GO) build -tags noopengl,$(TAGS) -o bin/vulkan/ $(CMDS)

# OpenGL (EGL) only. Needs no Vulkan files.
opengl:
	$(GO) build -tags novulkan,$(TAGS) -o bin/opengl/ $(CMDS)

# The pre-PR gates from CONTRIBUTING.md, for both builds.
check:
	$(GO) build -tags $(TAGS) ./...
	$(GO) vet -tags noopengl,$(TAGS) ./...
	$(GO) vet -tags novulkan,$(TAGS) ./...
	test -z "$$(gofmt -l .)"
	$(GO) test -tags $(TAGS) -race -count=1 ./...
	$(GO) mod tidy && git diff --exit-code go.mod go.sum

clean:
	rm -rf bin

# Install one build: the binary, the man page, and the desktop entry with
# its icon (the entry runs the installed binary by its full path, so it
# works when BINDIR isn't on the launcher's PATH).
install:
	@case "$(RENDERER)" in opengl|vulkan) ;; \
	*) echo "RENDERER must be opengl or vulkan, not '$(RENDERER)'" >&2; exit 1 ;; esac
	$(MAKE) $(RENDERER)
	install -Dm755 bin/$(RENDERER)/goatty $(DESTDIR)$(BINDIR)/goatty
	install -Dm644 docs/goatty.1 $(DESTDIR)$(MANDIR)/goatty.1
	install -Dm644 packaging/goatty.svg $(DESTDIR)$(ICONDIR)/goatty.svg
	sed 's|^Exec=goatty|Exec=$(BINDIR)/goatty|' packaging/goatty.desktop \
		| install -Dm644 /dev/stdin $(DESTDIR)$(APPDIR)/goatty.desktop
	@echo "installed the $(RENDERER) build in $(DESTDIR)$(BINDIR)/goatty"

install-vulkan:
	$(MAKE) install RENDERER=vulkan

install-opengl:
	$(MAKE) install RENDERER=opengl

# Remove what install put there (with the same PREFIX).
uninstall:
	rm -f $(DESTDIR)$(BINDIR)/goatty $(DESTDIR)$(MANDIR)/goatty.1 \
		$(DESTDIR)$(APPDIR)/goatty.desktop $(DESTDIR)$(ICONDIR)/goatty.svg
