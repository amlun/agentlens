package adapter

import (
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

// Every record is synthetic. The matrix preserves format differences: an
// absent end marker must never be treated as evidence of completion.
func TestAdaptersTurnBoundaryMatrix(t *testing.T) {
	const (
		started = "2026-12-04T10:00:00Z"
		ended   = "2026-12-04T10:00:30Z"
		next    = "2026-12-04T10:01:00Z"
	)
	adapters := []struct {
		name, path, openStatus, priorStatus, priorEnd string
		begin, complete, abort, nextRequest           []string
	}{
		{
			name: "codex", path: "synthetic-codex.jsonl", openStatus: "running", priorStatus: "unknown", priorEnd: next,
			begin: []string{
				`{"type":"session_meta","payload":{"session_id":"synthetic-session"}}`,
				`{"type":"turn_context","payload":{"turn_id":"turn-one"}}`,
				`{"timestamp":"2026-12-04T10:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-one","started_at":"2026-12-04T10:00:00Z"}}`,
				`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"text","text":"First synthetic task"}]}}`,
			},
			complete: []string{`{"timestamp":"2026-12-04T10:00:30Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"turn-one","completed_at":"2026-12-04T10:00:30Z"}}`},
			abort:    []string{`{"timestamp":"2026-12-04T10:00:30Z","type":"event_msg","payload":{"type":"turn_aborted","turn_id":"turn-one","timestamp":"2026-12-04T10:00:30Z"}}`},
			nextRequest: []string{
				`{"type":"turn_context","payload":{"turn_id":"turn-two"}}`,
				`{"timestamp":"2026-12-04T10:01:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-two","started_at":"2026-12-04T10:01:00Z"}}`,
				`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"text","text":"Second synthetic task"}]}}`,
			},
		},
		{
			name: "claude", path: "synthetic-claude.jsonl", openStatus: "running", priorStatus: "unknown", priorEnd: next,
			begin:    []string{`{"type":"user","uuid":"turn-one","sessionId":"synthetic-session","timestamp":"2026-12-04T10:00:00Z","message":{"content":"First synthetic task"}}`},
			complete: []string{`{"type":"assistant","uuid":"reply-one","sessionId":"synthetic-session","timestamp":"2026-12-04T10:00:30Z","message":{"content":[{"type":"text","text":"Finished response"}],"stop_reason":"end_turn"}}`},
			abort: []string{
				`{"type":"user","uuid":"interrupt-one","sessionId":"synthetic-session","timestamp":"2026-12-04T10:00:30Z","message":{"content":"[Request interrupted by user]"}}`,
				`{"type":"system","sessionId":"synthetic-session","timestamp":"2026-12-04T10:00:31Z","subtype":"turn_duration"}`,
			},
			nextRequest: []string{`{"type":"user","uuid":"turn-two","sessionId":"synthetic-session","timestamp":"2026-12-04T10:01:00Z","message":{"content":"Second synthetic task"}}`},
		},
		{
			name: "cursor", path: "/tmp/agent-transcripts/synthetic-session/synthetic-cursor.jsonl", openStatus: "unknown", priorStatus: "unknown", priorEnd: next,
			begin:       []string{`{"role":"user","generation_id":"turn-one","timestamp":"2026-12-04T10:00:00Z","message":{"content":"<user_query>First synthetic task</user_query>"}}`},
			complete:    []string{`{"type":"turn_ended","status":"success","timestamp":"2026-12-04T10:00:30Z"}`},
			abort:       []string{`{"type":"turn_ended","status":"aborted","timestamp":"2026-12-04T10:00:30Z"}`},
			nextRequest: []string{`{"role":"user","generation_id":"turn-two","timestamp":"2026-12-04T10:01:00Z","message":{"content":"<user_query>Second synthetic task</user_query>"}}`},
		},
	}

	for _, adapter := range adapters {
		t.Run(adapter.name, func(t *testing.T) {
			for _, tc := range []struct {
				name, status, end, terminal string
				append                      []string
				twoTurns                    bool
			}{
				{name: "explicit_completion", append: adapter.complete, status: "completed", end: ended, terminal: "task_complete"},
				{name: "explicit_interrupt", append: adapter.abort, status: "aborted", end: ended, terminal: "turn_aborted"},
				{name: "missing_end_at_eof", status: adapter.openStatus},
				{name: "next_request_without_end", append: adapter.nextRequest, status: adapter.priorStatus, end: adapter.priorEnd, twoTurns: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					rows := append(append([]string(nil), adapter.begin...), tc.append...)
					session, err := Parse(strings.NewReader(strings.Join(rows, "\n")), adapter.path)
					if err != nil {
						t.Fatal(err)
					}
					wantTurns := 1
					if tc.twoTurns {
						wantTurns = 2
					}
					if len(session.Turns) != wantTurns {
						t.Fatalf("got %d turns, want %d: %+v", len(session.Turns), wantTurns, session.Turns)
					}
					first := session.Turns[0]
					if first.ID != "turn-one" || first.Status != tc.status || first.StartedAt.Format(time.RFC3339) != started {
						t.Fatalf("first turn=%+v, want turn-one / %s / %s", first, tc.status, started)
					}
					assertTurnBoundaryTime(t, first.EndedAt, tc.end)
					if tc.twoTurns {
						second := session.Turns[1]
						if second.ID != "turn-two" || second.Status != adapter.openStatus || second.StartedAt.Format(time.RFC3339) != next || !second.EndedAt.IsZero() {
							t.Fatalf("second request must have its own open boundary: %+v", second)
						}
					}
					terminalCount, userCount := 0, 0
					for _, event := range session.Events {
						if event.Type == model.UserMessage {
							userCount++
							wantTurn := "turn-one"
							if event.Text == "Second synthetic task" {
								wantTurn = "turn-two"
							}
							if event.TurnID != wantTurn {
								t.Fatalf("user request crossed Turn boundary: %+v", event)
							}
						}
						if event.Type != model.Lifecycle || (event.Text != "task_complete" && event.Text != "turn_aborted") {
							continue
						}
						terminalCount++
						if event.TurnID != "turn-one" || event.Text != tc.terminal {
							t.Fatalf("unexpected terminal evidence: %+v", event)
						}
					}
					wantTerminal := 0
					if tc.terminal != "" {
						wantTerminal = 1
					}
					if terminalCount != wantTerminal || userCount != wantTurns {
						t.Fatalf("terminal evidence=%d user requests=%d, want %d / %d", terminalCount, userCount, wantTerminal, wantTurns)
					}
				})
			}
		})
	}
}

func assertTurnBoundaryTime(t *testing.T, got time.Time, want string) {
	t.Helper()
	if want == "" {
		if !got.IsZero() {
			t.Fatalf("end time=%s, want unknown", got.Format(time.RFC3339))
		}
		return
	}
	if got.Format(time.RFC3339) != want {
		t.Fatalf("end time=%s, want %s", got.Format(time.RFC3339), want)
	}
}
