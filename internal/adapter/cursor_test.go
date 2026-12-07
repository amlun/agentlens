package adapter

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestCursorTranscriptParsesMessagesAndOnlyRecordedToolRequests(t *testing.T) {
	raw, err := os.ReadFile("../testdata/cursor/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "agent-transcripts", "cursor-demo", "cursor-demo.jsonl")
	s, err := Parse(bytes.NewReader(raw), path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Agent != "cursor" || s.ID != "cursor-demo" || s.CWD != "" || s.Version != "" {
		t.Fatalf("metadata: %+v", s)
	}
	if len(s.Turns) != 3 || s.Turns[0].Status != "completed" || s.Turns[0].StartedAt.IsZero() || s.Turns[1].Status != "failed" || s.Turns[2].Status != "aborted" {
		t.Fatalf("tasks: %+v", s.Turns)
	}
	if got := s.Turns[0].StartedAt; got.UTC().Format(time.RFC3339) != "2026-11-29T23:13:00Z" {
		t.Fatalf("Cursor timestamp conversion = %s", got.UTC().Format(time.RFC3339))
	}
	if len(s.Events) != 12 || s.Coverage.Unknown != 0 || len(s.Warnings) != 0 {
		t.Fatalf("events/coverage: %d %+v warnings=%v", len(s.Events), s.Coverage, s.Warnings)
	}
	if s.Events[0].Type != model.UserMessage || s.Events[0].Text != "Update the parser and run tests." {
		t.Fatalf("prompt wrapper not removed: %+v", s.Events[0])
	}
	if s.Events[1].Type != model.AssistantMessage || s.Events[1].Text != "I will inspect the parser first." {
		t.Fatalf("assistant text: %+v", s.Events[1])
	}
	if s.Events[8].Type != model.SystemMessage || s.Events[8].Text != "Synthetic Cursor error for parser coverage." {
		t.Fatalf("recorded Cursor error was not retained: %+v", s.Events[8])
	}
	for _, event := range s.Events {
		wantTurn := "cursor-turn:1"
		if event.Source.Line >= 6 && event.Source.Line <= 9 {
			wantTurn = "cursor-turn:6"
		} else if event.Source.Line >= 10 {
			wantTurn = "cursor-turn:10"
		}
		if event.Agent != "cursor" || event.Source.Format != "cursor" || event.TurnID != wantTurn {
			t.Fatalf("source/task metadata lost: %+v", event)
		}
		if event.Tool != nil {
			if event.Tool.Output != "" || event.Tool.Outcome != nil || event.Tool.State != model.Unknown || event.Tool.StateEvidence != "Cursor transcript records the request only" {
				t.Fatalf("unrecorded result was inferred: %+v", event.Tool)
			}
		}
	}
	if s.Events[2].Tool == nil || s.Events[2].Tool.Name != "Read" || len(s.Events[2].Tool.Paths) != 1 || s.Events[2].Tool.Paths[0].Direction != model.PathRead {
		t.Fatalf("file read: %+v", s.Events[2])
	}
	if s.Events[3].Tool == nil || s.Events[3].Tool.Name != "Shell" || s.Events[3].Tool.Input == "" {
		t.Fatalf("shell request: %+v", s.Events[3])
	}
	d := analyze.ComputeDigest(s)
	if d.TotalTools != 2 || d.VerifyRuns != 1 || d.VerifyPassed != 0 {
		t.Fatalf("digest inferred missing command results: %+v", d)
	}
}

func TestCursorStreamingSnapshotsKeepStableSourceOffsets(t *testing.T) {
	raw, err := os.ReadFile("../testdata/cursor/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "agent-transcripts", "cursor-demo", "cursor-demo.jsonl")
	p := NewCursorParser(path)
	var offset int64
	var got model.Session
	for i, line := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if _, err := FeedAt(p, line, uint64(i+1), offset, offset+int64(len(line))); err != nil {
			t.Fatal(err)
		}
		offset += int64(len(line))
		got, err = p.Session()
		if err != nil {
			t.Fatal(err)
		}
		p.TakeChanges()
	}
	full, err := Parse(bytes.NewReader(raw), path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Agent != full.Agent || got.ID != full.ID || len(got.Events) != len(full.Events) || len(got.Turns) != len(full.Turns) {
		t.Fatalf("stream parse differs from full parse: stream=%+v full=%+v", got, full)
	}
	for _, event := range got.Events {
		if event.Source.Line == 0 || event.Source.Length == 0 || event.Source.Digest == [16]byte{} {
			t.Fatalf("source reference missing: %+v", event.Source)
		}
	}
}

func TestCursorAdapterRecognizesTranscriptPathBeforeFirstCompleteLine(t *testing.T) {
	path := "/home/example/.cursor/projects/demo/agent-transcripts/cursor-demo/cursor-demo.jsonl"
	parser, err := ParserFor(path, []byte(`{"role":"assistant","message":{"content":`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := parser.(*CursorParser); !ok {
		t.Fatalf("partial Cursor transcript selected %T", parser)
	}
}

func TestCursorTurnEndedStatusIsNotAlwaysSuccess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-transcripts", "cursor-demo", "cursor-demo.jsonl")
	p := NewCursorParser(path)
	rows := []string{
		`{"role":"user","message":{"content":"<user_query>first</user_query>"}}`,
		`{"type":"turn_ended","status":"success"}`,
		`{"role":"user","message":{"content":"<user_query>second</user_query>"}}`,
		`{"type":"turn_ended","status":"error"}`,
		`{"role":"user","message":{"content":"<user_query>third</user_query>"}}`,
		`{"type":"turn_ended","status":"aborted"}`,
		`{"role":"user","message":{"content":"<user_query>fourth</user_query>"}}`,
		`{"type":"turn_ended","status":"future-status"}`,
		`{"role":"user","message":{"content":"<user_query>fifth</user_query>"}}`,
		`{"type":"turn_ended"}`,
	}
	for index, row := range rows {
		if _, err := p.Feed([]byte(row), uint64(index+1)); err != nil {
			t.Fatal(err)
		}
	}
	session, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	wantStatuses := []string{"completed", "failed", "aborted", "unknown", "unknown"}
	wantLifecycle := []string{"task_complete", "task_failed", "turn_aborted", "task_ended", "task_ended"}
	if len(session.Turns) != len(wantStatuses) {
		t.Fatalf("turn count = %d, want %d", len(session.Turns), len(wantStatuses))
	}
	var lifecycle []string
	for _, event := range session.Events {
		if event.Type == model.Lifecycle {
			lifecycle = append(lifecycle, event.Text)
		}
	}
	if len(lifecycle) != len(wantLifecycle) {
		t.Fatalf("lifecycle count = %d, want %d", len(lifecycle), len(wantLifecycle))
	}
	for index := range wantStatuses {
		if session.Turns[index].Status != wantStatuses[index] || lifecycle[index] != wantLifecycle[index] {
			t.Fatalf("turn %d: status=%q lifecycle=%q", index, session.Turns[index].Status, lifecycle[index])
		}
	}
}

func TestCursorNextUserRequestClosesPriorTurnAsUnknown(t *testing.T) {
	p := NewCursorParser(filepath.Join(t.TempDir(), "agent-transcripts", "cursor-demo", "cursor-demo.jsonl"))
	rows := []string{
		`{"role":"user","generation_id":"turn-one","timestamp":"2026-12-04T10:00:00Z","message":{"content":"<user_query>first task</user_query>"}}`,
		`{"role":"assistant","generation_id":"turn-one","timestamp":"2026-12-04T10:00:01Z","message":{"content":[{"type":"text","text":"partial response"}]}}`,
		`{"role":"user","generation_id":"turn-two","timestamp":"2026-12-04T10:01:00Z","message":{"content":"<user_query>second task</user_query>"}}`,
	}
	for index, row := range rows {
		if _, err := p.Feed([]byte(row), uint64(index+1)); err != nil {
			t.Fatal(err)
		}
	}
	session, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Turns) != 2 {
		t.Fatalf("turns=%+v, want two turns", session.Turns)
	}
	first, second := session.Turns[0], session.Turns[1]
	if first.ID != "turn-one" || first.Status != "unknown" || first.EndedAt.UTC().Format(time.RFC3339) != "2026-12-04T10:01:00Z" {
		t.Fatalf("prior open turn should close at next request as unknown: %+v", first)
	}
	if second.ID != "turn-two" || second.Status != "unknown" || !second.EndedAt.IsZero() {
		t.Fatalf("new turn should remain open and unknown: %+v", second)
	}
	for _, event := range session.Events {
		if event.TurnID == first.ID && event.Type == model.Lifecycle && event.Text == "task_complete" {
			t.Fatal("implicit Turn boundary must not fabricate success evidence")
		}
	}
}
