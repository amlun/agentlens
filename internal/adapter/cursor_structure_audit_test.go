package adapter

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

// This observes the source independently of CursorParser. A parser that drops
// unfamiliar results must not make a local format audit look unchanged. Only
// counts leave this helper; payload text, keys, IDs and paths are never logged.
type cursorStructureAudit struct {
	Records, Requests, ExplicitRequestIDs int
	ToolRows, ResultBlocks, Unexpected    int
}

func inspectCursorTranscript(source io.Reader) (cursorStructureAudit, error) {
	var audit cursorStructureAudit
	reader := bufio.NewReader(source)
	for {
		line, err := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			audit.observe(line)
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return audit, nil
			}
			return audit, errors.New("Cursor source structure could not be read")
		}
	}
}

func (a *cursorStructureAudit) observe(line []byte) {
	a.Records++
	row := object(line)
	if row == nil {
		a.Unexpected++
		return
	}
	role := str(row["role"])
	if role == "tool" {
		a.ToolRows++
	}
	if role != "user" && role != "assistant" {
		valid := false
		switch str(row["type"]) {
		case "turn_ended":
			valid = cursorAuditString(row["status"]) && (cursorAuditKeys(row, "type", "status") || cursorAuditKeys(row, "type", "status", "error") && cursorAuditString(row["error"]))
		case "error":
			valid = cursorAuditKeys(row, "type", "error") && cursorAuditString(row["error"])
		}
		if !valid {
			a.Unexpected++
		}
	}
	message := object(row["message"])
	if role == "user" || role == "assistant" {
		if !cursorAuditKeys(row, "role", "message") || !cursorAuditKeys(message, "content") {
			a.Unexpected++
		}
	}
	if message == nil {
		return
	}
	var blocks []json.RawMessage
	if json.Unmarshal(message["content"], &blocks) != nil || blocks == nil {
		a.Unexpected++
		return
	}
	for _, raw := range blocks {
		block := object(raw)
		switch str(block["type"]) {
		case "text":
			if !cursorAuditKeys(block, "type", "text") || !cursorAuditString(block["text"]) {
				a.Unexpected++
			}
		case "tool_use":
			a.Requests++
			for _, key := range []string{"id", "tool_use_id", "tool_call_id", "call_id", "callId", "toolUseId", "toolCallId", "request_id", "requestId"} {
				if strings.TrimSpace(str(block[key])) != "" {
					a.ExplicitRequestIDs++
					break
				}
			}
			// input is opaque: IDs or result-shaped JSON inside tool arguments
			// are business data, not a transcript request/result protocol.
			if role != "assistant" || !cursorAuditKeys(block, "type", "name", "input") || !cursorAuditString(block["name"]) || !(cursorAuditString(block["input"]) || object(block["input"]) != nil) {
				a.Unexpected++
			}
		case "tool_result", "tool_output", "tool_response", "function_call_output", "custom_tool_call_output":
			a.ResultBlocks++
			a.Unexpected++
		default:
			a.Unexpected++
		}
	}
}

// These are the exact observed envelope/block keys, not an official protocol.
// New fields trigger a fresh structural review rather than silently passing.
func cursorAuditKeys(row record, keys ...string) bool {
	if len(row) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := row[key]; !ok {
			return false
		}
	}
	return true
}

func cursorAuditString(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '"'
}

func TestCursorSourceAuditObservesUnparsedStructures(t *testing.T) {
	for _, test := range []struct {
		name, source                  string
		requests, ids, tools, results int
		drift                         bool
	}{
		{name: "observed request", source: `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"path":"synthetic.txt"}}]}}`, requests: 1},
		{name: "string arguments", source: `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":"synthetic.txt"}]}}`, requests: 1},
		{name: "opaque arguments", source: `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Inspect","input":{"id":"business-id","type":"tool_result","output":"business-data","nested":{"tool_call_id":"business-id"}}}]}}`, requests: 1},
		{name: "explicit request identity", source: `{"role":"assistant","message":{"content":[{"type":"tool_use","id":"synthetic-call","name":"Read","input":{}}]}}`, requests: 1, ids: 1, drift: true},
		{name: "ignored tool row", source: `{"role":"tool","tool_call_id":"synthetic-call","message":{"content":[{"type":"tool_result","output":"synthetic"}]}}`, tools: 1, results: 1, drift: true},
		{name: "ignored user result", source: `{"role":"user","message":{"content":[{"type":"tool_result","tool_use_id":"synthetic-call","content":"synthetic"}]}}`, results: 1, drift: true},
		{name: "mixed user blocks", source: `{"role":"user","message":{"content":[{"type":"text","text":"synthetic"},{"type":"tool_result","output":"synthetic"}]}}`, results: 1, drift: true},
		{name: "unknown block", source: `{"role":"assistant","message":{"content":[{"type":"future-evidence","text":"synthetic"}]}}`, drift: true},
		{name: "new envelope field", source: `{"role":"assistant","result":{"output":"synthetic"},"message":{"content":[{"type":"text","text":"synthetic"}]}}`, drift: true},
		{name: "text changed shape", source: `{"role":"assistant","message":{"content":[{"type":"text","text":{"output":"synthetic"}}]}}`, drift: true},
		{name: "input changed shape", source: `{"role":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":null}]}}`, requests: 1, drift: true},
		{name: "recorded lifecycle error", source: `{"type":"turn_ended","status":"error","error":"synthetic failure"}`},
		{name: "invalid JSON", source: `broken`, drift: true},
		{name: "nonobject", source: `[]`, drift: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := inspectCursorTranscript(strings.NewReader("\n" + test.source))
			if err != nil {
				t.Fatal(err)
			}
			if got.Records != 1 || got.Requests != test.requests || got.ExplicitRequestIDs != test.ids || got.ToolRows != test.tools || got.ResultBlocks != test.results || (got.Unexpected > 0) != test.drift {
				t.Fatalf("source-level structure counts differ: %+v", got)
			}
		})
	}
}

func TestCursorSourceAuditReadsLargeRecordsAndRedactsReadErrors(t *testing.T) {
	line := `{"role":"user","message":{"content":[{"type":"text","text":"` + strings.Repeat("synthetic ", 10000) + `"}]}}`
	got, err := inspectCursorTranscript(strings.NewReader(line + "\n\n" + line))
	if err != nil || got.Records != 2 || got.Unexpected != 0 {
		t.Fatalf("large or final unterminated record was lost: counts=%+v error=%v", got, err)
	}
	_, err = inspectCursorTranscript(iotest.ErrReader(errors.New("SYNTHETIC_PRIVATE_PATH")))
	if err == nil || strings.Contains(err.Error(), "SYNTHETIC_PRIVATE_PATH") {
		t.Fatal("source read failures must be reported without private reader details")
	}
}
