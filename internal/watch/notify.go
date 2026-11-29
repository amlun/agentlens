package watch

import (
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Notifications are hints only. Parent-directory watches survive atomic file
// replacement; callers keep polling to recover overflow, missed events and
// unsupported filesystems. No platform-specific API leaks into the parser.
func FileHints(path string) (<-chan struct{}, func()) {
	hints := make(chan struct{}, 1)
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, func() {}
	}
	if err = watcher.Add(filepath.Dir(path)); err != nil {
		watcher.Close()
		return nil, func() {}
	}
	done := make(chan struct{})
	signal := func() {
		select {
		case hints <- struct{}{}:
		default:
		}
	}
	go func() {
		defer close(done)
		var timer *time.Timer
		var timerC <-chan time.Time
		defer func() {
			if timer != nil {
				timer.Stop()
			}
		}()
		for {
			select {
			case <-timerC:
				signal()
				timerC = nil
			case event, ok := <-watcher.Events:
				if !ok {
					return
				}
				if filepath.Clean(event.Name) == filepath.Clean(path) {
					if timerC == nil {
						if timer == nil {
							timer = time.NewTimer(40 * time.Millisecond)
						} else {
							timer.Reset(40 * time.Millisecond)
						}
						timerC = timer.C
					}
				}
			case _, ok := <-watcher.Errors:
				if !ok {
					return
				}
				signal()
			}
		}
	}()
	var once sync.Once
	return hints, func() { once.Do(func() { watcher.Close(); <-done }) }
}
