package skills

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watch calls onChange (debounced) when anything under the config folder's
// tags.yaml, skills.yaml, skills/ or specialists/ changes, or in the other
// skill sources, until ctx ends (hot reload, task 7.2).
func Watch(ctx context.Context, o Options, onChange func()) error {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	add := func(dir string) {
		_ = w.Add(dir)
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				_ = w.Add(filepath.Join(dir, e.Name()))
			}
		}
	}
	_ = w.Add(o.ConfigDir) // a missing config folder is just not watched
	add(filepath.Join(o.ConfigDir, "specialists"))
	for _, dir := range sourceDirs(o) {
		add(dir)
	}
	go func() {
		defer w.Close()
		var timer *time.Timer
		for {
			select {
			case ev, ok := <-w.Events:
				if !ok {
					return
				}
				if ev.Has(fsnotify.Create) {
					if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
						add(ev.Name)
					}
				}
				if timer != nil {
					timer.Stop()
				}
				timer = time.AfterFunc(200*time.Millisecond, onChange)
			case <-w.Errors:
			case <-ctx.Done():
				return
			}
		}
	}()
	return nil
}
