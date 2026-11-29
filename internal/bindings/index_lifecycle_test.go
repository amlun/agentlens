package bindings

import (
	"runtime"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

func TestClearIndexCancelsSyncCursorCreation(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	app.openFn = func(path string) (model.Session, error) {
		return model.Session{Path: path, ID: "s", Agent: "codex"}, nil
	}
	t.Cleanup(func() { _ = app.Close() })
	// Race clear against cursor creation as well as parsing and commit. Reusing
	// the worker also verifies that cancellation does not prevent later scans.
	for i := 0; i < 100; i++ {
		app.scheduleIndexSync([]session.Summary{{
			Path: "/virtual/log.jsonl", ID: "s", Size: int64(i + 1), UpdatedAt: time.Now(),
		}})
		runtime.Gosched()
		if _, err := app.ClearIndex(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
		status, err := st.Status()
		if err != nil {
			t.Fatal(err)
		}
		if status.IndexedSessions != 0 {
			t.Fatalf("iteration %d: cancelled sync rewrote the cleared index: %+v", i, status)
		}
	}
}
