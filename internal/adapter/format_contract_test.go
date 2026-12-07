package adapter

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func syntheticFormatPath(agent string) string {
	switch agent {
	case "claude":
		return "/synthetic/.claude/projects/example/session.jsonl"
	case "cursor":
		return "/synthetic/.cursor/projects/example/agent-transcripts/session.jsonl"
	default:
		return "/synthetic/.codex/sessions/session.jsonl"
	}
}

func syntheticFormatFixture(t *testing.T, agent, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "synthetic", agent, name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSyntheticFormatFixtures(t *testing.T) {
	for _, tc := range []struct {
		agent, name, status       string
		records, unknown, ignored int
		warningLine               uint64
		toolState                 model.OperationState
	}{
		{agent: "codex", name: "minimal", status: "completed", records: 6},
		{agent: "claude", name: "minimal", status: "completed", records: 2},
		{agent: "cursor", name: "minimal", status: "completed", records: 3},
		{agent: "codex", name: "abnormal", status: "completed", records: 6, warningLine: 4, toolState: model.Pending},
		{agent: "claude", name: "abnormal", status: "running", records: 3, warningLine: 2, toolState: model.Pending},
		{agent: "cursor", name: "abnormal", status: "unknown", records: 3, warningLine: 2, toolState: model.Unknown},
		{agent: "codex", name: "unknown", status: "completed", records: 8, unknown: 3, ignored: 1},
		{agent: "claude", name: "unknown", status: "completed", records: 5, unknown: 2, ignored: 1},
		{agent: "cursor", name: "unknown", status: "unknown", records: 5, unknown: 2, ignored: 1},
	} {
		t.Run(tc.agent+"/"+tc.name, func(t *testing.T) {
			session, err := Parse(bytes.NewReader(syntheticFormatFixture(t, tc.agent, tc.name)), syntheticFormatPath(tc.agent))
			if err != nil {
				t.Fatal(err)
			}
			if session.Agent != tc.agent || session.ID != "synthetic-session" || len(session.Turns) != 1 || session.Turns[0].ID != "synthetic-turn" || session.Turns[0].Status != tc.status {
				t.Fatalf("unexpected session identity/boundary: %+v", session)
			}
			coverage := session.Coverage
			if coverage.Records != tc.records || coverage.Unknown != tc.unknown || coverage.Ignored != tc.ignored || len(coverage.UnknownTypes) != tc.unknown {
				t.Fatalf("coverage=%+v, want records=%d unknown=%d ignored=%d", coverage, tc.records, tc.unknown, tc.ignored)
			}
			if tc.name == "minimal" {
				turn := session.Turns[0]
				if turn.StartedAt.Format(time.RFC3339) != "2026-12-04T10:00:00+02:00" || turn.EndedAt.Format(time.RFC3339) != "2026-12-04T10:00:30+02:00" {
					t.Fatalf("recorded timestamp or offset changed: %+v", turn)
				}
			}
			if tc.warningLine > 0 {
				warnings, calls := 0, 0
				for _, event := range session.Events {
					if event.TurnID != "synthetic-turn" {
						t.Fatalf("task record lost ownership: %+v", event)
					}
					if event.Type == model.ParseWarning {
						warnings++
						if event.Source.Line != tc.warningLine {
							t.Fatalf("parse warning line=%d, want %d", event.Source.Line, tc.warningLine)
						}
					}
					if event.Tool != nil {
						calls++
						if event.Tool.State != tc.toolState || event.Tool.ResultLine != 0 {
							t.Fatalf("missing result became a known outcome: %+v", event.Tool)
						}
					}
				}
				if warnings != 1 || calls != 1 {
					t.Fatalf("warnings=%d calls=%d, want 1 each", warnings, calls)
				}
			}
		})
	}
}

func TestAllCanonicalEventCategoriesKeepIdentityAndSource(t *testing.T) {
	for _, agent := range []string{"codex", "claude", "cursor"} {
		t.Run(agent, func(t *testing.T) {
			raw := syntheticFormatFixture(t, agent, "events")
			parse := func() model.Session {
				session, err := Parse(bytes.NewReader(raw), syntheticFormatPath(agent))
				if err != nil {
					t.Fatal(err)
				}
				return session
			}
			first, second := parse(), parse()
			if len(first.Events) != len(second.Events) {
				t.Fatal("event count changed on identical input")
			}
			lines := bytes.Split(raw, []byte{'\n'})
			types, ids := map[model.EventType]bool{}, map[string]bool{}
			for i, event := range first.Events {
				if event.ID == "" || ids[event.ID] || event.ID != second.Events[i].ID || event.SessionID != "synthetic-session" || event.Agent != agent {
					t.Fatalf("unstable or duplicate event identity: %+v", event)
				}
				ids[event.ID], types[event.Type] = true, true
				wantTurn := "synthetic-turn"
				if event.Type == model.SystemMessage {
					wantTurn = "" // Session context precedes the first request.
				}
				if event.TurnID != wantTurn {
					t.Fatalf("event crossed task boundary: %+v, want TurnID %q", event, wantTurn)
				}
				assertSyntheticSource(t, agent, raw, lines, event.Source)
				if event.Tool != nil && agent != "cursor" {
					if event.Tool.ResultLine == 0 || event.Tool.ResultLine != event.Tool.ResultSource.Line || event.Tool.State != model.Succeeded {
						t.Fatalf("tool result association lost: %+v", event.Tool)
					}
					assertSyntheticSource(t, agent, raw, lines, event.Tool.ResultSource)
				}
				if !reflect.DeepEqual(event.Source, second.Events[i].Source) {
					t.Fatal("source identity changed on identical input")
				}
			}
			for _, kind := range []model.EventType{model.UserMessage, model.AssistantMessage, model.SystemMessage, model.ReasoningSummary, model.ToolEvent, model.Lifecycle, model.ParseWarning} {
				if !types[kind] {
					t.Errorf("missing canonical category %q", kind)
				}
			}
		})
	}
}

func assertSyntheticSource(t *testing.T, agent string, raw []byte, lines [][]byte, source model.SourceReference) {
	t.Helper()
	if source.Format != agent || source.Record == "" || source.Line == 0 || int(source.Line) > len(lines) || source.Length <= 0 || source.Offset < 0 || source.Offset+source.Length > int64(len(raw)) {
		t.Fatalf("invalid source reference: %+v", source)
	}
	line := lines[source.Line-1]
	sum := sha256.Sum256(line)
	if !bytes.Equal(line, raw[source.Offset:source.Offset+source.Length]) || !bytes.Equal(sum[:16], source.Digest[:]) {
		t.Fatalf("source bytes/digest mismatch for %s line %d", agent, source.Line)
	}
}

func TestCodexNextTurnClosesOnlyUnfinishedPredecessor(t *testing.T) {
	for _, tc := range []struct {
		name, terminal, wantStatus, wantEnd, nextContext string
	}{
		{name: "context before start timestamp", wantStatus: "unknown", wantEnd: "2026-12-04T10:01:00Z", nextContext: `{"type":"turn_context","payload":{"turn_id":"second"}}`},
		{name: "context timestamp available", wantStatus: "unknown", wantEnd: "2026-12-04T10:00:50Z", nextContext: `{"timestamp":"2026-12-04T10:00:50Z","type":"turn_context","payload":{"turn_id":"second"}}`},
		{name: "start without context", wantStatus: "unknown", wantEnd: "2026-12-04T10:01:00Z"},
		{name: "completed retained", terminal: "task_complete", wantStatus: "completed", wantEnd: "2026-12-04T10:00:30Z"},
		{name: "aborted retained", terminal: "turn_aborted", wantStatus: "aborted", wantEnd: "2026-12-04T10:00:30Z"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := [][]byte{
				[]byte(`{"type":"session_meta","payload":{"session_id":"synthetic-session"}}`),
				[]byte(`{"timestamp":"2026-12-04T10:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"first"}}`),
			}
			if tc.terminal != "" {
				rows = append(rows, []byte(fmt.Sprintf(`{"timestamp":"2026-12-04T10:00:30Z","type":"event_msg","payload":{"type":%q,"turn_id":"first"}}`, tc.terminal)))
			}
			if tc.nextContext != "" {
				rows = append(rows, []byte(tc.nextContext))
			}
			rows = append(rows, []byte(`{"timestamp":"2026-12-04T10:01:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"second"}}`), []byte(`{"type":"response_item","payload":{"type":"message","role":"user","content":"Synthetic second request"}}`))
			session, err := Parse(bytes.NewReader(bytes.Join(rows, []byte{'\n'})), syntheticFormatPath("codex"))
			if err != nil {
				t.Fatal(err)
			}
			if len(session.Turns) != 2 || session.Turns[0].Status != tc.wantStatus {
				t.Fatalf("turns=%+v", session.Turns)
			}
			assertTurnBoundaryTime(t, session.Turns[0].EndedAt, tc.wantEnd)
			boundaryCount := 0
			for _, event := range session.Events {
				if event.Text == "task_ended" {
					boundaryCount++
					if event.TurnID != "first" || event.Source.Line != 3 || event.Source.Length == 0 {
						t.Fatalf("implicit end lost source boundary: %+v", event)
					}
				}
			}
			wantBoundaries := 1
			if tc.terminal != "" {
				wantBoundaries = 0
			}
			if boundaryCount != wantBoundaries {
				t.Fatalf("implicit end count=%d, want %d", boundaryCount, wantBoundaries)
			}
			last := session.Events[len(session.Events)-1]
			if last.TurnID != "second" {
				t.Fatalf("request assigned to preceding task: %+v", last)
			}
		})
	}
}

