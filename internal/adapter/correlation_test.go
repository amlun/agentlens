package adapter

import (
	"bufio"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestEscalatedRequestUsesItsExecutionResult(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","status":"completed","input":"text(await tools.exec_command({cmd:\"lark-cli docs +fetch\",sandbox_permissions:\"require_escalated\",justification:\"是否允许回读？\"}))"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":[{"type":"input_text","text":"Script completed\n"},{"type":"input_text","text":"{\"exit_code\":0}"}]}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c2","name":"exec","status":"completed","input":"text(await tools.exec_command({cmd:\"lark-cli\",sandbox_permissions:\"require_escalated\"}))"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c2","output":"aborted by user"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c3","name":"exec","status":"completed","input":"text(await tools.exec_command({cmd:\"python3 /tmp/order-plan-edit/verify.py 5\"}))"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c3","output":[{"type":"input_text","text":"Script completed\nWall time 0.1 seconds\nOutput:\n"},{"type":"input_text","text":"{\"chunk_id\":\"c250a7\",\"exit_code\":0,\"output\":\"\"}"},{"type":"input_text","text":"{\"chunk_id\":\"36e750\",\"exit_code\":0,\"output\":\"ok\"}"}]}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c4","name":"exec","status":"completed","input":"text(await tools.exec_command({cmd:\"false\"}))"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c4","output":"Script completed\n{\"exit_code\":1}"}}
{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c5","name":"exec","status":"completed","input":"echo hi"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c5","output":"Script completed\nno code"}}
`
	session, err := Parse(strings.NewReader(input), "rollout.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	allowed := findCall(t, session, "c1", 2)
	if allowed.ToolOrZero().State != model.Succeeded || allowed.ToolOrZero().StateEvidence != "exit_code 0" {
		t.Fatalf("allowed: %#v", allowed.Tool)
	}
	rejected := findCall(t, session, "c2", 4)
	if rejected.ToolOrZero().State != model.Failed || rejected.ToolOrZero().StateEvidence != "用户已拒绝" {
		t.Fatalf("rejected: %#v", rejected.Tool)
	}
	ran := findCall(t, session, "c3", 6)
	if ran.ToolOrZero().State != model.Succeeded || ran.ToolOrZero().StateEvidence != "exit_code 0" {
		t.Fatalf("script exit 0: %#v", ran.Tool)
	}
	failed := findCall(t, session, "c4", 8)
	if failed.ToolOrZero().State != model.Failed || failed.ToolOrZero().StateEvidence != "exit_code 1" {
		t.Fatalf("script exit 1: %#v", failed.Tool)
	}
	plain := findCall(t, session, "c5", 10)
	if plain.ToolOrZero().State != model.Succeeded || plain.ToolOrZero().StateEvidence != "script completed" {
		t.Fatalf("script without exit code: %#v", plain.Tool)
	}
}

func TestPendingWarningClearsWhenResultArrives(t *testing.T) {
	p := NewParser("x.jsonl")
	lines := []string{
		`{"type":"session_meta","payload":{"session_id":"s"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"c1","name":"exec","input":"echo hi"}}`,
	}
	for i, line := range lines {
		if _, err := p.Feed([]byte(line), uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	session, err := p.Session()
	if err != nil || len(session.Warnings) != 1 || !strings.Contains(session.Warnings[0], "has no result") {
		t.Fatalf("before result: %#v %v", session.Warnings, err)
	}
	if _, err := p.Feed([]byte(`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"c1","output":"hi"}}`), 3); err != nil {
		t.Fatal(err)
	}
	session, err = p.Session()
	if err != nil || len(session.Warnings) != 0 || session.Events[0].ToolOrZero().Output != "hi" {
		t.Fatalf("after result: warnings=%#v event=%#v err=%v", session.Warnings, session.Events, err)
	}
}

func TestChunkedSessionMatchesFullParse(t *testing.T) {
	raw, err := os.ReadFile("../testdata/codex/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	full, err := Parse(bytes.NewReader(raw), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	parser := NewParser("x.jsonl")
	reader := bufio.NewReader(bytes.NewReader(raw))
	var mid model.Session
	var midLen int
	lineNo := uint64(0)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 {
			lineNo++
			if _, err := parser.Feed(line, lineNo); err != nil {
				t.Fatal(err)
			}
			if lineNo == 6 {
				mid, err = parser.Session()
				if err != nil {
					t.Fatal(err)
				}
				midLen = len(mid.Events)
			}
		}
		if readErr != nil {
			break
		}
	}
	got, err := parser.Session()
	if err != nil {
		t.Fatal(err)
	}
	if len(mid.Events) != midLen {
		t.Fatalf("earlier view grew from %d to %d", midLen, len(mid.Events))
	}
	if len(got.Events) != len(full.Events) || len(got.Warnings) != len(full.Warnings) {
		t.Fatalf("events %d/%d warnings %d/%d", len(got.Events), len(full.Events), len(got.Warnings), len(full.Warnings))
	}
	for i := range full.Events {
		if got.Events[i].ID != full.Events[i].ID || got.Events[i].ToolOrZero().Output != full.Events[i].ToolOrZero().Output || got.Events[i].ToolOrZero().State != full.Events[i].ToolOrZero().State {
			t.Fatalf("event %d:\n got %#v\nwant %#v", i, got.Events[i], full.Events[i])
		}
	}
	for i := range full.Warnings {
		if got.Warnings[i] != full.Warnings[i] {
			t.Fatalf("warning %d: %q != %q", i, got.Warnings[i], full.Warnings[i])
		}
	}
}

func TestDuplicateResultIsNotApplied(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c1","arguments":"{\"command\":\"pwd\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"one"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"two"}}
`
	session, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if session.Events[0].ToolOrZero().Output != "one" || session.Events[0].ToolOrZero().ResultLine != 3 {
		t.Fatalf("call: %#v", session.Events[0])
	}
	if len(session.Events) != 2 || session.Events[1].ToolOrZero().Output != "two" || session.Events[1].ToolOrZero().StateEvidence != "duplicate tool result; not applied" {
		t.Fatalf("events: %#v", session.Events)
	}
	if !containsWarning(session.Warnings, `duplicate tool result for call "c1"`) {
		t.Fatalf("warnings: %#v", session.Warnings)
	}
}

func TestDuplicateCallIDIsNotCorrelated(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c1","arguments":"{\"command\":\"pwd\"}"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c1","arguments":"{\"command\":\"ls\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"nope"}}
`
	session, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if session.Events[0].ToolOrZero().Output != "" || session.Events[1].ToolOrZero().Output != "" {
		t.Fatalf("calls were paired despite a reused id: %#v", session.Events[:2])
	}
	if len(session.Events) != 3 || session.Events[2].ToolOrZero().Output != "nope" || session.Events[2].ToolOrZero().Name != "" {
		t.Fatalf("result: %#v", session.Events)
	}
	if !containsWarning(session.Warnings, `duplicate tool call id "c1"`) || !containsWarning(session.Warnings, "left unpaired") {
		t.Fatalf("warnings: %#v", session.Warnings)
	}
}

func TestObjectArgumentsArePreserved(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c1","arguments":{"command":"cat .env"}}}
`
	session, err := Parse(strings.NewReader(input), "x.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Events) != 1 || session.Events[0].ToolOrZero().Input != `{"command":"cat .env"}` {
		t.Fatalf("input: %#v", session.Events)
	}
}

func TestInvalidLinesStayVisibleWhenFormatIsUnknown(t *testing.T) {
	session, err := Parse(strings.NewReader("not json\n"), "x.jsonl")
	if err == nil {
		t.Fatal("expected unrecognized format")
	}
	if len(session.Events) != 1 || session.Events[0].Source.Line != 1 || session.Events[0].Type != model.ParseWarning {
		t.Fatalf("session: %#v", session)
	}
}

func TestSyntheticCodexFixture(t *testing.T) {
	session, err := ParseFile("../testdata/codex/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if session.ID != "fixture-session" || session.Agent != "codex" || session.Version != "0.0.0-fixture" {
		t.Fatalf("session: %+v", session)
	}
	if len(session.Turns) != 1 || session.Turns[0].Status != "completed" || session.Turns[0].Model != "fixture-model" {
		t.Fatalf("turns: %#v", session.Turns)
	}
	call1 := findCall(t, session, "call-1", 5)
	if call1.ToolOrZero().Output != "hello" || call1.ToolOrZero().ResultLine != 8 || call1.ToolOrZero().State != model.Unknown {
		t.Fatalf("call-1: %#v", call1)
	}
	call2 := findCall(t, session, "call-2", 6)
	if call2.ToolOrZero().Input != `{"command":"cat .env"}` || call2.ToolOrZero().Output != "blocked" || call2.ToolOrZero().ResultLine != 13 {
		t.Fatalf("call-2: %#v", call2)
	}
	call3 := findCall(t, session, "call-3", 14)
	if call3.ToolOrZero().Output != "" || call3.ToolOrZero().State != model.Pending || call3.Time.Year() != 2020 {
		t.Fatalf("call-3: %#v", call3)
	}
	var previous uint64
	for _, event := range session.Events {
		if event.Source.Line < previous {
			t.Fatalf("file order lost: %#v", session.Events)
		}
		previous = event.Source.Line
	}
	if !containsWarning(session.Warnings, "line 9: invalid JSON object") ||
		!containsWarning(session.Warnings, `duplicate tool result for call "call-1"`) ||
		!containsWarning(session.Warnings, `duplicate tool call id "call-1"`) ||
		!containsWarning(session.Warnings, `tool call "call-3" has no result`) {
		t.Fatalf("warnings: %#v", session.Warnings)
	}
	if len(session.Events) == 0 || !call3.Time.Before(session.Events[0].Time) {
		t.Fatal("fixture no longer has an out-of-order timestamp")
	}
	analyzed := analyze.Session(session)
	foundSensitive := false
	for _, signal := range analyzed.Signals {
		if signal.Kind == "sensitive_path" && strings.Contains(signal.Message, ".env") {
			foundSensitive = true
		}
	}
	if !foundSensitive {
		t.Fatalf("signals: %#v", analyzed.Signals)
	}
}

func findCall(t *testing.T, session model.Session, callID string, line uint64) model.Event {
	t.Helper()
	for _, event := range session.Events {
		if event.ToolOrZero().CallID == callID && event.ToolOrZero().Name != "" && event.Source.Line == line {
			return event
		}
	}
	t.Fatalf("missing call %s at line %d in %#v", callID, line, session.Events)
	return model.Event{}
}

func containsWarning(warnings []string, part string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, part) {
			return true
		}
	}
	return false
}
