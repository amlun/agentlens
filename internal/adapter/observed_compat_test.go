package adapter

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestObservedScriptAndInteractionCompatibility(t *testing.T) {
	s, err := ParseFile("../testdata/codex/tool_result_compat.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	byCall := map[string]model.Event{}
	for _, e := range s.Events {
		if e.Tool != nil {
			byCall[e.Tool.CallID] = e
		}
	}
	for _, id := range []string{"build", "wait-build", "patch", "silent", "tool-result", "question"} {
		if byCall[id].Tool == nil || byCall[id].Tool.State != model.Succeeded {
			t.Fatalf("observed successful tool %s became unknown: %+v", id, byCall[id].Tool)
		}
	}
	build := byCall["build"].Tool
	if build.Outcome.Kind != model.OutcomeTool || build.Outcome.Execution == nil || build.Outcome.Execution.Phase != model.PhaseRunning || build.ResultLine != 5 || len(build.Outcome.EvidenceRefs) != 3 {
		t.Fatalf("script completion and process evidence conflated: %+v %+v", build, build.Outcome)
	}
	if byCall["question"].Tool.Outcome.Kind != model.OutcomeInteraction {
		t.Fatal("async interaction lost its contract")
	}
	if analyze.ComputeDigest(s).VerifyPassed != 0 {
		t.Fatal("script/interaction success became a passed command")
	}
}

func TestCellCompletionPatchesEarlierCallWithoutMutatingSnapshot(t *testing.T) {
	f, err := os.Open("../testdata/codex/tool_result_compat.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := NewParser("fixture.jsonl")
	scanner := bufio.NewScanner(f)
	var before model.Session
	for line := uint64(1); scanner.Scan(); line++ {
		if _, err := p.Feed(scanner.Bytes(), line); err != nil {
			t.Fatal(err)
		}
		if line == 3 {
			before, err = p.Session()
			if err != nil {
				t.Fatal(err)
			}
			p.TakeChanges()
		}
		if line == 5 {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	after, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	if before.Events[0].Tool.State == model.Succeeded || after.Events[0].Tool.State != model.Succeeded {
		t.Fatal("continuation did not preserve immutable snapshots")
	}
	patched := false
	for _, e := range p.TakeChanges() {
		if e.ID == before.Events[0].ID && e.Tool.State == model.Succeeded {
			patched = true
		}
	}
	if !patched {
		t.Fatal("continuation completion did not emit an incremental patch")
	}
}

func TestToolIdentityAndRecoverableProcessProgress(t *testing.T) {
	for _, name := range []string{"local_shell", "bash", "run_command"} {
		s := outcomeSession(t, name, `{"command":"go test ./..."}`, "Script completed\n{\"exit_code\":0}")
		if analyze.ComputeDigest(s).VerifyPassed != 1 {
			t.Fatalf("alias %s regressed", name)
		}
	}
	s := outcomeSession(t, "vendor.shell", `{}`, "Script completed\n{\"exit_code\":0}")
	if s.Events[0].Tool.State != model.Unknown {
		t.Fatal("unknown namespace inherited built-in semantics")
	}
	s = outcomeSession(t, "shell", `{"command":"echo require_escalated"}`, `{"accepted":false}`)
	if s.Events[0].Tool.State != model.Unknown {
		t.Fatal("command text was interpreted as an approval request")
	}
	s = outcomeSession(t, "shell", `{"command":"go test ./..."}`, "Script completed\n{\"session_id\":7,\"exit_code\":null}\n{\"session_id\":7,\"exit_code\":0}")
	if analyze.ComputeDigest(s).VerifyPassed != 1 {
		t.Fatal("terminal exit cannot resolve the same process's earlier null exit")
	}
}

func TestPermissionSyntaxSkipsTextAndComments(t *testing.T) {
	for _, input := range []string{`{"command":"echo require_escalated"}`, `text("sandbox_permissions: 'require_escalated'")`, `// sandbox_permissions: "require_escalated"`} {
		if permissionRequested(input) {
			t.Fatalf("text treated as permission: %s", input)
		}
	}
	for _, input := range []string{`{"sandbox_permissions":"require_escalated"}`, `text(await tools.exec_command({cmd:"mvn test",sandbox_permissions:"require_escalated"}))`} {
		if !permissionRequested(input) {
			t.Fatalf("real permission options missed: %s", input)
		}
	}
	for _, output := range []string{"Script completed\n{}", "Script completed\nOutput:\n", `{"ok":true,"result":"success"}`} {
		s := outcomeSession(t, "exec", "await tools.apply_patch()", output)
		if s.Events[0].Tool.State != model.Succeeded || s.Events[0].Tool.Outcome.Kind != model.OutcomeTool {
			t.Fatalf("valid script-tool completion lost: %s", output)
		}
	}
}

func TestContinuationAccumulatesProgressAndRetainsFailure(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, final string
		state               model.OperationState
	}{
		{"null progresses to terminal", `{"session_id":7,"exit_code":null}`, `{"session_id":7,"exit_code":0}`, model.Succeeded},
		{"failed chunk is retained", `{"exit_code":2}`, `{"exit_code":0}`, model.Failed},
		{"failed chunk survives malformed tail", `{"exit_code":2}`, `{"exit_code":`, model.Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewParser("progress.jsonl")
			lines := []string{
				`{"type":"session_meta","payload":{"session_id":"s"}}`,
				`{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"a","input":"await command()"}}`,
				`{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"a","output":"Script running with cell ID 12\nOutput:\n"}}`,
				`{"type":"response_item","payload":{"type":"function_call","name":"wait","call_id":"w1","arguments":"{\"cell_id\":\"12\"}"}}`,
				fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"w1","output":%q}}`, "Script running with cell ID 12\nOutput:\n"+tc.prefix),
				`{"type":"response_item","payload":{"type":"function_call","name":"wait","call_id":"w2","arguments":"{\"cell_id\":\"12\"}"}}`,
				fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":"w2","output":%q}}`, "Script completed\nOutput:\n"+tc.final),
			}
			for i, line := range lines {
				if _, err := p.Feed([]byte(line), uint64(i+1)); err != nil {
					t.Fatal(err)
				}
				if _, err := p.Session(); err != nil {
					t.Fatal(err)
				}
			}
			s, err := p.Session()
			if err != nil {
				t.Fatal(err)
			}
			if s.Events[0].Tool.State != tc.state || s.Events[0].Tool.ResultLine != 7 {
				t.Fatalf("accumulated cell result: %+v", s.Events[0].Tool)
			}
			if tc.state == model.Succeeded && !s.Events[0].Tool.Outcome.Execution.SuccessfulExecution() {
				t.Fatal("same-session terminal evidence was not accumulated")
			}
		})
	}
}

func TestWaitCannotCompleteAnUnrelatedCell(t *testing.T) {
	raw := `{"type":"session_meta","payload":{"session_id":"s"}}
{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec","call_id":"a","input":"await command()"}}
{"type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"a","output":"Script running with cell ID 12\nOutput:\n"}}
{"type":"response_item","payload":{"type":"function_call","name":"wait","call_id":"w","arguments":"{\"cell_id\":\"99\"}"}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"w","output":"Script completed\n{}"}}
`
	s, err := Parse(strings.NewReader(raw), "unrelated.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if s.Events[0].Tool.State == model.Succeeded {
		t.Fatal("unrelated wait completed the original call")
	}
}
