//go:build novulkan && !noopengl

package main

// renderer names the graphics backend compiled in: OpenGL (EGL) only.
const renderer = "opengl"
