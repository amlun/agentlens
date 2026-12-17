package bindings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/audit"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/i18n"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
)

func TestCurrentTurnCollectsPathsAndFailures(t *testing.T) {
	session := model.Session{
		Turns: []model.Turn{{ID: "t1", Status: "running", Model: "gpt"}},
		Events: []model.Event{
			{ID: "e1", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 3}, Tool: &model.ToolOperation{Name: "shell", State: model.Failed, StateEvidence: "exit_code 1", Paths: []model.PathTouch{{Path: "/tmp/a", Direction: model.PathWrite}}}},
			{ID: "e2", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 4}, Tool: &model.ToolOperation{Name: "shell", State: model.Succeeded, Paths: []model.PathTouch{{Path: "/tmp/a", Direction: model.PathWrite}, {Path: "/tmp/b", Direction: model.PathRead}}}},
		},
	}
	view := sessionView(session, SessionSummary{})
	if view.Current != "t1" || view.Summary.Activity != "started" {
		t.Fatalf("view: %+v", view.Summary)
	}
	if len(view.Turns) != 1 || view.Turns[0].Tools != 2 || view.Turns[0].Failed != 1 || len(view.Turns[0].Touches) != 2 {
		t.Fatalf("turn: %#v", view.Turns)
	}
	if len(view.Turns[0].Failures) != 1 || view.Turns[0].Failures[0].EventID != "e1" || view.Turns[0].Failures[0].Evidence != "exit_code 1" {
		t.Fatalf("failures: %#v", view.Turns[0].Failures)
	}
}

func TestSessionViewMapsReviewEvidencePerTurn(t *testing.T) {
	s := model.Session{
		Turns: []model.Turn{{ID: "task-a", Status: "completed", StartedAt: time.Unix(10, 0), EndedAt: time.Unix(20, 0)}, {ID: "task-b", Status: "completed"}},
		Events: []model.Event{
			{ID: "a-request", TurnID: "task-a", Type: model.UserMessage, Text: "Review the first task", Source: model.SourceReference{Line: 1}},
			{ID: "a-reply", TurnID: "task-a", Type: model.AssistantMessage, Text: "Completed the first task", Source: model.SourceReference{Line: 12}},
			{ID: "a-warning", TurnID: "task-a", Type: model.ParseWarning, Source: model.SourceReference{Line: 13}},
			{ID: "b-request", TurnID: "task-b", Type: model.UserMessage, Text: "Review the second task", Source: model.SourceReference{Line: 20}},
			{ID: "b-write", TurnID: "task-b", Type: model.ToolEvent, Source: model.SourceReference{Line: 21}, Tool: &model.ToolOperation{Name: "write_file", State: model.Succeeded, Paths: []model.PathTouch{{Path: "src/b.go", Direction: model.PathWrite}}}},
		},
	}
	for i := 0; i < 10; i++ {
		s.Events = append(s.Events, model.Event{
			ID: fmt.Sprintf("a-write-%d", i), TurnID: "task-a", Type: model.ToolEvent,
			Source: model.SourceReference{Line: uint64(i + 2)},
			Tool:   &model.ToolOperation{Name: "write_file", State: model.Succeeded, Paths: []model.PathTouch{{Path: fmt.Sprintf("src/a%d.go", i), Direction: model.PathWrite}}},
		})
	}
	want := analyze.ComputeTurnReviews(s)
	view := sessionView(s, SessionSummary{})
	if len(view.Turns) != len(want) {
		t.Fatalf("got %d turn DTOs, want %d", len(view.Turns), len(want))
	}
	for index, expected := range want {
		got := view.Turns[index]
		if got.ID != expected.TurnID || got.Review.Status != string(expected.Status) || got.Review.Summary != expected.Summary || got.Review.MessageCount != expected.MessageCount {
			t.Fatalf("turn %d review mismatch: got=%+v want=%+v", index, got, expected)
		}
		if got.ID == "task-a" && (got.Objective != "Review the first task" || got.Status != "completed" || got.StartedAt != formatTime(time.Unix(10, 0)) || got.EndedAt != formatTime(time.Unix(20, 0)) || got.Review.MessageCount != 2) {
			t.Fatalf("Turn metadata incomplete: %+v", got)
		}
		if len(got.Review.Checks) != len(expected.Checks) {
			t.Fatalf("turn %q checks=%d, want %d", got.ID, len(got.Review.Checks), len(expected.Checks))
		}
		for checkIndex, expectedCheck := range expected.Checks {
			gotCheck := got.Review.Checks[checkIndex]
			if gotCheck.ID != expectedCheck.ID || gotCheck.Status != string(expectedCheck.Status) || gotCheck.Title != expectedCheck.Title || gotCheck.Detail != expectedCheck.Detail {
				t.Fatalf("turn %q check %d mismatch: got=%+v want=%+v", got.ID, checkIndex, gotCheck, expectedCheck)
			}
			if gotCheck.EvidenceCount != expectedCheck.EvidenceCount {
				t.Fatalf("turn %q check %q evidence total=%d, want %d", got.ID, gotCheck.ID, gotCheck.EvidenceCount, expectedCheck.EvidenceCount)
			}
			if len(gotCheck.Evidence) > 8 {
				t.Fatalf("turn %q check %q exposed %d evidence items, want at most 8", got.ID, gotCheck.ID, len(gotCheck.Evidence))
			}
			if len(gotCheck.Evidence) != len(expectedCheck.Evidence) {
				t.Fatalf("turn %q check %q evidence count=%d, want %d", got.ID, gotCheck.ID, len(gotCheck.Evidence), len(expectedCheck.Evidence))
			}
			for evidenceIndex, expectedEvidence := range expectedCheck.Evidence {
				gotEvidence := gotCheck.Evidence[evidenceIndex]
				if gotEvidence.EventID != expectedEvidence.EventID || gotEvidence.Line != expectedEvidence.Line {
					t.Fatalf("turn %q check %q evidence mismatch: got=%+v want=%+v", got.ID, gotCheck.ID, gotEvidence, expectedEvidence)
				}
				if got.ID == "task-a" && strings.HasPrefix(gotEvidence.EventID, "b-") || got.ID == "task-b" && strings.HasPrefix(gotEvidence.EventID, "a-") {
					t.Fatalf("review evidence crossed turn boundary: turn=%q evidence=%q", got.ID, gotEvidence.EventID)
				}
			}
		}
	}
	changeCheck := view.Turns[0].Review.Checks[1]
	if changeCheck.ID != "changes" || changeCheck.EvidenceCount != 10 || len(changeCheck.Evidence) != 8 {
		t.Fatalf("expected 8 visible evidence items and total 10 for changes, got %+v", changeCheck)
	}
}

