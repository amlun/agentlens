package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParentWatchSignalsAtomicReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	os.WriteFile(path, []byte("old\n"), 0600)
	hints, stop := FileHints(path)
	defer stop()
	if hints == nil {
		t.Skip("filesystem notifications unavailable; polling fallback remains")
	}
	replacement := path + ".new"
	os.WriteFile(replacement, []byte("new\n"), 0600)
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	select {
	case <-hints:
	case <-time.After(2 * time.Second):
		t.Fatal("replacement did not wake the consumer")
	}
	stop() // idempotent, waits for the event goroutine
}

func TestNotificationSetupFailureDoesNotBlockPolling(t *testing.T) {
	hints, stop := FileHints(filepath.Join(t.TempDir(), "missing", "s.jsonl"))
	stop()
	if hints != nil {
		t.Fatal("failed watcher did not expose disabled notification source")
	}
}
