package adapter

import (
	"strings"
	"testing"
)

func TestParseCodexAndKeepBadLines(t *testing.T) {
	input := `{"timestamp":"2026-11-13T00:00:00Z","type":"session_meta","payload":{"session_id":"s1","cwd":"/tmp/project","cli_version":"0.1"}}
{"timestamp":"2026-11-13T00:00:01Z","type":"turn_context","payload":{"turn_id":"t1","cwd":"/tmp/project","model":"gpt"}}
{"timestamp":"2026-11-13T00:00:02Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","status":"completed","input":"echo hi"}}
bad json
{"timestamp":"2026-11-13T00:00:03Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":[{"text":"hi"}]}}
`
	s, err := Parse(strings.NewReader(input), "rollout.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Agent != "codex" || s.ID != "s1" {
		t.Fatalf("session: %+v", s)
	}
	if len(s.Warnings) != 1 || len(s.Events) != 2 {
		t.Fatalf("warnings/events: %#v %#v", s.Warnings, s.Events)
	}
	if s.Events[0].ToolOrZero().Output != "hi" || s.Events[0].ToolOrZero().State != "unknown" {
		t.Fatalf("tool: %#v", s.Events[0])
	}
	if s.Events[1].Type != "parse_warning" {
		t.Fatalf("events: %#v", s.Events)
	}
}
