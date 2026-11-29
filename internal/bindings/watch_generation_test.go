package bindings

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
)

func TestIndexPushKeepsItsOriginalWatchGeneration(t *testing.T) {
	withWatchTiming(t, time.Hour, time.Hour, time.Hour)
	path := filepath.Join(t.TempDir(), "log.jsonl")
	initial := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n" +
		"{\"type\":\"token_usage_record\",\"payload\":{\"thread_token_usage\":{\"input_tokens\":1}}}\n"
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	pushes := make(chan TimelinePush, 4)
	app := NewAppWithStore(func(name string, data any) {
		if push, ok := data.(TimelinePush); name == "agentlens:timeline" && ok {
			pushes <- push
		}
	}, st)
	started, release := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() {
		releaseOnce.Do(func() { close(release) })
		_ = app.Close()
	})
	first, err := app.StartWatching(path)
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		app.mu.Lock()
		defer app.mu.Unlock()
		return app.watchHigh[path] > 0
	})
	var once sync.Once
	app.mu.Lock()
	old := *app.cached
	app.blockWrite = func() {
		once.Do(func() { close(started) })
		<-release
	}
	app.mu.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	app.enqueueSnapshot(path, old, info.Size(), info.ModTime(), true, first.Watch)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("old index job did not start")
	}
	updated := initial + "{\"type\":\"token_usage_record\",\"payload\":{\"thread_token_usage\":{\"input_tokens\":2}}}\n"
	if err := os.WriteFile(path, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := app.StartWatching(path)
	if err != nil {
		t.Fatal(err)
	}
	if first.Watch == second.Watch || second.Session.Usage.Input != 2 {
		t.Fatal("reopen did not produce a new watcher and view")
	}
	lastQueued := app.indexSeq.Load()
	releaseOnce.Do(func() { close(release) })
	waitUntil(t, func() bool {
		app.mu.Lock()
		defer app.mu.Unlock()
		return app.watchHigh[path] >= lastQueued
	})
	select {
	case push := <-pushes:
		t.Fatalf("obsolete watcher pushed into reopened session: %+v", push)
	default:
	}
	app.mu.Lock()
	current := *app.cached
	sequence := app.sequence
	app.mu.Unlock()
	if sequence != 0 {
		t.Fatalf("obsolete push consumed the new watch sequence: %d", sequence)
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	app.enqueueSnapshot(path, current, info.Size(), info.ModTime(), true, second.Watch)
	select {
	case push := <-pushes:
		if push.Watch != second.Watch || push.Sequence != 1 || push.Session == nil || push.Session.Usage.Input != 2 {
			t.Fatalf("current index push has wrong generation or view: %+v", push)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("current watcher did not receive its index push")
	}
}
