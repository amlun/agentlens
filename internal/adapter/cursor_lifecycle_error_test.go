package adapter

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func TestCursorTurnEndRetainsRecordedErrorWithSourceAndTask(t *testing.T) {
	for _, status := range []string{"error", "aborted", "success", "future-status"} {
		t.Run(status, func(t *testing.T) {
			path := "/synthetic/agent-transcripts/session-demo/session-demo.jsonl"
			rows := []string{
				`{"role":"user","generation_id":"turn-demo","message":{"content":[{"type":"text","text":"Review synthetic evidence"}]}}`,
				`{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Shell","input":"synthetic command"}]}}`,
				fmt.Sprintf(`{"type":"turn_ended","status":%q,"error":"Synthetic task termination detail","timestamp":"2026-12-07T10:00:00Z"}`, status),
			}
			parser := NewCursorParser(path)
			var offset int64
			var earlier model.Session
			for index, row := range rows {
				line := []byte(row + "\n")
				if _, err := parser.FeedAt(line, uint64(index+1), offset, offset+int64(len(line))); err != nil {
					t.Fatal(err)
				}
				offset += int64(len(line))
				if index == 1 {
					var err error
					earlier, err = parser.Session()
					if err != nil {
						t.Fatal(err)
					}
					parser.TakeChanges()
				}
			}
			got, err := parser.Session()
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Events) != 4 {
				t.Fatalf("termination lost the recorded error: events=%+v", got.Events)
			}
			errorEvent, lifecycle := got.Events[2], got.Events[3]
			wantStatus, wantLifecycle := cursorTurnStatus(status)
			if errorEvent.Type != model.SystemMessage || errorEvent.Text != "Synthetic task termination detail" || errorEvent.TurnID != "turn-demo" || errorEvent.Source.Record != "turn_ended/error" || errorEvent.Tool != nil {
				t.Fatalf("recorded error lost task semantics: %+v", errorEvent)
			}
			if lifecycle.Type != model.Lifecycle || lifecycle.Text != wantLifecycle || lifecycle.TurnID != errorEvent.TurnID || len(got.Turns) != 1 || got.Turns[0].Status != wantStatus {
				t.Fatalf("error detail changed recorded lifecycle: lifecycle=%+v turns=%+v", lifecycle, got.Turns)
			}
			wantTime := time.Date(2026, time.December, 7, 10, 0, 0, 0, time.UTC)
			if !errorEvent.Time.Equal(wantTime) || !lifecycle.Time.Equal(wantTime) {
				t.Fatal("error detail lost the termination timestamp")
			}
			errorOffset := int64(len(rows[0]) + len(rows[1]) + 2)
			digest := sha256.Sum256([]byte(rows[2]))
			if errorEvent.Source.Line != 3 || errorEvent.Source.Offset != errorOffset || errorEvent.Source.Length != int64(len(rows[2])) || !bytes.Equal(errorEvent.Source.Digest[:], digest[:16]) {
				t.Fatalf("error detail cannot return to original source: %+v", errorEvent.Source)
			}
			if earlier.Turns[0].Status != "unknown" || len(earlier.Events) != 2 || got.Events[1].Tool.State != model.Unknown || got.Events[1].Tool.Outcome != nil || got.Events[1].Tool.Output != "" {
				t.Fatal("termination changed a published snapshot or invented a tool result")
			}
			changes := parser.TakeChanges()
			if len(changes) != 2 || changes[0].ID != errorEvent.ID || changes[1].ID != lifecycle.ID {
				t.Fatalf("live update lost error or lifecycle: %+v", changes)
			}
			full, err := Parse(bytes.NewBufferString(rows[0]+"\n"+rows[1]+"\n"+rows[2]+"\n"), path)
			if err != nil || !reflect.DeepEqual(full.Events, got.Events) {
				t.Fatalf("streaming differs from replay: error=%v", err)
			}
		})
	}
}

func TestCursorTurnEndWithoutErrorDoesNotInventDetails(t *testing.T) {
	for _, errorJSON := range []string{`""`, `null`, `{"message":"unconfirmed shape"}`} {
		t.Run(errorJSON, func(t *testing.T) {
			p := NewCursorParser("/synthetic/agent-transcripts/empty.jsonl")
			rows := []string{`{"role":"user","message":{"content":"Synthetic task"}}`, `{"type":"turn_ended","status":"error","error":` + errorJSON + `}`}
			for index, row := range rows {
				if _, err := p.Feed([]byte(row), uint64(index+1)); err != nil {
					t.Fatal(err)
				}
			}
			session, err := p.Session()
			if err != nil || len(session.Events) != 2 || session.Events[1].Type != model.Lifecycle {
				t.Fatalf("empty or unsupported error created an extra message: events=%+v error=%v", session.Events, err)
			}
		})
	}
}
