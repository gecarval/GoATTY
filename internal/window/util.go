package window

import (
	"image/color"
	"strconv"
	"sync"
	"time"
)

// throttle runs fn at most once per interval, and always after the last
// Kick: a burst of kicks gives one call now and one at the end.
type throttle struct {
	mu        sync.Mutex
	interval  time.Duration
	last      time.Time
	scheduled bool
	fn        func()
}

func NewThrottle(interval time.Duration, fn func()) *throttle {
	return &throttle{interval: interval, fn: fn}
}

// Kick asks for fn to run soon. Any goroutine.
func (t *throttle) Kick() {
	t.mu.Lock()
	if t.scheduled {
		t.mu.Unlock()
		return
	}
	wait := t.interval - time.Since(t.last)
	if wait <= 0 {
		t.last = time.Now()
		t.mu.Unlock()
		t.fn()
		return
	}
	t.scheduled = true
	t.mu.Unlock()
	time.AfterFunc(wait, func() {
		t.mu.Lock()
		t.scheduled = false
		t.last = time.Now()
		t.mu.Unlock()
		t.fn()
	})
}

// blend mixes a toward b by t (0 is a, 1 is b), opaque.
func blend(a, b color.NRGBA, t float32) color.NRGBA {
	mix := func(x, y uint8) uint8 { return uint8(float32(x)*(1-t) + float32(y)*t) }
	return color.NRGBA{R: mix(a.R, b.R), G: mix(a.G, b.G), B: mix(a.B, b.B), A: 0xff}
}

func itoa(n int) string { return strconv.Itoa(n) }

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