func TestCodexImplicitBoundaryDoesNotReplaceExplicitEvidenceOrSnapshots(t *testing.T) {
	parser := NewCodexParser(syntheticFormatPath("codex"))
	rows := []string{
		`{"type":"session_meta","payload":{"session_id":"synthetic-session"}}`,
		`{"timestamp":"2026-12-04T10:00:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"first"}}`,
		`{"type":"turn_context","payload":{"turn_id":"first","cwd":"/synthetic/updated"}}`,
		`{"type":"turn_context","payload":{"turn_id":"second"}}`,
		`{"timestamp":"2026-12-04T10:01:00Z","type":"event_msg","payload":{"type":"task_started","turn_id":"second"}}`,
		`{"timestamp":"2026-12-04T10:01:10Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"first","completed_at":"2026-12-04T10:00:45Z"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":"Synthetic response for the active task"}}`,
	}
	var before model.Session
	for index, row := range rows {
		if _, err := parser.Feed([]byte(row), uint64(index+1)); err != nil {
			t.Fatal(err)
		}
		if index == 2 {
			var err error
			before, err = parser.Session()
			if err != nil || before.Turns[0].Status != "running" || !before.Turns[0].EndedAt.IsZero() {
				t.Fatalf("repeated context closed current task: %+v %v", before.Turns, err)
			}
		}
	}
	after, err := parser.Session()
	if err != nil || len(after.Turns) != 2 || after.Turns[0].Status != "completed" || after.Turns[1].Status != "running" {
		t.Fatalf("late explicit completion changed wrong task: %+v %v", after.Turns, err)
	}
	assertTurnBoundaryTime(t, after.Turns[0].EndedAt, "2026-12-04T10:00:45Z")
	if before.Turns[0].Status != "running" || !before.Turns[0].EndedAt.IsZero() {
		t.Fatalf("published turn changed in place: %+v", before.Turns[0])
	}
	if last := after.Events[len(after.Events)-1]; last.TurnID != "second" {
		t.Fatalf("late completion stole active turn: %+v", last)
	}
}
