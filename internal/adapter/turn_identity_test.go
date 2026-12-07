package adapter

import (
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestAdaptersEmitTurnEventIdentityAndSource(t *testing.T) {
	tests := []struct {
		name, path, agent, turnID, format, input string
		line                                     uint64
	}{
		{
			name: "codex", path: "codex.jsonl", agent: "codex", turnID: "turn-demo", format: "codex", line: 4,
			input: strings.Join([]string{
				`{"type":"session_meta","payload":{"session_id":"session-demo"}}`,
				`{"type":"turn_context","payload":{"turn_id":"turn-demo"}}`,
				`{"type":"event_msg","payload":{"type":"task_started","turn_id":"turn-demo"}}`,
				`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"text","text":"Synthetic request"}]}}`,
			}, "\n"),
		},
		{
			name: "claude", path: "claude.jsonl", agent: "claude", turnID: "turn-demo", format: "claude", line: 1,
			input: `{"type":"user","uuid":"turn-demo","sessionId":"session-demo","timestamp":"2026-12-04T10:00:00Z","message":{"role":"user","content":[{"type":"text","text":"Synthetic request"}]}}`,
		},
		{
			name: "cursor", path: "/tmp/agent-transcripts/session-demo/cursor-demo.jsonl", agent: "cursor", turnID: "turn-demo", format: "cursor", line: 1,
			input: `{"role":"user","generation_id":"turn-demo","message":{"content":"<user_query>Synthetic request</user_query>"}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			parse := func() model.Event {
				session, err := Parse(strings.NewReader(tc.input), tc.path)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range session.Events {
					if event.Type == model.UserMessage {
						return event
					}
				}
				t.Fatal("user event not emitted")
				return model.Event{}
			}

			first := parse()
			second := parse()
			if first.ID == "" || first.ID != second.ID {
				t.Fatalf("event ID should be present and deterministic: first=%q second=%q", first.ID, second.ID)
			}
			if first.Agent != tc.agent || first.TurnID != tc.turnID {
				t.Fatalf("event identity = agent %q turn %q, want %q / %q", first.Agent, first.TurnID, tc.agent, tc.turnID)
			}
			if first.Source.Format != tc.format || first.Source.Line != tc.line {
				t.Fatalf("source reference = %+v, want format %q line %d", first.Source, tc.format, tc.line)
			}
		})
	}
}
