# GoaTTY builds. Gio draws with OpenGL (EGL) or Vulkan: each build compiles
# in exactly one of them. With both compiled in, Gio on Wayland tries OpenGL
# first, so a Vulkan build has to leave OpenGL out.

GO   ?= go
CMDS := ./cmd/goatty

# make install: RENDERER picks the build (opengl or vulkan). PREFIX defaults
# to ~/.local, which needs no root; use PREFIX=/usr/local with sudo for a
# system install. DESTDIR stages files for a package.
RENDERER ?= opengl
PREFIX   ?= $(HOME)/.local
BINDIR   ?= $(PREFIX)/bin
MANDIR   ?= $(PREFIX)/share/man/man1

.PHONY: all vulkan opengl check clean install install-vulkan install-opengl uninstall

all: vulkan opengl

# Vulkan only. Needs the vulkan-headers package.
vulkan:
	$(GO) build -tags noopengl -o bin/vulkan/ $(CMDS)

# OpenGL (EGL) only. Needs no Vulkan files.
opengl:
	$(GO) build -tags novulkan -o bin/opengl/ $(CMDS)

# The pre-PR gates from CONTRIBUTING.md, for both builds.
check:
	$(GO) build ./...
	$(GO) vet -tags noopengl ./...
	$(GO) vet -tags novulkan ./...
	test -z "$$(gofmt -l .)"
	$(GO) test -race -count=1 ./...
	$(GO) mod tidy && git diff --exit-code go.mod go.sum

clean:
	rm -rf bin

# Install one build: the binary and the man page.
install:
	@case "$(RENDERER)" in opengl|vulkan) ;; \
	*) echo "RENDERER must be opengl or vulkan, not '$(RENDERER)'" >&2; exit 1 ;; esac
	$(MAKE) $(RENDERER)
	install -Dm755 bin/$(RENDERER)/goatty $(DESTDIR)$(BINDIR)/goatty
	install -Dm644 docs/goatty.1 $(DESTDIR)$(MANDIR)/goatty.1
	@echo "installed the $(RENDERER) build in $(DESTDIR)$(BINDIR)/goatty"

install-vulkan:
	$(MAKE) install RENDERER=vulkan

install-opengl:
	$(MAKE) install RENDERER=opengl

# Remove what install put there (with the same PREFIX).
uninstall:
	rm -f $(DESTDIR)$(BINDIR)/goatty $(DESTDIR)$(MANDIR)/goatty.1
