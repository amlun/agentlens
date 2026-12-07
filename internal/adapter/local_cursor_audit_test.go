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
	var sourceRecords, sourceRequests, sourceIDs, sourceToolRows, sourceResults, sourceUnexpected int
	var eventTypes = map[model.EventType]int{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry == nil {
			return err
		}
		if !strings.Contains(filepath.ToSlash(path), "/agent-transcripts/") || !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			return nil
		}
		source, sourceErr := os.Open(path)
		if sourceErr != nil {
			return sourceErr
		}
		structure, sourceErr := inspectCursorTranscript(source)
		closeErr := source.Close()
		if sourceErr != nil {
			return sourceErr
		}
		if closeErr != nil {
			return closeErr
		}
		sourceRecords += structure.Records
		sourceRequests += structure.Requests
		sourceIDs += structure.ExplicitRequestIDs
		sourceToolRows += structure.ToolRows
		sourceResults += structure.ResultBlocks
		sourceUnexpected += structure.Unexpected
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
	t.Logf("local Cursor source structure: records=%d requests=%d explicit_request_ids=%d tool_rows=%d result_blocks=%d unexpected_structures=%d", sourceRecords, sourceRequests, sourceIDs, sourceToolRows, sourceResults, sourceUnexpected)
	if sourceIDs > 0 || sourceToolRows > 0 || sourceResults > 0 || sourceUnexpected > 0 {
		t.Error("Cursor source structure differs from the observed request-only format; review source evidence before claiming tool results are absent")
	}
	if tools != sourceRequests {
		t.Error("parsed tool count differs from independently observed source requests")
	}
	t.Logf("local Cursor parse: sessions=%d events=%d timestamped_events=%d tools=%d event_types=%v failed_turns=%d aborted_turns=%d unknown_records=%d warnings=%d", sessions, events, timestamped, tools, eventTypes, failures, aborted, unknown, warnings)
}
