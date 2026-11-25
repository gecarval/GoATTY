package window

import "sync"

// FontSize is a font size several windows share: a session's, so zooming
// in one window zooms every window that shows the session (task 2.6).
type FontSize struct {
	mu   sync.Mutex
	pt   float64
	def  float64
	subs []func()
}

// NewFontSize returns a shared font size starting at pt.
func NewFontSize(pt float64) *FontSize { return &FontSize{pt: pt, def: pt} }

// Get returns the size in points.
func (f *FontSize) Get() float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pt
}

// Set changes the size (at least 4 pt) and tells every window.
func (f *FontSize) Set(pt float64) {
	f.mu.Lock()
	f.pt = max(pt, 4)
	subs := append([]func(){}, f.subs...)
	f.mu.Unlock()
	for _, fn := range subs {
		fn()
	}
}

// Reset returns to the starting size.
func (f *FontSize) Reset() { f.Set(f.def) }

// subscribe calls fn after every change.
func (f *FontSize) subscribe(fn func()) {
	f.mu.Lock()
	f.subs = append(f.subs, fn)
	f.mu.Unlock()
}
