package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClaudeListMetadataObjectiveAndActivity(t *testing.T) {
	raw, err := os.ReadFile("../testdata/claude/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "claude.jsonl")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	list, err := List(root, time.Now())
	if err != nil || len(list.Sessions) != 1 {
		t.Fatalf("list: %+v %v", list, err)
	}
	s := list.Sessions[0]
	if s.Agent != "claude" || s.ID != "claude-demo" || s.CWD != "/work/demo" || s.Version != "2.1.0" || s.Objective != "Fix the sample and run its tests" || s.Activity != "ended" {
		t.Fatalf("summary: %+v", s)
	}
	// Establish a validated prefix, then exercise the same append-only fast
	// path used by sidebar refreshes.
	offset, digest, ok := summaryBoundaryUntil(path, int64(len(raw)), mustClaudeStat(t, path), nil)
	if !ok {
		t.Fatal("could not build baseline")
	}
	summaryCache.Lock()
	entry := summaryCache.entries[path]
	entry.completeOffset, entry.prefixDigest, entry.prefixReady = offset, digest, true
	summaryCache.entries[path] = entry
	summaryCache.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"user","uuid":"next","sessionId":"claude-demo","message":{"content":"Continue"}}` + "\n")
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	list, err = List(root, time.Now())
	if err != nil || len(list.Sessions) != 1 || list.Sessions[0].Activity != "started" || list.Sessions[0].Objective != s.Objective {
		t.Fatalf("appended summary: %+v %v", list, err)
	}
}

func mustClaudeStat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestClaudeActivityIgnoresToolResultsAndInjectedContext(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`{"type":"user","sessionId":"s","message":{"content":[{"type":"tool_result","tool_use_id":"c","content":"done"}]}}`, ""},
		{`{"type":"user","sessionId":"s","isMeta":true,"message":{"content":"context"}}`, ""},
		{`{"type":"user","sessionId":"s","isCompactSummary":true,"message":{"content":"earlier conversation"}}`, ""},
		{`{"type":"user","sessionId":"s","message":{"content":"<local-command-stdout>done</local-command-stdout>"}}`, ""},
		{`{"type":"user","sessionId":"s","message":{"content":"[Request interrupted by user for tool use]"}}`, "aborted"},
		{`{"type":"assistant","sessionId":"s","isApiErrorMessage":true,"message":{"content":"error","stop_reason":"stop_sequence"}}`, ""},
		{`{"type":"assistant","sessionId":"s","message":{"stop_reason":"tool_use"}}`, "started"},
		{`{"type":"assistant","sessionId":"s","message":{"stop_reason":"end_turn"}}`, "ended"},
		{`{"type":"system","sessionId":"s","subtype":"turn_duration"}`, "ended"},
	} {
		got, _ := lifecycleOf([]byte(tc.line))
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.line, got, tc.want)
		}
	}
}

func TestClaudeDurationPreservesInterruptedActivity(t *testing.T) {
	interrupted := `{"type":"user","sessionId":"s","message":{"content":"[Request interrupted by user]"}}`
	duration := `{"type":"system","sessionId":"s","subtype":"turn_duration"}`
	data := []byte(interrupted + "\n" + duration + "\n")
	activity, _ := lastLifecycle(data)
	if activity != "aborted" {
		t.Fatalf("cold scan: %q", activity)
	}
	activity, _ = nextActivity("aborted", "claude/interrupted", "ended", "claude/turn_duration")
	if activity != "aborted" {
		t.Fatalf("incremental scan: %q", activity)
	}
	data = append(data, []byte(`{"type":"user","sessionId":"s","message":{"content":"Continue"}}`+"\n"+duration+"\n")...)
	activity, _ = lastLifecycle(data)
	if activity != "ended" {
		t.Fatalf("next turn: %q", activity)
	}
}

func TestClaudeSubagentSummaryMatchesParsedIdentity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "parent", "subagents", "agent-one.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"type":"user","sessionId":"parent","isSidechain":true,"cwd":"/work/demo","uuid":"u","message":{"content":"Inspect the sample"}}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	listed, err := List(root, time.Now())
	if err != nil || len(listed.Sessions) != 1 {
		t.Fatalf("list: %+v %v", listed, err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if listed.Sessions[0].ID != s.ID || s.ID != "parent/agent-one" {
		t.Fatalf("identity mismatch: summary %q parsed %q", listed.Sessions[0].ID, s.ID)
	}
}
