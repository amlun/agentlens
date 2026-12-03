package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCursorSessionListAndOpenAgreeOnTranscriptIdentity(t *testing.T) {
	root := filepath.Join(t.TempDir(), "projects")
	path := filepath.Join(root, "Users-example-work-demo", "agent-transcripts", "cursor-demo", "cursor-demo.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../testdata/cursor/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	listed, err := List(root, time.Now())
	if err != nil || len(listed.Sessions) != 1 {
		t.Fatalf("list: %+v %v", listed, err)
	}
	summary := listed.Sessions[0]
	if summary.Agent != "cursor" || summary.ID != "cursor-demo" || summary.CWD != "" || summary.Version != "" || summary.Objective != "Update the parser and run tests." || summary.Activity != "aborted" {
		t.Fatalf("summary: %+v", summary)
	}
	opened, err := Open(path)
	if err != nil || opened.Agent != summary.Agent || opened.ID != summary.ID {
		t.Fatalf("open identity: agent=%q id=%q err=%v", opened.Agent, opened.ID, err)
	}
}

func TestCursorActivityUsesRecordedTurnStatus(t *testing.T) {
	cases := []struct {
		status, want string
	}{{"success", "ended"}, {"error", "failed"}, {"aborted", "aborted"}, {"future", "ended"}}
	for _, tc := range cases {
		line := []byte(`{"type":"turn_ended","status":"` + tc.status + `"}`)
		got, _ := cursorActivity(line)
		if got != tc.want {
			t.Errorf("status %q: activity=%q, want %q", tc.status, got, tc.want)
		}
	}
}
