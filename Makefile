# GoATTY builds. Gio draws with OpenGL (EGL) or Vulkan: each build compiles
# in exactly one of them. With both compiled in, Gio on Wayland tries OpenGL
# first, so a Vulkan build has to leave OpenGL out.
#
# Every build also leaves Gio's X11 backend out (nox11): GoATTY is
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
FONTDIR  ?= $(PREFIX)/share/fonts/goatty
CONFDIR  ?= $(or $(XDG_CONFIG_HOME),$(HOME)/.config)/goatty

# NOFONTS=1 skips downloading the default fonts. A package build (DESTDIR
# set) skips it too: packages depend on the distribution's font packages.
NOFONTS  ?=

# The MCP server make install registers with Claude Code. Set
# MCP_TOKEN_FILE when [mcp] requires a token; NOMCP=1 skips registering.
# A package build (DESTDIR set) never registers: that is per user.
MCP_URL        ?= http://127.0.0.1:7777/mcp
MCP_TOKEN_FILE ?=
NOMCP          ?=

# Before building, packaging/install-deps.sh installs what the build and
# GoATTY need and the system lacks, with its package manager (asking for
# sudo only when something is missing). NODEPS=1 skips it, and so does a
# package build (DESTDIR set), whose package lists its own dependencies.
NODEPS ?=
DEPS    = if [ -z "$(DESTDIR)" ] && [ -z "$(NODEPS)" ]; then sh packaging/install-deps.sh $(1); fi

.PHONY: all deps vulkan opengl check clean install config fonts mcp install-vulkan install-opengl uninstall

# `make` alone builds OpenGL, like `make install`: it runs on the widest range
# of machines and needs no Vulkan files. `make vulkan` builds the other one.
all: opengl

# Vulkan only. Needs the vulkan-headers package.
vulkan:
	@$(call DEPS,vulkan)
	$(GO) build -tags noopengl,$(TAGS) -o bin/vulkan/ $(CMDS)

# OpenGL (EGL) only. Needs no Vulkan files.
opengl:
	@$(call DEPS,opengl)
	$(GO) build -tags novulkan,$(TAGS) -o bin/opengl/ $(CMDS)

# Only install the dependencies (RENDERER picks which build's).
deps:
	sh packaging/install-deps.sh $(RENDERER)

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

# Install one build: the binary, the man page, the desktop entry with its
# icon (the entry runs the installed binary by its full path, so it works
# when BINDIR isn't on the launcher's PATH), the default config when you
# have none, and the default fonts that fontconfig can't find yet; then
# register GoATTY's MCP server with Claude Code.
install:
	@case "$(RENDERER)" in opengl|vulkan) ;; \
	*) echo "RENDERER must be opengl or vulkan, not '$(RENDERER)'" >&2; exit 1 ;; esac
	$(MAKE) $(RENDERER)
	install -Dm755 bin/$(RENDERER)/goatty $(DESTDIR)$(BINDIR)/goatty
	install -Dm644 docs/goatty.1 $(DESTDIR)$(MANDIR)/goatty.1
	install -Dm644 packaging/goatty.svg $(DESTDIR)$(ICONDIR)/goatty.svg
	sed 's|^Exec=goatty|Exec=$(BINDIR)/goatty|' packaging/goatty.desktop \
		| install -Dm644 /dev/stdin $(DESTDIR)$(APPDIR)/goatty.desktop
	@if [ -z "$(DESTDIR)" ]; then sh packaging/install-config.sh docs/config.example.toml $(CONFDIR); fi
	@if [ -z "$(DESTDIR)" ] && [ -z "$(NOFONTS)" ]; then sh packaging/install-fonts.sh $(FONTDIR); fi
	@if [ -z "$(DESTDIR)" ] && [ -z "$(NOMCP)" ]; then sh packaging/register-mcp.sh add $(MCP_URL) $(MCP_TOKEN_FILE); fi
	@echo "installed the $(RENDERER) build in $(DESTDIR)$(BINDIR)/goatty"

# Only the config: ~/.config/goatty/config.toml when there is none, and
# config.example.toml with the current defaults beside it.
config:
	sh packaging/install-config.sh docs/config.example.toml $(CONFDIR)

# Only the fonts, for an existing install.
fonts:
	sh packaging/install-fonts.sh $(FONTDIR)

# Only register the MCP server with your agent, for an existing install.
mcp:
	sh packaging/register-mcp.sh add $(MCP_URL) $(MCP_TOKEN_FILE)

install-vulkan:
	$(MAKE) install RENDERER=vulkan

install-opengl:
	$(MAKE) install RENDERER=opengl

# Remove what install put there (with the same PREFIX).
uninstall:
	@if [ -z "$(DESTDIR)" ] && [ -z "$(NOMCP)" ]; then sh packaging/register-mcp.sh remove $(MCP_URL); fi
	rm -f $(DESTDIR)$(BINDIR)/goatty $(DESTDIR)$(MANDIR)/goatty.1 \
		$(DESTDIR)$(APPDIR)/goatty.desktop $(DESTDIR)$(ICONDIR)/goatty.svg
	rm -rf $(DESTDIR)$(FONTDIR)
	@# Your config.toml stays; only the reference copy install wrote goes.
	@if [ -z "$(DESTDIR)" ]; then rm -f $(CONFDIR)/config.example.toml; fi
