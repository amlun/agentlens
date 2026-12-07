package adapter

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestClaudeTranscriptParsingAndReview(t *testing.T) {
	s, err := ParseFile("../testdata/claude/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Agent != "claude" || s.ID != "claude-demo" || s.CWD != "/work/demo" || s.Version != "2.1.0" {
		t.Fatalf("metadata: %+v", s)
	}
	if s.Coverage.Unknown != 0 || len(s.Warnings) != 0 {
		t.Fatalf("coverage: %+v warnings %v", s.Coverage, s.Warnings)
	}
	if len(s.Turns) != 1 || s.Turns[0].Model != "claude-example" || s.Turns[0].Status != "completed" || s.Turns[0].StartedAt.IsZero() || s.Turns[0].EndedAt.IsZero() {
		t.Fatalf("turns: %+v", s.Turns)
	}
	if s.Usage.Input != 620 || s.Usage.CachedInput != 570 || s.Usage.CacheWrite != 20 || s.Usage.Output != 60 || s.Usage.Basis != "claude_message_usage" {
		t.Fatalf("usage: %+v", s.Usage)
	}
	d := analyze.ComputeDigest(s)
	if d.Objective != "Fix the sample and run its tests" || d.TotalTools != 4 || d.FilesModified != 1 || d.FilesRead != 0 || len(d.Files) != 1 || d.Files[0].Reads != 1 || d.VerifyRuns != 2 || d.VerifyPassed != 1 || d.UnresolvedFailures != 0 || d.ResolvedFailures != 1 {
		t.Fatalf("digest: %+v", d)
	}
	var last uint64
	users, thinking := 0, 0
	for _, e := range s.Events {
		if e.Sequence <= last {
			t.Fatalf("content blocks need distinct monotonic cursors: %+v", e)
		}
		last = e.Sequence
		if e.Source.Format != "claude" || e.Source.Length == 0 || e.Source.Digest == [16]byte{} {
			t.Fatalf("source evidence: %+v", e.Source)
		}
		if e.Type == model.UserMessage {
			users++
		}
		if e.Type == model.ReasoningSummary {
			thinking++
		}
		if e.Tool != nil {
			if e.Tool.ResultLine == 0 || e.Tool.ResultSource.Length == 0 || e.ProjectionKind != model.ProjectionRequest {
				t.Fatalf("tool pairing: %+v", e)
			}
			if e.TurnID != "user-demo" {
				t.Fatalf("result became a new turn: %+v", e)
			}
		}
	}
	if users != 1 || thinking != 1 {
		t.Fatalf("message counts: users %d thinking %d", users, thinking)
	}
}

