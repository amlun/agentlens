package adapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestLocalCursorAudit(t *testing.T) {
	root := os.Getenv("AGENTLENS_CURSOR_LOCAL_AUDIT")
	if root == "" {
		t.Skip("local Cursor audit is opt-in")
	}
	var sessions, events, tools, failures, aborted, unknown, warnings, timestamped int
	var eventTypes = map[model.EventType]int{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry == nil {
			return err
		}
		if !strings.Contains(filepath.ToSlash(path), "/agent-transcripts/") || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		session, parseErr := ParseFile(path)
		if parseErr != nil {
			return parseErr
		}
		if session.Agent != "cursor" {
			t.Errorf("detected non-Cursor source")
		}
		sessions++
		events += len(session.Events)
		unknown += session.Coverage.Unknown
		warnings += len(session.Warnings)
		for _, event := range session.Events {
			eventTypes[event.Type]++
			if !event.Time.IsZero() {
				timestamped++
			}
			if event.Tool != nil {
				tools++
				if event.Tool.Output != "" || event.Tool.Outcome != nil || event.Tool.State != model.Unknown {
					t.Errorf("Cursor tool request was assigned an unrecorded result")
				}
			}
		}
		for _, turn := range session.Turns {
			switch turn.Status {
			case "failed":
				failures++
			case "aborted":
				aborted++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal("local Cursor transcript parse failed")
	}
	if sessions == 0 {
		t.Fatal("no local Cursor transcripts found")
	}
	t.Logf("local Cursor parse: sessions=%d events=%d timestamped_events=%d tools=%d event_types=%v failed_turns=%d aborted_turns=%d unknown_records=%d warnings=%d", sessions, events, timestamped, tools, eventTypes, failures, aborted, unknown, warnings)
}
