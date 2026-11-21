//go:build !noopengl && !novulkan

package window

// Renderer names the graphics backend this binary was built with. Gio on
// Wayland tries OpenGL (EGL) first and falls back to Vulkan.
const Renderer = "opengl, vulkan fallback"