func TestTimelineTruncatesAndGetEventRestores(t *testing.T) {
	app := NewApp(nil)
	path := "../testdata/codex/runtime.jsonl"
	timeline, err := app.GetTimeline(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if timeline.SessionID != "runtime" || len(timeline.Events) == 0 {
		t.Fatalf("timeline: %+v", timeline)
	}
	var runtimeSeen, requestSeen bool
	for _, event := range timeline.Events {
		if event.Projection == "runtime" && strings.Contains(event.Tool.State, "failed") {
			runtimeSeen = true
		}
		if event.Tool != nil && (strings.Contains(event.Tool.Input, "secret") || strings.Contains(event.Tool.Output, "secret")) || strings.Contains(event.Text, "do not show") {
			t.Fatalf("hidden content in preview: %#v", event)
		}
	}
	view, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if view.Coverage.Unknown != 0 || len(view.Signals) == 0 || view.Usage.Basis != "thread_snapshot" {
		t.Fatalf("view: %+v", view)
	}
	full, err := app.GetEvent(path, timeline.Events[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if full.Truncated {
		t.Fatal("explicit event read should not stay truncated")
	}
	if !runtimeSeen && !requestSeen {
		for _, event := range timeline.Events {
			if event.Projection == "runtime" {
				runtimeSeen = true
			}
		}
	}
	if !runtimeSeen {
		t.Fatal("expected a runtime projection")
	}
}

func TestTimelinePagesFromTheLatestWindow(t *testing.T) {
	events := make([]Event, 0, 120)
	for i := 1; i <= 120; i++ {
		events = append(events, Event{ID: fmt.Sprintf("e%d", i), Sequence: uint64(i)})
	}
	latest := pageEvents("s", events, 0, 50)
	if len(latest.Events) != 50 || latest.Oldest != 71 || latest.Events[49].Sequence != 120 || !latest.HasOlder {
		t.Fatalf("latest: %+v", latest)
	}
	older := pageEvents("s", events, latest.Oldest, 50)
	if len(older.Events) != 50 || older.Oldest != 21 || older.Events[0].Sequence != 21 || !older.HasOlder {
		t.Fatalf("older: %+v", older)
	}
	rest := pageEvents("s", events, older.Oldest, 50)
	if rest.HasOlder || len(rest.Events) != 20 || rest.Events[0].Sequence != 1 {
		t.Fatalf("rest: %+v", rest)
	}
}

func TestStartWatchingThenStop(t *testing.T) {
	app := NewApp(nil)
	timeline, err := app.StartWatching("../testdata/codex/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(timeline.Events) == 0 {
		t.Fatal("expected events")
	}
	app.StopWatching()
	if _, err := app.GetSession(""); err == nil {
		t.Fatal("expected path validation error")
	}
}

func TestClipCountsRunes(t *testing.T) {
	got, clipped := clip("中文测试", 2)
	if got != "中文…" || !clipped {
		t.Fatalf("clip: %q %v", got, clipped)
	}
}

func TestGetEventIncludesRawSourceLinesOnlyOnDetailRead(t *testing.T) {
	app := NewApp(nil)
	path := "../testdata/codex/basic.jsonl"
	timeline, err := app.GetTimeline(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var pairedID string
	var callID, toolName string
	for _, ev := range timeline.Events {
		if ev.RawLine != "" || ev.ResultRawLine != "" {
			t.Fatalf("timeline list should omit raw lines: %+v", ev)
		}
		if ev.Tool != nil && ev.Tool.ResultLine > 0 {
			pairedID = ev.ID
			callID = ev.Tool.CallID
			toolName = ev.Tool.Name
		}
	}
	if pairedID == "" {
		t.Fatal("expected at least one paired tool event in basic.jsonl")
	}
	detail, err := app.GetEvent(path, pairedID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(strings.TrimSpace(detail.RawLine), "{") {
		t.Fatalf("expected JSONL rawLine, got %q", detail.RawLine)
	}
	if !strings.HasPrefix(strings.TrimSpace(detail.ResultRawLine), "{") {
		t.Fatalf("expected JSONL resultRawLine, got %q", detail.ResultRawLine)
	}
	if callID != "" {
		if !strings.Contains(detail.RawLine, callID) {
			t.Fatalf("rawLine should contain call_id %q, got %q", callID, detail.RawLine)
		}
	} else if toolName != "" && !strings.Contains(detail.RawLine, toolName) {
		t.Fatalf("rawLine should contain tool name %q, got %q", toolName, detail.RawLine)
	}
	if detail.Tool != nil && detail.Tool.CallID != "" {
		if !strings.Contains(detail.ResultRawLine, "output") && !strings.Contains(detail.ResultRawLine, detail.Tool.CallID) {
			t.Fatalf("resultRawLine should reference output or call id, got %q", detail.ResultRawLine)
		}
	} else if !strings.Contains(detail.ResultRawLine, "output") {
		t.Fatalf("resultRawLine should contain output payload, got %q", detail.ResultRawLine)
	}
	if detail.RawLine == detail.ResultRawLine {
		t.Fatal("rawLine and resultRawLine must be different source lines")
	}
}

func TestAroundTimelineCapsLargeSpanAndValidatesMissingEvent(t *testing.T) {
	events := make([]model.Event, 0, 700)
	targetIdx := 100
	targetID := "target"
	for i := 0; i < 700; i++ {
		id := fmt.Sprintf("e%d", i)
		if i == targetIdx {
			id = targetID
		}
		events = append(events, model.Event{ID: id, Sequence: uint64(i + 1)})
	}
	around, err := aroundTimeline(model.Session{ID: "big", Events: events}, targetID, 90)
	if err != nil {
		t.Fatal(err)
	}
	if !around.HasOlder {
		t.Fatal("expected HasOlder")
	}
	if !around.HasNewer {
		t.Fatal("capped window must report HasNewer")
	}
	if around.Oldest != events[90].Sequence {
		t.Fatalf("oldest: got %d want %d", around.Oldest, events[90].Sequence)
	}
	if len(around.Events) != 90 {
		t.Fatalf("window len: got %d want 90", len(around.Events))
	}
	if around.Events[10].ID != targetID {
		t.Fatalf("target offset: got %s want %s", around.Events[10].ID, targetID)
	}
	app := NewApp(nil)
	path := "../testdata/codex/basic.jsonl"
	if _, err := app.GetTimelineAround(path, "", 50); err == nil {
		t.Fatal("expected error for empty event id")
	}
	if _, err := app.GetTimelineAround(path, "missing-id", 50); err == nil {
		t.Fatal("expected error for missing event id")
	}
}

func TestGetTimelineAroundKeepsBoundedWindowAroundTarget(t *testing.T) {
	app := NewApp(nil)
	path := "../testdata/codex/runtime.jsonl"
	full, err := app.GetTimeline(path, 0, 300)
	if err != nil || len(full.Events) < 3 {
		t.Fatalf("full timeline: %+v %v", full, err)
	}
	targetID := full.Events[0].ID
	around, err := app.GetTimelineAround(path, targetID, 50)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, ev := range around.Events {
		if ev.ID == targetID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected target %s in around window", targetID)
	}
	if len(around.Events) > 80 {
		t.Fatalf("around window too large: %d", len(around.Events))
	}
}

func TestGetSessionPopulatesSummaryMetadataAndFirstEventID(t *testing.T) {
	app := NewApp(nil)
	view, err := app.GetSession("../testdata/codex/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if view.Summary.UpdatedAt == "" || view.Summary.Size <= 0 {
		t.Fatalf("summary stat fields: %+v", view.Summary)
	}
	if view.Summary.Freshness != "recent" && view.Summary.Freshness != "idle" {
		t.Fatalf("freshness: %q", view.Summary.Freshness)
	}
	if view.Summary.Activity != "ended" || view.Summary.Evidence != "task_complete" {
		t.Fatalf("lifecycle activity: %+v", view.Summary)
	}
	if len(view.Turns) == 0 || view.Turns[0].FirstEventID == "" {
		t.Fatalf("turn firstEventId: %+v", view.Turns)
	}
	page, err := app.GetTimeline("../testdata/codex/basic.jsonl", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range page.Events {
		if ev.TurnID == view.Turns[0].ID {
			if ev.ID != view.Turns[0].FirstEventID {
				t.Fatalf("firstEventId %s != first turn event %s", view.Turns[0].FirstEventID, ev.ID)
			}
			break
		}
	}
}

func TestSessionViewActivityFromLifecycleWithoutTurns(t *testing.T) {
	cases := map[string][2]string{
		"task_started":  {"started", "task_started"},
		"task_complete": {"ended", "task_complete"},
		"task_failed":   {"failed", "task_failed"},
		"task_ended":    {"ended", "task_ended"},
		"turn_aborted":  {"aborted", "turn_aborted"},
	}
	for text, want := range cases {
		view := sessionView(model.Session{Events: []model.Event{
			{ID: "a", Type: model.Lifecycle, Text: "task_started"},
			{ID: "b", Type: model.Lifecycle, Text: text},
		}}, SessionSummary{})
		if view.Summary.Activity != want[0] || view.Summary.Evidence != want[1] {
			t.Fatalf("%s: %+v", text, view.Summary)
		}
	}
}

func TestAroundTimelineHasNewerFalseWhenReachingLatest(t *testing.T) {
	events := make([]model.Event, 0, 50)
	for i := 0; i < 50; i++ {
		events = append(events, model.Event{ID: fmt.Sprintf("e%d", i), Sequence: uint64(i + 1)})
	}
	around, err := aroundTimeline(model.Session{ID: "small", Events: events}, "e20", 50)
	if err != nil {
		t.Fatal(err)
	}
	if around.HasNewer {
		t.Fatal("window reaching latest must not report HasNewer")
	}
}

func TestPageEventsHasNewerOnlyForOlderPages(t *testing.T) {
	events := make([]Event, 0, 20)
	for i := 1; i <= 20; i++ {
		events = append(events, Event{ID: fmt.Sprintf("e%d", i), Sequence: uint64(i)})
	}
	if pageEvents("s", events, 0, 5).HasNewer {
		t.Fatal("latest window has no newer events")
	}
	if !pageEvents("s", events, 10, 5).HasNewer {
		t.Fatal("older window has newer events")
	}
}

func TestClipMarksRawLineTruncation(t *testing.T) {
	long := strings.Repeat("x", maxRawLineRunes+5)
	if _, clipped := clip(long, maxRawLineRunes); !clipped {
		t.Fatal("expected clipped raw line")
	}
}

func depthSession() model.Session {
	home, _ := os.UserHomeDir()
	longCmd := "go test ./internal/bindings/... -run '" + strings.Repeat("X", 300) + "'"
	return model.Session{
		CWD:   "/synthetic/repo",
		Turns: []model.Turn{{ID: "t1", Status: "completed"}, {ID: "t2", Status: "running"}},
		Events: []model.Event{
			{ID: "dev", TurnID: "t1", Type: model.SystemMessage, Text: "developer policy"},
			{ID: "u1", TurnID: "t1", Type: model.UserMessage, Text: "  fix the\nrefund lock "},
			{ID: "e1", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 3}, Tool: &model.ToolOperation{Name: "shell", Input: `/bin/zsh -lc 'rg lock internal'`, State: model.Succeeded, Paths: []model.PathTouch{{Path: filepath.Join(home, "p", "a.go"), Direction: model.PathRead}}}},
			{ID: "e2", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 4}, Tool: &model.ToolOperation{Name: "file_change", State: model.Unknown, Paths: []model.PathTouch{{Path: filepath.Join(home, "p", "a.go"), Direction: model.PathWrite}}}},
			{ID: "e3", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 10}, Tool: &model.ToolOperation{Name: "shell", Input: `["/bin/zsh","-lc","` + longCmd + `"]`, State: model.Failed, StateEvidence: "exit_code 1"}},
			{ID: "u2", TurnID: "t2", Type: model.UserMessage, Text: "now add tests"},
			{ID: "e4", TurnID: "t2", Type: model.ToolEvent, Source: model.SourceReference{Line: 20}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Succeeded}},
			{ID: "e5", TurnID: "t2", Type: model.ToolEvent, Source: model.SourceReference{Line: 30}, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Failed}},
		},
	}
}

func TestSessionViewDigestPhasesAndObjectives(t *testing.T) {
	view := sessionView(depthSession(), SessionSummary{})
	d := view.Digest
	if d.Objective != "fix the refund lock" || view.Summary.Objective != "fix the refund lock" {
		t.Fatalf("objective: digest=%q summary=%q", d.Objective, view.Summary.Objective)
	}
	if d.TotalTools != 5 || d.Phases != (PhaseCounts{Explore: 1, Mutate: 1, Verify: 3}) {
		t.Fatalf("totals: %+v", d)
	}
	if d.FilesModified != 1 || d.FilesRead != 0 || d.VerifyRuns != 3 || d.VerifyPassed != 1 {
		t.Fatalf("counts: %+v", d)
	}
	if d.ResolvedFailures != 1 || d.UnresolvedFailures != 1 || len(d.Failures) != 2 {
		t.Fatalf("failures: %+v", d.Failures)
	}
	first := d.Failures[0]
	if !first.Resolved || first.ResolvedByEventID != "e4" || first.ResolvedLine != 20 || first.TurnIndex != 1 || first.TurnID != "t1" || first.EventID != "e3" {
		t.Fatalf("first: %+v", first)
	}
	if strings.Contains(first.Command, "zsh") || !strings.HasPrefix(first.Command, "go test ./internal/bindings/...") || len([]rune(first.Command)) > 161 {
		t.Fatalf("command not stripped/clipped: %q", first.Command)
	}
	if d.Failures[1].Resolved || d.Failures[1].Line != 30 {
		t.Fatalf("second: %+v", d.Failures[1])
	}
	if len(d.Files) != 1 || d.Files[0].Path != "~"+string(filepath.Separator)+filepath.Join("p", "a.go") || d.Files[0].Writes != 1 || d.Files[0].Reads != 1 || d.Files[0].LastEventID != "e2" {
		t.Fatalf("files: %+v", d.Files)
	}
	if len(view.Turns) != 2 {
		t.Fatalf("turns: %+v", view.Turns)
	}
	t1, t2 := view.Turns[0], view.Turns[1]
	if t1.Objective != "fix the refund lock" || t1.Phases != (PhaseCounts{Explore: 1, Mutate: 1, Verify: 1}) {
		t.Fatalf("t1: %+v", t1)
	}
	if t2.Objective != "now add tests" || t2.Phases != (PhaseCounts{Verify: 2}) || t2.Tools != 2 {
		t.Fatalf("t2: %+v", t2)
	}
	// Turn phases must sum to the same tool count the turn already reports.
	if sum := t1.Phases.Explore + t1.Phases.Mutate + t1.Phases.Verify + t1.Phases.Git + t1.Phases.Other; sum != t1.Tools {
		t.Fatalf("phases %d != tools %d", sum, t1.Tools)
	}
}

func TestSessionViewKeepsExplicitSummaryObjective(t *testing.T) {
	view := sessionView(depthSession(), SessionSummary{Objective: "from head"})
	if view.Summary.Objective != "from head" {
		t.Fatalf("objective: %q", view.Summary.Objective)
	}
}

func TestEventDTOCategory(t *testing.T) {
	for input, want := range map[string]string{"go test ./...": "verify", "ls": "explore", "git commit -m x": "git", "rm a": "mutate", "python x.py": "other"} {
		got := eventDTO(model.Event{Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: input}}, previewLimit, model.NewPathResolver(model.Session{}))
		if got.Tool.Category != want {
			t.Errorf("%s: %q want %q", input, got.Tool.Category, want)
		}
	}
	if got := eventDTO(model.Event{Type: model.ToolEvent, Tool: &model.ToolOperation{CallID: "c", Output: "x"}}, previewLimit, model.NewPathResolver(model.Session{})); got.Tool.Category != "" {
		t.Fatalf("nameless tool result must have no category: %q", got.Tool.Category)
	}
	if got := eventDTO(model.Event{Type: model.UserMessage, Text: "hi"}, previewLimit, model.NewPathResolver(model.Session{})); got.Tool != nil {
		t.Fatalf("non-tool event: %+v", got)
	}
	if got := eventDTO(model.Event{Agent: "cursor", Type: model.UserMessage, Text: "hi"}, previewLimit, model.NewPathResolver(model.Session{})); got.Agent != "cursor" {
		t.Fatalf("event source was dropped from DTO: %q", got.Agent)
	}
}

