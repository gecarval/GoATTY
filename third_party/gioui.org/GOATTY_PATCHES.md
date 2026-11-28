# GoaTTY's copy of Gio

This is Gio v0.10.3 (`gioui.org`, Unlicense OR MIT, see LICENSE), used through
a `replace` in GoaTTY's go.mod. It differs from upstream in one place only:

- `app/egl_wayland.go`: make the EGL context current before turning vsync
  off. Upstream turns it off with no context current, so the call is a no-op;
  eglSwapBuffers then waits for a frame callback that Hyprland doesn't send
  to hidden windows, and the window freezes ("Application Not Responding")
  until it is shown again.

Drop this copy and the `replace` once an upstream release has the fix.
