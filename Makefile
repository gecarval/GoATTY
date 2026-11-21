# GoaTTY builds. Gio draws with OpenGL (EGL) or Vulkan: each build compiles
# in exactly one of them. With both compiled in, Gio on Wayland tries OpenGL
# first, so a Vulkan build has to leave OpenGL out.

GO   ?= go
CMDS := ./cmd/goatty ./cmd/gio-spike

.PHONY: all vulkan opengl check clean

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
	$(GO) test -race ./...
	$(GO) mod tidy && git diff --exit-code go.mod go.sum

clean:
	rm -rf bin