func TestClaudeIncrementalSnapshotsMatchFullParse(t *testing.T) {
	raw, err := os.ReadFile("../testdata/claude/basic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	full, err := Parse(bytes.NewReader(raw), "claude.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParserFor("claude.jsonl", bytes.Split(raw, []byte{'\n'})[0])
	if err != nil {
		t.Fatal(err)
	}
	var offset int64
	var previous model.Session
	patched := false
	for i, line := range bytes.SplitAfter(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		if _, err := FeedAt(p, line, uint64(i+1), offset, offset+int64(len(line))); err != nil {
			t.Fatal(err)
		}
		offset += int64(len(line))
		before := append([]model.Turn(nil), previous.Turns...)
		s, err := p.Session()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(before, previous.Turns) {
			t.Fatal("earlier turn snapshot mutated")
		}
		for _, changed := range p.TakeChanges() {
			if changed.Tool != nil && changed.Tool.ResultLine > changed.Source.Line {
				patched = true
			}
		}
		previous = s
	}
	if !reflect.DeepEqual(full, previous) {
		t.Fatalf("incremental differs from full parse\nfull: %+v\nstream: %+v", full, previous)
	}
	if !patched {
		t.Fatal("tool results never patched existing requests")
	}
}

func TestClaudeOutcomeUsesProtocolNotOutput(t *testing.T) {
	for _, tc := range []struct {
		name, tool, input, result, meta string
		state                           model.OperationState
		kind                            model.OutcomeKind
	}{
		{"foreground Bash", "Bash", `{}`, `{"is_error":false,"content":"ok"}`, `{"stdout":"ok","interrupted":false}`, model.Succeeded, model.OutcomeExecution},
		{"failed Bash", "Bash", `{}`, `{"is_error":true,"content":"Exit code 1"}`, `"Error"`, model.Failed, model.OutcomeExecution},
		{"stdout cannot prove success", "Bash", `{}`, `{"content":"exit_code: 0"}`, `{"stdout":"exit_code: 0"}`, model.Unknown, model.OutcomeExecution},
		{"null error flag is unknown", "Bash", `{}`, `{"is_error":null}`, `{}`, model.Unknown, model.OutcomeExecution},
		{"empty stdout can succeed", "Bash", `{}`, `{"is_error":false,"content":""}`, `{"stdout":"","stderr":""}`, model.Succeeded, model.OutcomeExecution},
		{"stderr is not failure", "Bash", `{}`, `{"is_error":false}`, `{"stderr":"warning"}`, model.Succeeded, model.OutcomeExecution},
		{"background launch is not verification", "Bash", `{"run_in_background":true}`, `{"is_error":false}`, `{}`, model.Unknown, model.OutcomeExecution},
		{"automatic background", "Bash", `{}`, `{"is_error":false}`, `{"backgroundTaskId":"task-1"}`, model.Unknown, model.OutcomeExecution},
		{"interrupted", "Bash", `{}`, `{"is_error":false}`, `{"interrupted":true}`, model.Failed, model.OutcomeExecution},
		{"explicit exit code", "Bash", `{}`, `{"is_error":false}`, `{"exitCode":2}`, model.Failed, model.OutcomeExecution},
		{"read defaults to non-error", "Read", `{}`, `{"content":"file"}`, `{"type":"text"}`, model.Succeeded, model.OutcomeTool},
		{"question is interaction", "AskUserQuestion", `{}`, `{"content":"answer"}`, `{}`, model.Succeeded, model.OutcomeInteraction},
		{"MCP output is opaque", "mcp__example__run", `{}`, `{"content":"{\"exit_code\":0}"}`, `{}`, model.Succeeded, model.OutcomeTool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			call := claudeCall{name: tc.tool, background: claudeBool(object([]byte(tc.input))["run_in_background"])}
			o := claudeOutcome(call, object([]byte(tc.result)), object([]byte(tc.meta)))
			if o.OperationState() != tc.state || o.Kind != tc.kind {
				t.Fatalf("outcome: %+v", o)
			}
			if tc.kind != model.OutcomeExecution && o.SuccessfulExecution() {
				t.Fatal("non-process result became successful verification")
			}
		})
	}
}

func TestClaudeContextMediaUnknownAndInterrupt(t *testing.T) {
	input := `{"type":"file-history-snapshot","snapshot":{}}
{"type":"user","uuid":"local","sessionId":"s","message":{"content":"<command-name>/clear</command-name>"}}
{"type":"user","uuid":"compact","sessionId":"s","isCompactSummary":true,"message":{"content":[{"type":"text","text":"Earlier context"}]}}
{"type":"user","uuid":"u","sessionId":"s","cwd":"/work","message":{"content":[{"type":"text","text":"Explain the picture"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"SECRET_BINARY_PAYLOAD"}}]}}
{"type":"assistant","uuid":"a","sessionId":"s","message":{"id":"m","content":[{"type":"redacted_thinking","data":"SECRET_THINKING"},{"type":"future_block","data":"FUTURE_BINARY"}],"usage":{"input_tokens":1,"output_tokens":2}}}
{"type":"system","sessionId":"s","subtype":"compact_boundary"}
bad json
{"type":"user","uuid":"i","sessionId":"s","message":{"content":"[Request interrupted by user]"}}
{"type":"system","sessionId":"s","subtype":"turn_duration"}
{"type":"attachment","sessionId":"s","attachment":{"type":"file"}}
{"type":"assistant","uuid":"err","sessionId":"s","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"API unavailable"}],"usage":{"input_tokens":99999}}}
`
	s, err := Parse(strings.NewReader(input), "source.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Turns) != 1 || s.Turns[0].Status != "aborted" {
		t.Fatalf("turns: %+v", s.Turns)
	}
	if s.Coverage.Unknown != 1 || len(s.Coverage.UnknownTypes) != 1 || s.Usage.Input != 1 || len(s.Warnings) != 1 {
		t.Fatalf("metadata: %+v", s)
	}
	if analyze.FirstObjective(s.Events, 100) != "Explain the picture" {
		t.Fatal("context became the objective")
	}
	all, _ := json.Marshal(s.Events)
	for _, secret := range []string{"SECRET_BINARY_PAYLOAD", "SECRET_THINKING", "FUTURE_BINARY"} {
		if bytes.Contains(all, []byte(secret)) {
			t.Fatal("binary or redacted content leaked")
		}
	}
}

