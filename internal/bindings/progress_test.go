package bindings

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func TestProgressReuseRequiresSameEpochRevisionAndRules(t *testing.T) {
	app := NewApp(nil)
	defer app.Close()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"session_meta","payload":{"session_id":"s"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := model.Session{ID: "s", Agent: "codex", Path: path, CWD: "/repo", Position: &model.SourcePosition{Offset: 50, Line: 1}}
	app.cachedPath = path
	app.watchEpoch = 2
	_, job := app.prepareIndexAt(path, s, fileVersion{size: 50, mod: time.Now(), ok: true})
	job.watch = 2
	job.analysisRevision = 1
	app.rememberPrepared(job)
	before := app.indexCalls.Load()
	s.Coverage = model.Coverage{Records: 20, Ignored: 19}
	s.Position = &model.SourcePosition{Offset: 100, Line: 20}
	next := indexJob{path: path, loaded: s, watch: 2, analysisRevision: 1, size: 100, mod: time.Now(), hasVersion: true}
	if !app.reuseProgress(&next) || app.indexCalls.Load() != before || next.view.Coverage.Records != 20 || next.view.Summary.Size != 100 || next.progressBase == nil {
		t.Fatalf("progress reuse: %+v", next)
	}
	wrong := next
	wrong.analysisRevision = 2
	if app.reuseProgress(&wrong) {
		t.Fatal("semantic change reused analysis")
	}
	wrong = next
	wrong.watch = 3
	if app.reuseProgress(&wrong) {
		t.Fatal("new watcher generation reused analysis")
	}
	rules := app.rules()
	rule := rules[0]
	rule.Enabled = !rule.Enabled
	if _, err := app.store.SaveRule(rule); err != nil {
		t.Fatal(err)
	}
	wrong = next
	if app.reuseProgress(&wrong) {
		t.Fatal("new rule fingerprint reused analysis")
	}
}

func TestIgnoredAppendUpdatesProgressWithoutReanalysis(t *testing.T) {
	withWatchTiming(t, 10*time.Millisecond, 30*time.Millisecond, time.Second)
	path := filepath.Join(t.TempDir(), "s.jsonl")
	meta := `{"type":"session_meta","payload":{"session_id":"s","cwd":"/repo"}}` + "\n"
	if err := os.WriteFile(path, []byte(meta), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewApp(nil)
	defer app.Close()
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	// Wait for the initial index write before appending a progress-only record.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		facts, ok, err := app.store.SessionFacts(path)
		if err != nil {
			t.Fatal(err)
		}
		if ok && facts.Records == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	before := app.indexCalls.Load()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(`{"type":"event_msg","payload":{"type":"token_count"}}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	deadline = time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		facts, ok, err := app.store.SessionFacts(path)
		if err != nil {
			t.Fatal(err)
		}
		if ok && facts.Records == 2 && facts.Ignored == 1 {
			found = true
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !found {
		t.Fatal("ignored append progress was not committed")
	}
	if app.indexCalls.Load() != before {
		t.Fatalf("counter-only append recomputed analysis: %d -> %d", before, app.indexCalls.Load())
	}
	// Unknown types change evaluation coverage and must take the full path.
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`{"type":"future_record"}` + "\n")
	f.Close()
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && app.indexCalls.Load() == before {
		time.Sleep(5 * time.Millisecond)
	}
	if app.indexCalls.Load() == before {
		t.Fatal("unknown source record reused the old evaluation")
	}
}

func TestSemanticMetadataInvalidatesProgressReuse(t *testing.T) {
	base := model.Session{ID: "s", Agent: "codex", Path: "p", CWD: "/repo"}
	counters := base
	counters.Coverage.Records = 3
	counters.Coverage.Ignored = 2
	counters.Position = &model.SourcePosition{Offset: 100}
	if analysisInputsChanged(base, counters) {
		t.Fatal("counters treated as semantic input")
	}
	for _, change := range []func(*model.Session){
		func(s *model.Session) { s.Usage.Input++ }, func(s *model.Session) { s.Coverage.Unknown++ }, func(s *model.Session) { s.Turns = []model.Turn{{ID: "t", CWD: "/other"}} }, func(s *model.Session) { s.Warnings = []string{"warning"} }, func(s *model.Session) { s.CWD = "/other" },
	} {
		next := base
		change(&next)
		if !analysisInputsChanged(base, next) {
			t.Fatal("semantic mutation failed to invalidate")
		}
	}
}
