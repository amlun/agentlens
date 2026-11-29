package adapter

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func outcomeSession(t *testing.T, name, arguments, output string) model.Session {
	t.Helper()
	input := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" +
		fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call","name":%q,"call_id":"c","arguments":%q}}`, name, arguments) + "\n" +
		fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"c","output":%q}}`, output) + "\n"
	s, err := Parse(strings.NewReader(input), "outcome.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExecutionEvidenceRequiresEveryChildToFinish(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		state        model.OperationState
		phase        model.OutcomePhase
		complete     bool
	}{
		{"running script with no stdout", "Script running with cell ID 7\nWall time 31.0 seconds\nOutput:\n", model.Unknown, model.PhaseRunning, false},
		{"empty completed script", "Script completed\nWall time 1.0 seconds\nOutput:\n", model.Unknown, model.PhaseUnknown, false},
		{"running child with no stdout", "Script completed\n{\"session_id\":7,\"output\":\"\"}", model.Unknown, model.PhaseRunning, false},
		{"finished and running children", "Script completed\n[{\"exit_code\":0},{\"session_id\":7}]", model.Unknown, model.PhaseRunning, false},
		{"rejected child beside success", "Script completed\n[{\"status\":\"fulfilled\",\"value\":{\"exit_code\":0}},{\"status\":\"rejected\",\"reason\":{\"message\":\"spawn failed\"}}]", model.Failed, model.PhaseFinished, true},
		{"explicit negative result", "Script completed\n{\"ok\":false,\"error\":\"failed\"}", model.Failed, model.PhaseFinished, true},
		{"contradictory rejected exit zero", "Script completed\n{\"status\":\"rejected\",\"exit_code\":0}", model.Failed, model.PhaseFinished, true},
		{"contradictory running exit zero", "Script completed\n{\"status\":\"running\",\"exit_code\":0}", model.Unknown, model.PhaseRunning, false},
		{"fulfilled is transport success only", "Script completed\n{\"status\":\"fulfilled\",\"value\":{}}", model.Unknown, model.PhaseUnknown, false},
		{"success prefix then truncated child", "Script completed\n{\"exit_code\":0}\n{\"exit_code\":1", model.Unknown, model.PhaseUnknown, false},
		{"failure prefix then truncated child", "Script completed\n{\"exit_code\":2}\n{\"exit_code\":", model.Failed, model.PhaseUnknown, false},
		{"data payload is opaque", "Script completed\n{\"data\":{\"exit_code\":0}}", model.Unknown, model.PhaseUnknown, false},
		{"business JSON is not an envelope", `{"exit_code":0}`, model.Unknown, model.PhaseUnknown, false},
		{"unanchored script header is opaque", "program output\nScript completed\n{\"exit_code\":0}", model.Unknown, model.PhaseUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := outcomeSession(t, "shell", `{"command":"go test ./..."}`, tc.output)
			tool := s.Events[0].Tool
			if tool.State != tc.state || tool.Outcome == nil || tool.Outcome.Kind != model.OutcomeExecution || tool.Outcome.Phase != tc.phase || tool.Outcome.Complete != tc.complete {
				t.Fatalf("outcome: %+v %+v", tool, tool.Outcome)
			}
			d := analyze.ComputeDigest(s)
			if d.VerifyPassed != 0 {
				t.Fatalf("unsafe output became verification success: %+v", d)
			}
		})
	}
}

func TestLegacyExecutionEnvelopesAndNestedResults(t *testing.T) {
	for _, output := range []string{
		"Script completed\n{\"exit_code\":0}",
		"Script completed\r\nWall time 0.1 seconds\r\nOutput:\r\n{\"exit_code\":0,\"output\":\"\"}",
		"Script completed\n[{\"status\":\"fulfilled\",\"value\":{\"exit_code\":0}},{\"i\":1,\"result\":{\"status\":\"fulfilled\",\"value\":{\"exit_code\":0}}}]",
		"Script completed\n{\"session_id\":7}\n{\"session_id\":7,\"exit_code\":0}",
		"Chunk ID: 123\nWall time: 0.1 seconds\nProcess exited with code 0\nFinal output:\n{\"accepted\":false,\"exit_code\":1}",
		"Script completed\n{\"exit_code\":0,\"output\":{\"status\":\"rejected\",\"exit_code\":1}}",
	} {
		s := outcomeSession(t, "shell", `{"command":"go test ./..."}`, output)
		tool := s.Events[0].Tool
		if tool.State != model.Succeeded || !tool.Outcome.SuccessfulExecution() || tool.Outcome.ExitCode == nil || *tool.Outcome.ExitCode != 0 || analyze.ComputeDigest(s).VerifyPassed != 1 {
			t.Fatalf("supported execution envelope regressed: %q -> %+v %+v", output, tool, tool.Outcome)
		}
	}
	s := outcomeSession(t, "shell", `{"command":"go test ./..."}`, "Process exited with code 1\nFinal output:\nScript completed\n{\"exit_code\":0}")
	if s.Events[0].Tool.State != model.Failed {
		t.Fatal("stdout overrode native exit evidence")
	}
}

func TestAcceptanceIsScopedToToolContract(t *testing.T) {
	for _, tc := range []struct {
		name, args, output string
		kind               model.OutcomeKind
		state              model.OperationState
	}{
		{"shell", `{"command":"go test ./..."}`, `{"accepted":true}`, model.OutcomeExecution, model.Unknown},
		{"shell", `{"command":"go test ./..."}`, `{"accepted":false}`, model.OutcomeExecution, model.Unknown},
		{"shell", `{"command":"go test ./...","sandbox_permissions":"require_escalated"}`, `{"accepted":true}`, model.OutcomeAuthorization, model.Unknown},
		{"request_user_input", `{}`, `{"accepted":true}`, model.OutcomeInteraction, model.Succeeded},
		{"functions.request_user_input", `{}`, `{"accepted":false}`, model.OutcomeInteraction, model.Failed},
		{"future_tool", `{}`, `{"accepted":true}`, model.OutcomeTool, model.Unknown},
		{"future_tool", `{}`, "Script completed\n{\"exit_code\":0}", model.OutcomeTool, model.Unknown},
	} {
		s := outcomeSession(t, tc.name, tc.args, tc.output)
		tool := s.Events[0].Tool
		if tool.State != tc.state || tool.Outcome == nil || tool.Outcome.Kind != tc.kind {
			t.Fatalf("tool contract %s: %+v %+v", tc.name, tool, tool.Outcome)
		}
		if analyze.ComputeDigest(s).VerifyPassed != 0 {
			t.Fatal("non-execution outcome passed verification")
		}
	}
}

func TestRuntimeFileChangeAndCommandUseDifferentSuccessContracts(t *testing.T) {
	raw := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"FileChange","status":"completed","changes":{"main.go":{"type":"update"}}}}}
{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","status":"completed","exit_code":0,"command":["go","test","./..."]}}}
`
	s, err := Parse(strings.NewReader(raw), "runtime.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Events) != 2 || s.Events[0].Tool.State != model.Succeeded || s.Events[0].Tool.Outcome.Kind != model.OutcomeTool || !s.Events[1].Tool.Outcome.SuccessfulExecution() {
		t.Fatalf("runtime contracts: %+v", s.Events)
	}
	if analyze.ComputeDigest(s).VerifyPassed != 1 {
		t.Fatal("runtime command exit lost its verification semantics")
	}
	for _, name := range []string{"exec", "functions.exec", "functions.wait", "functions.exec_command", "functions.write_stdin"} {
		wrapped := outcomeSession(t, name, "opaque script", "Script completed\n{\"exit_code\":0}")
		if wrapped.Events[0].Tool.State != model.Succeeded || (wrapped.Events[0].Tool.Outcome.Kind == model.OutcomeExecution && !wrapped.Events[0].Tool.Outcome.SuccessfulExecution()) {
			t.Fatalf("namespace compatibility regressed for %s", name)
		}
	}
}

func TestUnfinishedResultCannotRecoverFailedVerification(t *testing.T) {
	for _, output := range []string{
		"Script running with cell ID 7\nOutput:\n",
		"Script completed\n[{\"exit_code\":0},{\"session_id\":7}]",
		`{"accepted":true}`,
	} {
		raw := `{"type":"session_meta","payload":{"session_id":"s"}}` + "\n" +
			`{"type":"response_item","payload":{"type":"function_call","call_id":"failed","name":"shell","arguments":"go test ./..."}}` + "\n" +
			`{"type":"response_item","payload":{"type":"function_call_output","call_id":"failed","output":"Script completed\n{\"exit_code\":1}"}}` + "\n" +
			`{"type":"response_item","payload":{"type":"function_call","call_id":"later","name":"shell","arguments":"go test ./..."}}` + "\n" +
			fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"later","output":%q}}`, output)
		s, err := Parse(strings.NewReader(raw), "recovery.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		d := analyze.ComputeDigest(s)
		if d.ResolvedFailures != 0 || d.UnresolvedFailures != 1 || d.VerifyPassed != 0 {
			t.Fatalf("unsafe outcome recovered a failure: %+v", d)
		}
	}
}
