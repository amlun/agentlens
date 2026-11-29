package adapter

import (
	"strings"
	"testing"
)

func TestParseCodexUsageAndTurnID(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"turn_context","payload":{"turn_id":"turn-1"}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"text","text":"ok"}]}}
{"type":"token_usage_record","payload":{"usage":{"input_tokens":10,"output_tokens":3,"cached_input_tokens":4,"reasoning_output_tokens":2}}}
`
	s, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Usage.Input != 10 || s.Usage.Output != 3 || s.Usage.CachedInput != 4 || s.Usage.Reasoning != 2 {
		t.Fatalf("usage: %#v", s.Usage)
	}
	if len(s.Events) != 1 || s.Events[0].TurnID != "turn-1" {
		t.Fatalf("events: %#v", s.Events)
	}
}

func TestCodexOutputWithoutStatusIsUnknownAfterResult(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"turn_context","payload":{"turn_id":"turn-1"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"echo hi"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"hi"}}
`
	s, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Events) != 1 || s.Events[0].ToolOrZero().State != "unknown" || len(s.Warnings) != 0 {
		t.Fatalf("session: %#v", s)
	}
}

func TestCodexTurnsAndCompaction(t *testing.T) {
	input := `{"timestamp":"2026-11-13T00:00:00Z","type":"session_meta","payload":{"session_id":"s"}}
{"timestamp":"2026-11-13T00:00:01Z","type":"turn_context","payload":{"turn_id":"t1","root_turn_id":"t1","cwd":"/tmp/p","model":"gpt"}}
{"timestamp":"2026-11-13T00:00:02Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1","started_at":"2026-11-13T00:00:02Z"}}
{"timestamp":"2026-11-13T00:00:03Z","type":"compacted","payload":{"turn_id":"t1"}}
{"timestamp":"2026-11-13T00:00:04Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","completed_at":"2026-11-13T00:00:04Z"}}
`
	s, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Turns) != 1 || s.Turns[0].ID != "t1" || s.Turns[0].Status != "completed" || s.Turns[0].Model != "gpt" {
		t.Fatalf("turns: %#v", s.Turns)
	}
	if len(s.Events) != 3 {
		t.Fatalf("events: %#v", s.Events)
	}
}
