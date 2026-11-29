package bindings

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/tail"
)

func TestOutcomeDTOIsAdditiveAndOwnsItsEvidence(t *testing.T) {
	code := int64(0)
	e := model.Event{Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", State: model.Succeeded, Outcome: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceExitCode, ExitCode: &code}}}
	view := eventDTO(e, previewLimit, model.NewPathResolver(model.Session{}))
	if view.Tool.Outcome == nil || view.Tool.Outcome.Kind != "execution" || view.Tool.Outcome.Phase != "finished" || !view.Tool.Outcome.Complete || view.Tool.Outcome.EvidenceKind != "exit_code" {
		t.Fatalf("normalized metadata missing: %+v", view.Tool)
	}
	*view.Tool.Outcome.ExitCode = 2
	if code != 0 {
		t.Fatal("DTO exposed mutable outcome evidence")
	}
	e.Tool.Outcome = nil
	legacy := eventDTO(e, previewLimit, model.NewPathResolver(model.Session{}))
	if legacy.Tool.State != "succeeded" || legacy.Tool.Outcome != nil {
		t.Fatalf("legacy DTO compatibility changed: %+v", legacy.Tool)
	}
}

func TestContinuationDetailsExposeTheProofChain(t *testing.T) {
	app := NewApp(nil)
	defer app.Close()
	path := "../testdata/codex/tool_result_compat.jsonl"
	page, err := app.GetTimeline(path, 0, 120)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := app.GetEvent(path, page.Events[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Tool.State != "succeeded" || detail.Tool.ResultLine != 5 || detail.Tool.Outcome.Execution.Phase != "running" {
		t.Fatalf("continuation metadata: %+v", detail.Tool)
	}
	if len(detail.EvidenceRawLines) != 2 || detail.EvidenceRawLines[0].Line != 3 || detail.EvidenceRawLines[1].Line != 4 {
		t.Fatalf("missing original running result or explicit wait input: %+v", detail.EvidenceRawLines)
	}
}

func TestResourceIdentitySurvivesContextChangesAndEveryTimelineProjection(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s","cwd":"/work"}}
{"type":"turn_context","payload":{"turn_id":"t","cwd":"/work/a"}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"a","changes":{"main.go":{"type":"update"}}}}}
{"type":"turn_context","payload":{"turn_id":"t","cwd":"/work/b"}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","id":"b","changes":{"main.go":{"type":"update"}}}}}
`
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	app := NewApp(nil)
	defer app.Close()
	page, err := app.GetTimeline(path, 0, 120)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Events) != 2 {
		t.Fatalf("events: %+v", page.Events)
	}
	a, b := page.Events[0], page.Events[1]
	if a.Tool.Paths[0].ResourceKey != "file:/work/a/main.go" || b.Tool.Paths[0].ResourceKey != "file:/work/b/main.go" {
		t.Fatalf("historical cwd lost in page: %+v %+v", a.Tool.Paths, b.Tool.Paths)
	}
	full, err := app.GetEvent(path, a.ID)
	if err != nil || full.Tool.Paths[0].ResourceKey != a.Tool.Paths[0].ResourceKey {
		t.Fatalf("detail identity differs: %+v %v", full, err)
	}
	around, err := app.GetTimelineAround(path, a.ID, 120)
	if err != nil || around.Events[0].Tool.Paths[0].ResourceKey != a.Tool.Paths[0].ResourceKey {
		t.Fatalf("around-page identity differs: %+v %v", around, err)
	}
	loaded, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := analyze.ComputeDigest(loaded)
	if len(d.Files) != 2 || d.Files[0].Writes != 1 || d.Files[1].Writes != 1 {
		t.Fatalf("cwd switch merged distinct files: %+v", d.Files)
	}
	if _, _, err := app.store.IndexOne(loaded, session.Summary{Path: path, CWD: "/work", UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	dash, err := app.store.QueryAnalytics("", 0)
	if err != nil || len(dash.Hotspots) != 2 {
		t.Fatalf("index differs from event identities: %+v %v", dash.Hotspots, err)
	}
	app.cachedPath = path
	app.watchEpoch = 1
	var pushed TimelinePush
	app.emit = func(_ string, data any) { pushed = data.(TimelinePush) }
	app.emitTimeline(path, loaded, tail.Result{}, loaded.Events, nil, 1)
	if len(pushed.Events) != 2 || pushed.Events[0].Tool.Paths[0].ResourceKey != a.Tool.Paths[0].ResourceKey {
		t.Fatalf("incremental identity differs: %+v", pushed.Events)
	}
}
