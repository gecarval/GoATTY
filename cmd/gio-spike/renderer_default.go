//go:build !noopengl && !novulkan

package main

// renderer names the graphics backend compiled in. With both backends, Gio
// on Wayland tries OpenGL (EGL) first and falls back to Vulkan.
const renderer = "opengl, vulkan fallback"
