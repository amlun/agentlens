package adapter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestExecutionOutcomeIsIndependentOfApproval(t *testing.T) {
	for _, tc := range []struct {
		name, output, evidence string
		state                  model.OperationState
	}{
		{"allowed command succeeds", "Script completed\n{\"exit_code\":0}", "exit_code 0", model.Succeeded},
		{"allowed command fails", "Script completed\n{\"exit_code\":1}", "exit_code 1", model.Failed},
		{"one command in script fails", "Script completed\n{\"exit_code\":0}\n{\"exit_code\":2}", "exit_code 2", model.Failed},
		{"metadata beside a zero exit", "Script completed\n{\"exit_code\":0}\n{\"session_id\":123,\"output\":\"running\"}", "missing process-exit evidence", model.Unknown},
		{"metadata precedes a zero exit", "Script completed\n{\"session_id\":123}\n{\"exit_code\":0}", "missing process-exit evidence", model.Unknown},
		{"null exit code is incomplete", "Script completed\n{\"exit_code\":0}\n{\"session_id\":123,\"exit_code\":null}", "missing process-exit evidence", model.Unknown},
		{"unrecognized child prevents aggregate success", "Script completed\n{\"exit_code\":0}\n{\"output\":\"no exit code\"}", "tool output record", model.Unknown},
		{"running child prevents aggregate success", "Script completed\n[{\"exit_code\":0},{\"session_id\":123}]", "missing process-exit evidence", model.Unknown},
		{"empty object is not execution evidence", "Script completed\nWall time 0.1 seconds\nOutput:\n{}", "tool output record", model.Unknown},
		{"running script with no output", "Script running with cell ID 202\nWall time 31.0 seconds\nOutput:\n", "tool output record", model.Unknown},
		{"completed run with no output", "Script completed\nWall time 0.1 seconds\nOutput:\n", "tool output record", model.Unknown},
		{"script running with text stays unknown", "Script running with cell ID 1\nWall time 1.0 seconds\nOutput:\nstill going", "tool output record", model.Unknown},
		{"nested zero exit beside metadata", "Script completed\n{\"chunk_id\":\"9a375d\",\"session_id\":6737,\"output\":\"\"}\n{\"i\":0,\"result\":{\"status\":\"fulfilled\",\"value\":{\"chunk_id\":\"c3b547\",\"exit_code\":0,\"output\":\"Cloning\"}}}", "missing process-exit evidence", model.Unknown},
		{"nested non-zero exit still fails", "Script completed\n{\"chunk_id\":\"9a375d\",\"session_id\":6737,\"output\":\"\"}\n{\"i\":0,\"result\":{\"status\":\"fulfilled\",\"value\":{\"exit_code\":1,\"output\":\"fail\"}}}", "exit_code 1", model.Failed},
		{"running command alone stays unknown", "Script completed\n{\"session_id\":123,\"output\":\"running\"}", "missing process-exit evidence", model.Unknown},
		{"wait chunk with empty output", "Script completed\nWall time 0.0 seconds\nOutput:\n{\"chunk_id\":\"a4f729\",\"wall_time_seconds\":1.002189375,\"session_id\":12310,\"original_token_count\":0,\"output\":\"\"}", "missing process-exit evidence", model.Unknown},
		{"array of completed commands", "Script completed\n[\n{\"exit_code\":0},\n{\"exit_code\":0}\n]", "exit_code 0", model.Succeeded},
		{"empty object beside a zero exit", "Script completed\n{}\n{\"exit_code\":0}", "exit_code 0", model.Succeeded},
		{"empty array after a zero exit", "Script completed\n{\"exit_code\":0}\n[]", "exit_code 0", model.Succeeded},
		{"empty object after a zero exit", "Script completed\n{\"exit_code\":0}\n{}", "exit_code 0", model.Succeeded},
		{"catalog after a zero exit", "Script completed\n{\"exit_code\":0}\n[{\"name\":\"test\",\"description\":\"Tool catalog entry\",\"parameters\":{}}]", "exit_code 0", model.Succeeded},
		{"empty array alone is not execution evidence", "Script completed\n[]", "tool output record", model.Unknown},
		{"catalog alone is not execution evidence", "Script completed\n[{\"name\":\"test\",\"description\":\"Tool catalog entry\"}]", "tool output record", model.Unknown},
		{"unknown array child prevents aggregate success", "Script completed\n[{\"exit_code\":0},{\"output\":\"no exit code\"}]", "tool output record", model.Unknown},
		{"tool result success without an exit code", "Script completed\n{\"ok\":true,\"result\":\"success\",\"revision\":355}", "tool output record", model.Unknown},
		{"truncated result", "Script completed\n{\"exit_code\":0}\n{\"session_id\":", "tool output record", model.Unknown},
		{"JSON in command output is opaque", "Script completed\n{\"exit_code\":0,\"output\":\"example: {\\\"exit_code\\\":2}\"}", "exit_code 0", model.Succeeded},
		{"accepted inside command output is opaque", "Script completed\n{\"output\":\"{\\\"accepted\\\":true}\"}", "tool output record", model.Unknown},
		{"finished session has an exit code", "Script completed\n{\"session_id\":123,\"exit_code\":0}", "exit_code 0", model.Succeeded},
		{"known failure with another command running", "Script completed\n{\"exit_code\":2}\n{\"session_id\":123}", "exit_code 2", model.Failed},
		{"approval without execution evidence", "User approved the request", "tool output record", model.Unknown},
		{"wrapper fails without execution evidence", "Script error: network unavailable", "script error", model.Failed},
		{"user refuses", "aborted by user", "用户已拒绝", model.Failed},
		{"approval accepted without execution", `{"accepted":true}`, "用户已允许", model.Unknown},
		{"approval declined", `{"accepted":false}`, "用户已拒绝", model.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" +
				`{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"c","arguments":"{\"command\":\"go test ./...\",\"sandbox_permissions\":\"require_escalated\"}"}}` + "\n" +
				fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":%q}}`, tc.output) + "\n"
			s, err := Parse(strings.NewReader(input), "outcome.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			tool := s.Events[0].ToolOrZero()
			if tool.State != tc.state || tool.StateEvidence != tc.evidence {
				t.Fatalf("outcome: %s (%s), want %s (%s)", tool.State, tool.StateEvidence, tc.state, tc.evidence)
			}
		})
	}
}

func TestPairedRequestVerificationAndRecovery(t *testing.T) {
	input := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"failed","arguments":"{\"command\":\"go test ./...\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"failed","output":"Script completed\n{\"exit_code\":1}"}}
{"type":"response_item","payload":{"type":"function_call","name":"shell","call_id":"passed","arguments":"{\"command\":\"go test ./...\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"passed","output":"Script completed\n{\"exit_code\":0}"}}
`
	s, err := Parse(strings.NewReader(input), "verification.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	d := analyze.ComputeDigest(s)
	if d.VerifyRuns != 2 || d.VerifyPassed != 1 || d.ResolvedFailures != 1 || d.UnresolvedFailures != 0 {
		t.Fatalf("verification/recovery: runs=%d passed=%d resolved=%d unresolved=%d", d.VerifyRuns, d.VerifyPassed, d.ResolvedFailures, d.UnresolvedFailures)
	}
	if len(d.Failures) != 1 || d.Failures[0].ResolvedByEventID != s.Events[1].ID {
		t.Fatalf("recovery evidence: %+v", d.Failures)
	}
}