func TestClaudeNextUserRequestClosesPriorOpenTurnAsUnknown(t *testing.T) {
	input := strings.Join([]string{
		"{\"type\":\"user\",\"uuid\":\"request-one\",\"timestamp\":\"2026-12-01T10:00:00Z\",\"sessionId\":\"synthetic\",\"message\":{\"content\":\"First synthetic task\"}}",
		"{\"type\":\"assistant\",\"uuid\":\"reply-one\",\"timestamp\":\"2026-12-01T10:00:01Z\",\"sessionId\":\"synthetic\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"Partial response\"}]}}",
		"{\"type\":\"user\",\"uuid\":\"request-two\",\"timestamp\":\"2026-12-01T10:01:00Z\",\"sessionId\":\"synthetic\",\"message\":{\"content\":\"Second synthetic task\"}}",
		"{\"type\":\"assistant\",\"uuid\":\"reply-two\",\"timestamp\":\"2026-12-01T10:01:01Z\",\"sessionId\":\"synthetic\",\"message\":{\"content\":[{\"type\":\"text\",\"text\":\"Finished response\"}],\"stop_reason\":\"end_turn\"}}",
	}, "\n")
	s, err := Parse(strings.NewReader(input), "synthetic.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Turns) != 2 {
		t.Fatalf("got %d turns, want two: %+v", len(s.Turns), s.Turns)
	}
	first, second := s.Turns[0], s.Turns[1]
	if first.ID != "request-one" || first.Status != "unknown" || first.EndedAt.Format(time.RFC3339) != "2026-12-01T10:01:00Z" {
		t.Fatalf("prior open turn should close at next request without claiming success: %+v", first)
	}
	if second.ID != "request-two" || second.Status != "completed" {
		t.Fatalf("next turn was not tracked independently: %+v", second)
	}
	for _, event := range s.Events {
		if event.TurnID == first.ID && event.Type == model.Lifecycle && event.Text == "task_complete" {
			t.Fatal("an implicit boundary must not create success lifecycle evidence")
		}
	}
}

func TestClaudeDeduplicatesUsageAndRepeatedContent(t *testing.T) {
	input := `{"type":"user","sessionId":"s","uuid":"u","message":{"content":"Hello"}}
{"type":"assistant","sessionId":"s","uuid":"a1","message":{"id":"m","content":[{"type":"text","text":"Hello"}],"usage":{"input_tokens":10,"output_tokens":1}}}
{"type":"assistant","sessionId":"s","uuid":"a2","message":{"id":"m","content":[{"type":"text","text":"Hello"},{"type":"tool_use","id":"c","name":"Read","input":{"file_path":"sample.go"}}],"usage":{"input_tokens":10,"output_tokens":5}}}
{"type":"assistant","sessionId":"s","uuid":"a2","message":{"id":"m","content":[{"type":"tool_use","id":"c","name":"Read","input":{"file_path":"sample.go"}}],"usage":{"input_tokens":10,"output_tokens":5}}}
{"type":"user","sessionId":"s","uuid":"r","message":{"content":[{"type":"tool_result","tool_use_id":"c","content":"sample"}]}}
`
	s, err := Parse(strings.NewReader(input), "s.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Usage.Input != 10 || s.Usage.Output != 5 || len(s.Turns) != 1 || analyze.ComputeDigest(s).TotalTools != 1 || len(s.Warnings) != 0 {
		t.Fatalf("dedup: %+v", s)
	}
	texts := 0
	for _, e := range s.Events {
		if e.Type == model.AssistantMessage {
			texts++
		}
	}
	if texts != 1 {
		t.Fatalf("assistant message repeated %d times", texts)
	}
}

func TestClaudeSubagentHasAnIndependentIdentity(t *testing.T) {
	input := `{"type":"user","sessionId":"parent","isSidechain":true,"agentId":"one","uuid":"u","message":{"content":"Inspect the sample"}}` + "\n"
	parent, err := Parse(strings.NewReader(input), "/logs/parent.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	child, err := Parse(strings.NewReader(input), "/logs/parent/subagents/agent-one.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if parent.ID == child.ID || child.ID != "parent/agent-one" || len(child.Events) == 0 || child.Events[0].SessionID != child.ID {
		t.Fatalf("subagent identity: parent %q child %+v", parent.ID, child)
	}
}