func TestDepthFieldsOverTheWire(t *testing.T) {
	app := NewApp(nil)
	path := "../testdata/codex/runtime.jsonl"
	view, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if view.Summary.Objective != "read the notes" || view.Digest.Objective != "read the notes" {
		t.Fatalf("objective: %+v", view.Summary)
	}
	if view.Digest.TotalTools == 0 || view.Digest.Phases.Mutate == 0 || view.Digest.FilesModified == 0 {
		t.Fatalf("digest: %+v", view.Digest)
	}
	page, err := app.GetTimeline(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var categorized bool
	for _, ev := range page.Events {
		if ev.Tool != nil && ev.Tool.Name != "" {
			if ev.Tool.Category == "" {
				t.Fatalf("missing category: %+v", ev.Tool)
			}
			categorized = true
		}
	}
	if !categorized {
		t.Fatal("expected categorized tools")
	}
	raw, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"digest":`, `"objective":`, `"totalTools":`, `"phases":{"explore":`, `"filesModified":`, `"filesRead":`, `"verifyRuns":`, `"verifyPassed":`, `"unresolvedFailures":`, `"resolvedFailures":`, `"lastEventId":`, `"lastLine":`} {
		if !strings.Contains(string(raw), key) {
			t.Errorf("missing %s in %s", key, raw)
		}
	}
	list, err := json.Marshal(page.Events)
	if err != nil || !strings.Contains(string(list), `"category":"`) {
		t.Fatalf("category json: %v %s", err, list)
	}
}

// governanceApp isolates HOME with one discoverable Codex session and returns
// an App backed by a temporary file store.
func governanceApp(t *testing.T) (*App, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "sessions", "2026", "11", "13")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/codex/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	touch := fmt.Sprintf(`{"timestamp":"2026-11-13T00:00:13Z","type":"response_item","payload":{"type":"function_call","name":"apply_patch","call_id":"call-9","arguments":{"path":%q}}}`+"\n",
		filepath.Join(home, "proj", "main.go"))
	data = append(data, []byte(touch)...)
	path := filepath.Join(dir, "rollout-basic.jsonl")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(t.TempDir(), "index.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() { app.Close() })
	return app, path, dbPath
}

func TestNewAppWithNilEmitUsesInMemoryStore(t *testing.T) {
	app := NewApp(nil)
	defer app.Close()
	status, err := app.GetStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status.DBPath != ":memory:" {
		t.Fatalf("unit-test app must not touch the real index: %q", status.DBPath)
	}
}

func waitIndexed(t *testing.T, app *App, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, err := app.GetStoreStatus()
		if err == nil && status.IndexedSessions >= want && status.TotalFindings >= 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("index not ready: %+v %v", status, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestListSessionsPopulatesRiskAndPersists(t *testing.T) {
	app, path, dbPath := governanceApp(t)
	list, err := app.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].Path != path {
		t.Fatalf("sessions: %+v", list.Sessions)
	}
	// Risk badges arrive after the background index finishes; list itself must not wait.
	waitIndexed(t, app, 1)
	list, err = app.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	row := list.Sessions[0]
	if row.RiskLevel != "p0" || row.FindingCount < 1 {
		t.Fatalf("risk fields: %+v", row)
	}
	status, err := app.GetStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status.IndexedSessions != 1 || status.TotalFindings < 1 {
		t.Fatalf("status: %+v", status)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	app2 := NewAppWithStore(nil, reopened)
	defer app2.Close()
	status, err = app2.GetStoreStatus()
	if err != nil || status.IndexedSessions != 1 {
		t.Fatalf("persisted status: %+v %v", status, err)
	}
}

func TestListSessionsReturnsBeforeSlowIndex(t *testing.T) {
	app, path, _ := governanceApp(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	app.openFn = func(p string) (model.Session, error) {
		once.Do(func() { close(started) })
		<-release
		return session.Open(p)
	}
	begin := time.Now()
	list, err := app.ListSessions()
	elapsed := time.Since(begin)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed > 200*time.Millisecond {
		t.Fatalf("ListSessions blocked on index for %s", elapsed)
	}
	if len(list.Sessions) != 1 || list.Sessions[0].Path != path {
		t.Fatalf("sessions: %+v", list.Sessions)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("background index never started")
	}
	close(release)
	waitIndexed(t, app, 1)
}

func TestGetSessionIncludesRiskEvaluation(t *testing.T) {
	app, path, _ := governanceApp(t)
	view, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if view.Risk.RiskLevel != "p0" || view.Risk.FindingCount < 1 || len(view.Risk.Findings) == 0 {
		t.Fatalf("risk: %+v", view.Risk)
	}
	if view.Summary.RiskLevel != "p0" || view.Summary.FindingCount != view.Risk.FindingCount {
		t.Fatalf("summary risk: %+v", view.Summary)
	}
	raw, _ := json.Marshal(view)
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if _, ok := wire["risk"]; !ok {
		t.Fatalf("missing risk on the wire: %s", raw)
	}
	status, _ := app.GetStoreStatus()
	if status.IndexedSessions != 1 {
		t.Fatalf("GetSession must index the opened session: %+v", status)
	}
}

func TestGuardrailRulesCRUDAndReindexOfActiveSession(t *testing.T) {
	app, path, _ := governanceApp(t)
	rules, err := app.ListGuardrailRules()
	if err != nil || len(rules) != len(guardrails.DefaultRules()) {
		t.Fatalf("rules: %d %v", len(rules), err)
	}
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	defer app.StopWatching()
	for _, rule := range rules {
		if rule.ID == guardrails.RuleSensitiveCredentials {
			rule.Enabled = false
			if _, err := app.SaveGuardrailRule(rule); err != nil {
				t.Fatal(err)
			}
		}
	}
	view, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if view.Risk.RiskLevel == "p0" {
		t.Fatalf("disabled rule must not raise p0: %+v", view.Risk)
	}
	custom, err := app.SaveGuardrailRule(guardrails.Rule{
		Name: "no pwd", Severity: "p1", Enabled: true, Target: "command_regex", Pattern: `^pwd$`,
	})
	if err != nil {
		t.Fatal(err)
	}
	var customID string
	for _, rule := range custom {
		if !rule.BuiltIn {
			customID = rule.ID
		}
	}
	if customID == "" {
		t.Fatalf("custom rule not saved: %+v", custom)
	}
	view, _ = app.GetSession(path)
	if view.Risk.RiskLevel != "p1" {
		t.Fatalf("custom rule should raise p1: %+v", view.Risk)
	}
	if _, err := app.SaveGuardrailRule(guardrails.Rule{Name: "bad", Severity: "p1", Enabled: true, Target: "command_regex", Pattern: "("}); err == nil {
		t.Fatal("expected invalid regex error")
	}
	after, err := app.DeleteGuardrailRule(customID)
	if err != nil || len(after) != len(guardrails.DefaultRules()) {
		t.Fatalf("delete: %d %v", len(after), err)
	}
	reset, err := app.ResetGuardrailRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range reset {
		if !rule.Enabled {
			t.Fatalf("reset must re-enable defaults: %+v", rule)
		}
	}
	view, _ = app.GetSession(path)
	if view.Risk.RiskLevel != "p0" {
		t.Fatalf("after reset: %+v", view.Risk)
	}
}

func TestGetAnalyticsPreservesRequestedProjectFilter(t *testing.T) {
	app, path, _ := governanceApp(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	cwd := filepath.Join(home, "proj")
	sums := []session.Summary{{ID: "basic", Path: path, CWD: cwd, UpdatedAt: time.Now()}}
	if _, err := app.store.SyncSessions(sums, func(p string) (model.Session, error) {
		loaded, err := session.Open(p)
		loaded.CWD = cwd
		return loaded, err
	}); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"~/proj", cwd, "~/proj"} {
		dash, err := app.GetAnalytics(project, 7)
		if err != nil {
			t.Fatal(err)
		}
		if dash.ProjectFilter != project || dash.DaysFilter != 7 || dash.TotalSessions != 1 {
			t.Fatalf("filter %q did not round trip with matching data: %+v", project, dash)
		}
	}
	raw, err := app.store.QueryAnalytics(cwd, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw.Projects) != 1 || raw.Projects[0].CWD != cwd {
		t.Fatalf("display abbreviation leaked into raw analytics: %+v", raw.Projects)
	}
}

func TestDigestDTOBoundsPresentationWithoutTruncatingFacts(t *testing.T) {
	d := analyze.Digest{FilesModified: 130, UnresolvedFailures: 120}
	for i := 0; i < 130; i++ {
		d.Files = append(d.Files, analyze.FileImpact{Path: fmt.Sprint(i)})
	}
	for i := 0; i < 120; i++ {
		d.Failures = append(d.Failures, analyze.FailureDiagnostic{EventID: fmt.Sprint(i)})
	}
	view := digestDTO(d)
	if len(view.Files) != 80 || len(view.Failures) != 100 || !view.FilesTruncated || !view.FailuresTruncated || view.FilesModified != 130 || view.UnresolvedFailures != 120 {
		t.Fatalf("bad bounded presentation: %+v", view)
	}
	if len(d.Files) != 130 || len(d.Failures) != 120 {
		t.Fatal("DTO conversion mutated complete facts")
	}
}

func TestGetAnalyticsSyncsAndAbbreviatesPaths(t *testing.T) {
	app, path, _ := governanceApp(t)
	home, _ := os.UserHomeDir()
	listed, err := session.List("", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.store.SyncSessions(listed.Sessions, session.Open); err != nil {
		t.Fatal(err)
	}
	dash, err := app.GetAnalytics("", 0)
	if err != nil {
		t.Fatal(err)
	}
	if dash.TotalSessions != 1 || dash.P0Sessions != 1 {
		t.Fatalf("dashboard: %+v", dash)
	}
	if len(dash.Hotspots) == 0 {
		t.Fatalf("expected hotspots: %+v", dash)
	}
	for _, h := range dash.Hotspots {
		if strings.HasPrefix(h.Path, home) {
			t.Fatalf("hotspot path not abbreviated: %q", h.Path)
		}
		if h.LatestSessionPath != path {
			t.Fatalf("latest session path must stay openable: %q", h.LatestSessionPath)
		}
	}
	for _, p := range dash.Projects {
		if strings.HasPrefix(p.CWD, home) {
			t.Fatalf("project cwd not abbreviated: %q", p.CWD)
		}
	}
}

func TestCloseWaitsForBackgroundIndex(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(func(string, any) {}, st)
	started := make(chan struct{})
	release := make(chan struct{})
	app.openFn = func(path string) (model.Session, error) {
		close(started)
		<-release
		return model.Session{Path: path, Agent: "codex", ID: "s"}, nil
	}
	app.scheduleIndexSync([]session.Summary{{Path: filepath.Join(t.TempDir(), "s.jsonl"), ID: "s", UpdatedAt: time.Now()}})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("index did not start")
	}
	closed := make(chan struct{})
	go func() {
		if err := app.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("Close returned while a session was still being read")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after the index finished")
	}
}

func TestBackgroundSyncYieldsToAnOpenedSession(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(func(string, any) {}, st)
	t.Cleanup(func() { _ = app.Close() })
	dir := t.TempDir()
	live := filepath.Join(dir, "live.jsonl")
	body := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"live\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n"
	if err := os.WriteFile(live, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	sums := make([]session.Summary, 4)
	for i, name := range []string{"a", "b", "c", "d"} {
		sums[i] = session.Summary{Path: filepath.Join(dir, name+".jsonl"), ID: name, UpdatedAt: time.Now(), Size: int64(i + 1)}
	}
	started := make(chan struct{})
	release := make(chan struct{})
	interactiveDone := make(chan struct{})
	var mu sync.Mutex
	var opened int
	thirdAfter := false
	app.openFn = func(path string) (model.Session, error) {
		mu.Lock()
		opened++
		n := opened
		mu.Unlock()
		if n == 2 {
			close(started)
			<-release
		}
		if n == 3 {
			app.mu.Lock()
			_, indexed := app.watchHigh[live]
			app.mu.Unlock()
			mu.Lock()
			thirdAfter = indexed
			mu.Unlock()
		}
		return model.Session{Path: path, Agent: "codex", ID: "s"}, nil
	}
	app.scheduleIndexSync(sums)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("sync did not reach the second session")
	}
	go func() {
		defer close(interactiveDone)
		if _, err := app.GetSession(live); err != nil {
			t.Errorf("get session: %v", err)
		}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.mu.Lock()
		queued := len(app.watchQueue) > 0
		app.mu.Unlock()
		if queued || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	app.mu.Lock()
	queued := len(app.watchQueue) > 0
	app.mu.Unlock()
	if !queued {
		t.Fatal("opened session was not queued while the sync chunk was still running")
	}
	close(release)
	select {
	case <-interactiveDone:
	case <-time.After(2 * time.Second):
		t.Fatal("opened session waited for the rest of the sync")
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := opened
		ok := thirdAfter
		mu.Unlock()
		if n >= 3 || time.Now().After(deadline) {
			if !ok {
				t.Fatal("the sync opened another session before the interactive index finished")
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestClearIndexDropsQueuedBatch(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(func(string, any) {}, st)
	t.Cleanup(func() { _ = app.Close() })
	pathA := filepath.Join(t.TempDir(), "a.jsonl")
	pathB := filepath.Join(t.TempDir(), "b.jsonl")
	started := make(chan struct{})
	release := make(chan struct{})
	var mu sync.Mutex
	opened := map[string]int{}
	app.openFn = func(path string) (model.Session, error) {
		mu.Lock()
		opened[path]++
		first := opened[path] == 1 && path == pathA
		mu.Unlock()
		if first {
			close(started)
			<-release
		}
		return model.Session{Path: path, Agent: "codex", ID: "s"}, nil
	}
	app.scheduleIndexSync([]session.Summary{{Path: pathA, ID: "a", UpdatedAt: time.Now(), Size: 1}})
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("index did not start")
	}
	app.scheduleIndexSync([]session.Summary{{Path: pathB, ID: "b", UpdatedAt: time.Now(), Size: 2}})

	type result struct {
		status store.Status
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, err := app.ClearIndex()
		done <- result{status, err}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		app.mu.Lock()
		paused := app.indexPause && app.pendingIndex == nil
		app.mu.Unlock()
		if paused || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	app.mu.Lock()
	paused := app.indexPause && len(app.pendingIndex) == 0
	app.mu.Unlock()
	if !paused {
		t.Fatal("clear did not pause indexing and drop the queued batch")
	}
	close(release)
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.status.IndexedSessions != 0 {
			t.Fatalf("index still has sessions after clear: %+v", got.status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clear did not return after the in-flight read finished")
	}
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	gotB := opened[pathB]
	mu.Unlock()
	if gotB != 0 {
		t.Fatalf("queued batch was indexed after clear: opened %s %d times", pathB, gotB)
	}
	status, err := app.GetStoreStatus()
	if err != nil {
		t.Fatal(err)
	}
	if status.IndexedSessions != 0 {
		t.Fatalf("index rewritten after clear: %+v", status)
	}
}

func TestAuditReports(t *testing.T) {
	app, path, _ := governanceApp(t)
	report, err := app.BuildSessionAuditReport(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if report.Scope != "session" || !report.Redacted || !strings.Contains(report.Markdown, i18n.T("audit_task_reviews")) || report.HTML == "" || report.Manifest == "" {
		t.Fatal("session report is missing the redacted review or share formats")
	}
	if _, err := audit.BuildShareArchive(report); err != nil {
		t.Fatalf("session share archive: %v", err)
	}
	if _, err := app.BuildSessionAuditReport("", true); err == nil {
		t.Fatal("expected path validation error")
	}
	if _, err := app.GetAnalytics("", 0); err != nil {
		t.Fatal(err)
	}
	project, err := app.BuildProjectAuditReport("", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if project.Scope != "project" || project.Redacted || project.Markdown == "" || project.JSON == "" || project.HTML == "" || project.Manifest == "" {
		t.Fatalf("project report: %+v", project)
	}
}

func TestRebuildIndexReturnsStatus(t *testing.T) {
	app, _, _ := governanceApp(t)
	status, err := app.RebuildIndex()
	if err != nil {
		t.Fatal(err)
	}
	if status.IndexedSessions != 1 || status.LastSyncedAt == "" {
		t.Fatalf("status: %+v", status)
	}
}

func waitUntil(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting")
}

func TestStartWatchingViewIsReusedByGetSession(t *testing.T) {
	app := NewApp(nil)
	t.Cleanup(func() { _ = app.Close() })
	path := "../testdata/codex/basic.jsonl"
	page, err := app.StartWatching(path)
	if err != nil {
		t.Fatal(err)
	}
	if page.Session == nil || page.Session.Summary.ID == "" {
		t.Fatal("open did not return the session view")
	}
	calls := app.indexCalls.Load()
	view, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if app.indexCalls.Load() != calls {
		t.Fatalf("GetSession analyzed the open session again: %d -> %d", calls, app.indexCalls.Load())
	}
	if view.Summary.ID != page.Session.Summary.ID || view.Digest.TotalTools != page.Session.Digest.TotalTools {
		t.Fatalf("cached view mismatch: %+v vs %+v", view.Summary, page.Session.Summary)
	}
}

func withWatchTiming(t *testing.T, interval, quiet, maxDelay time.Duration) {
	t.Helper()
	prevInterval, prevQuiet, prevMax := watchInterval, indexQuiet, indexMaxDelay
	watchInterval, indexQuiet, indexMaxDelay = interval, quiet, maxDelay
	t.Cleanup(func() {
		watchInterval, indexQuiet, indexMaxDelay = prevInterval, prevQuiet, prevMax
	})
}

func TestWatchUsageUpdateRefreshesCacheAndIndex(t *testing.T) {
	withWatchTiming(t, 15*time.Millisecond, 40*time.Millisecond, time.Hour)
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	initial := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n" +
		"{\"type\":\"token_usage_record\",\"payload\":{\"thread_token_usage\":{\"input_tokens\":1}}}\n"
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(func(string, any) {}, st)
	t.Cleanup(func() {
		app.StopWatching()
		st.Close()
	})
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		app.mu.Lock()
		defer app.mu.Unlock()
		return app.cached != nil && app.cached.Usage.Input == 1
	})
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"type\":\"token_usage_record\",\"payload\":{\"thread_token_usage\":{\"input_tokens\":9}}}\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	waitUntil(t, func() bool {
		app.mu.Lock()
		defer app.mu.Unlock()
		return app.cached != nil && app.cached.Usage.Input == 9
	})
	waitUntil(t, func() bool {
		dash, err := app.GetAnalytics("", 0)
		return err == nil && dash.TotalInputTokens == 9
	})
}

func TestWatchDefersIndexUntilTheLogIsQuiet(t *testing.T) {
	withWatchTiming(t, 20*time.Millisecond, 250*time.Millisecond, time.Hour)
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	gotEvent := false
	app := NewAppWithStore(func(name string, data any) {
		push, ok := data.(TimelinePush)
		if name != "agentlens:timeline" || !ok || len(push.Events) == 0 || push.Session != nil {
			return
		}
		mu.Lock()
		gotEvent = true
		mu.Unlock()
	}, st)
	t.Cleanup(func() {
		app.StopWatching()
		st.Close()
	})
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	if calls := app.indexCalls.Load(); calls != 1 {
		t.Fatalf("opening the session indexed %d times", calls)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello-watch\"}}\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := gotEvent
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	ok := gotEvent
	mu.Unlock()
	if !ok {
		t.Fatal("live events were not pushed before the index refresh")
	}
	if calls := app.indexCalls.Load(); calls != 1 {
		t.Fatalf("indexed on the hot tick: %d", calls)
	}
	deadline = time.Now().Add(time.Second)
	for time.Now().Before(deadline) && app.indexCalls.Load() < 2 {
		time.Sleep(15 * time.Millisecond)
	}
	if calls := app.indexCalls.Load(); calls < 2 {
		t.Fatalf("quiet period did not refresh the index: %d", calls)
	}
}

func TestWatchReadsWhileIndexWriteBlocks(t *testing.T) {
	withWatchTiming(t, 15*time.Millisecond, 40*time.Millisecond, time.Hour)
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var mu sync.Mutex
	var pushes []TimelinePush
	app := NewAppWithStore(func(name string, data any) {
		if name != "agentlens:timeline" {
			return
		}
		push, ok := data.(TimelinePush)
		if !ok {
			return
		}
		mu.Lock()
		pushes = append(pushes, push)
		mu.Unlock()
	}, st)
	t.Cleanup(func() {
		close(release)
		_ = app.Close()
	})
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	app.mu.Lock()
	app.blockWrite = func() {
		once.Do(func() { close(started) })
		<-release
	}
	app.mu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"one\"}}\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("index write did not start")
	}
	if _, err := f.WriteString("{\"timestamp\":\"2026-11-13T00:00:03Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"two\"}}\n"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	seenTwo := false
	for time.Now().Before(deadline) && !seenTwo {
		mu.Lock()
		for _, push := range pushes {
			for _, event := range push.Events {
				if strings.Contains(event.Text, "two") {
					seenTwo = true
				}
			}
		}
		mu.Unlock()
		if !seenTwo {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if !seenTwo {
		t.Fatal("watcher did not push the later event while the index write was blocked")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWatchIndexKeepsSnapshotFileVersion(t *testing.T) {
	withWatchTiming(t, 15*time.Millisecond, 30*time.Millisecond, time.Hour)
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var closeRelease sync.Once
	unlock := func() { closeRelease.Do(func() { close(release) }) }
	var mu sync.Mutex
	var committed []session.Summary
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() {
		unlock()
		_ = app.Close()
	})
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		app.mu.Lock()
		high := app.watchHigh[path]
		app.mu.Unlock()
		return high > 0
	})
	app.mu.Lock()
	app.blockWrite = func() {
		once.Do(func() { close(started) })
		<-release
	}
	app.onIndexCommit = func(sum session.Summary) {
		mu.Lock()
		committed = append(committed, sum)
		mu.Unlock()
	}
	app.mu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("{\"timestamp\":\"2026-11-13T00:00:02Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"one\"}}\n"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	sizeAfterOne := info.Size()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("index worker did not pick up the snapshot")
	}
	if _, err := f.WriteString("{\"timestamp\":\"2026-11-13T00:00:03Z\",\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"two\"}}\n"); err != nil {
		t.Fatal(err)
	}
	grown, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if grown.Size() <= sizeAfterOne {
		t.Fatal("fixture did not grow")
	}
	unlock()
	deadline := time.Now().Add(2 * time.Second)
	var got session.Summary
	for {
		mu.Lock()
		if len(committed) > 0 {
			got = committed[0]
		}
		mu.Unlock()
		if got.Path != "" || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got.Size != sizeAfterOne {
		t.Fatalf("snapshot stamped with size %d, file at read was %d and is now %d", got.Size, sizeAfterOne, grown.Size())
	}
}

func TestIndexCommitRetriesThenStores(t *testing.T) {
	prev := indexRetryBase
	indexRetryBase = time.Millisecond
	t.Cleanup(func() { indexRetryBase = prev })
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() { _ = app.Close() })
	var n atomic.Int32
	app.mu.Lock()
	app.indexWriteErr = func() error {
		if n.Add(1) == 1 {
			return fmt.Errorf("temporary")
		}
		return nil
	}
	app.mu.Unlock()
	app.viewAndIndex(path, model.Session{ID: "s", Agent: "codex", Path: path})
	if got := n.Load(); got < 2 {
		t.Fatalf("write attempts: %d", got)
	}
	status, err := app.store.Status()
	if err != nil {
		t.Fatal(err)
	}
	if status.IndexedSessions != 1 {
		t.Fatalf("committed sessions: %d", status.IndexedSessions)
	}
	app.mu.Lock()
	high := app.watchHigh[path]
	app.mu.Unlock()
	if high == 0 {
		t.Fatal("successful commit was not recorded")
	}
}

func TestIndexWriteFailureIsNotAcknowledged(t *testing.T) {
	prev := indexRetryBase
	indexRetryBase = time.Millisecond
	t.Cleanup(func() { indexRetryBase = prev })
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	if err := os.WriteFile(path, []byte("{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\"}}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() { _ = app.Close() })
	var n atomic.Int32
	app.mu.Lock()
	app.indexWriteErr = func() error {
		n.Add(1)
		return fmt.Errorf("disk")
	}
	app.mu.Unlock()
	done := make(chan struct{})
	go func() {
		app.viewAndIndex(path, model.Session{ID: "s", Agent: "codex", Path: path})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("waiter did not return after failed commits")
	}
	if got := n.Load(); got != int32(indexWriteAttempts) {
		t.Fatalf("attempts: got %d want %d", got, indexWriteAttempts)
	}
	status, err := app.store.Status()
	if err != nil {
		t.Fatal(err)
	}
	if status.IndexedSessions != 0 {
		t.Fatalf("failed commit left sessions: %+v", status)
	}
	app.mu.Lock()
	high := app.watchHigh[path]
	app.mu.Unlock()
	if high != 0 {
		t.Fatal("failed commit was marked current")
	}
}

func TestBackgroundIndexSkipsTheWatchedLog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".codex", "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	watchedBody := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"s\",\"cwd\":\"/tmp/p\"}}\n" +
		"{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c1\",\"arguments\":\"{\\\"command\\\":\\\"cat .env\\\"}\"}}\n"
	otherBody := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"o\",\"cwd\":\"/tmp/p\"}}\n"
	watched := filepath.Join(dir, "watched.jsonl")
	other := filepath.Join(dir, "other.jsonl")
	if err := os.WriteFile(watched, []byte(watchedBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte(otherBody), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() { app.Close() })
	var mu sync.Mutex
	opened := map[string]int{}
	app.openFn = func(path string) (model.Session, error) {
		mu.Lock()
		opened[path]++
		mu.Unlock()
		return session.Open(path)
	}
	if _, err := app.StartWatching(watched); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		cached, err := app.store.CachedSummaries()
		return err == nil && cached[watched].FindingCount > 0
	})
	if _, err := app.ListSessions(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var cached map[string]store.IndexedSummary
	for {
		var err error
		cached, err = app.store.CachedSummaries()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := cached[other]; ok || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if opened[other] == 0 {
		t.Fatalf("other session was not indexed: %#v", opened)
	}
	if opened[watched] != 0 {
		t.Fatalf("watched session was parsed again: %#v", opened)
	}
	watchedRow, ok := cached[watched]
	if !ok {
		t.Fatalf("watched session index was deleted: %#v", cached)
	}
	if watchedRow.FindingCount < 1 {
		t.Fatalf("watched findings were dropped: %+v", watchedRow)
	}
}

func hasSensitiveSignal(view SessionView) bool {
	for _, signal := range view.Signals {
		if signal.Kind == "sensitive_path" {
			return true
		}
	}
	return false
}

func TestResetDropsSignalsWhenReplacementHasNoTools(t *testing.T) {
	withWatchTiming(t, 20*time.Millisecond, time.Hour, time.Hour)
	dir := t.TempDir()
	path := filepath.Join(dir, "rollout.jsonl")
	oldLog := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"old\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n" +
		"{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"shell\",\"call_id\":\"c1\",\"arguments\":\"{\\\"command\\\":\\\"cat .env\\\"}\"}}\n" +
		strings.Repeat("{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"pad\"}}\n", 30)
	if err := os.WriteFile(path, []byte(oldLog), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	app := NewAppWithStore(nil, st)
	t.Cleanup(func() {
		app.StopWatching()
		st.Close()
	})
	if _, err := app.StartWatching(path); err != nil {
		t.Fatal(err)
	}
	before, err := app.GetSession(path)
	if err != nil {
		t.Fatal(err)
	}
	if !hasSensitiveSignal(before) {
		t.Fatalf("expected a sensitive-path signal before reset: %+v", before.Signals)
	}
	fresh := "{\"type\":\"session_meta\",\"payload\":{\"session_id\":\"new\",\"cwd\":\"/tmp/p\",\"cli_version\":\"1\"}}\n" +
		"{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":\"hello\"}}\n"
	if len(fresh) >= len(oldLog) {
		t.Fatal("replacement log must be shorter so the tailer treats it as a reset")
	}
	if err := os.WriteFile(path, []byte(fresh), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var after SessionView
	for {
		after, err = app.GetSession(path)
		if err != nil {
			t.Fatal(err)
		}
		if after.Summary.ID == "new" || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if after.Summary.ID != "new" {
		t.Fatalf("reset was not observed: %+v", after.Summary)
	}
	if hasSensitiveSignal(after) {
		t.Fatalf("stale sensitive-path signal survived reset: %+v", after.Signals)
	}
}
