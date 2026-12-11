package adapter

import (
	"fmt"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func feedOutcomeRecord(t *testing.T, p *CodexParser, record string) model.Session {
	t.Helper()
	if _, err := p.Feed([]byte(record), p.lineNo+1); err != nil {
		t.Fatal(err)
	}
	s, err := p.Session()
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func processRecord(id string, exit int) string {
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","process_id":%q,"status":"completed","exit_code":%d,"command":["test"]}}}`, id, exit)
}
func processCallRecord(id, name, input string) string {
	return fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call","call_id":%q,"name":%q,"arguments":%q}}`, id, name, input)
}
func processResultRecord(id, output string) string {
	return fmt.Sprintf(`{"type":"response_item","payload":{"type":"function_call_output","call_id":%q,"output":%q}}`, id, output)
}
func callOutcome(t *testing.T, s model.Session, id string) *model.ToolOutcome {
	t.Helper()
	for _, e := range s.Events {
		if e.Tool != nil && e.Tool.CallID == id {
			return e.Tool.Outcome
		}
	}
	t.Fatalf("missing call %s", id)
	return nil
}
func executionOf(o *model.ToolOutcome) *model.ToolOutcome {
	if o.Execution != nil {
		return o.Execution
	}
	return o
}

func TestCodexProcessCorrelationLateAndBatch(t *testing.T) {
	for _, incremental := range []bool{false, true} {
		for _, tc := range []struct{ name, tool, input, output string }{
			{"session only", "exec", "", "Script completed\n{\"session_id\":7}"},
			{"neighbor zero", "exec", "", "Script completed\n{\"session_id\":7}\n{\"exit_code\":0}"},
			{"truncated", "exec", "", "Script completed\n{\"session_id\":7}\n{\"output\":\"[truncated]"},
			{"text poll", "write_stdin", `{"session_id":7}`, "FAIL test example"},
			{"native", "exec_command", "", "Process running with session ID 7"},
		} {
			t.Run(fmt.Sprintf("%s/incremental=%v", tc.name, incremental), func(t *testing.T) {
				p := NewCodexParser("synthetic.jsonl")
				records := []string{`{"type":"session_meta","payload":{"session_id":"s"}}`, processCallRecord("c", tc.tool, tc.input), processResultRecord("c", tc.output), processRecord("7", 1)}
				var before model.Session
				for i, r := range records {
					if incremental {
						before = feedOutcomeRecord(t, p, r)
						if i == 2 {
							o := executionOf(callOutcome(t, before, "c"))
							if o.State == model.Succeeded {
								t.Fatalf("premature success: %+v", o)
							}
						}
					} else {
						if _, err := p.Feed([]byte(r), uint64(i+1)); err != nil {
							t.Fatal(err)
						}
					}
				}
				s := before
				if !incremental {
					var err error
					s, err = p.Session()
					if err != nil {
						t.Fatal(err)
					}
				}
				o := executionOf(callOutcome(t, s, "c"))
				if o.State != model.Failed || o.ExitCode == nil || *o.ExitCode != 1 {
					t.Fatalf("runtime exit missing: %+v", o)
				}
				if incremental {
					found := false
					for _, e := range p.TakeChanges() {
						if e.Tool != nil && e.Tool.CallID == "c" {
							found = true
						}
					}
					if !found {
						t.Fatal("late update absent from TakeChanges")
					}
				}
			})
		}
	}
}

func TestCodexProcessReuseAndPollError(t *testing.T) {
	p := NewCodexParser("synthetic.jsonl")
	feedOutcomeRecord(t, p, `{"type":"session_meta","payload":{"session_id":"s"}}`)
	feedOutcomeRecord(t, p, processRecord("7", 0)) // Completed reuse before any sighting.
	feedOutcomeRecord(t, p, processCallRecord("c", "exec", ""))
	s := feedOutcomeRecord(t, p, processResultRecord("c", "Script completed\n{\"session_id\":7}"))
	o := executionOf(callOutcome(t, s, "c"))
	if o.State != model.Unknown || o.Phase != model.PhaseFinished || !o.Complete || o.Evidence != "missing process-exit evidence" {
		t.Fatalf("earlier reuse used: %+v", o)
	}
	s = feedOutcomeRecord(t, p, processRecord("7", 1))
	o = executionOf(callOutcome(t, s, "c"))
	if o.ExitCode == nil || *o.ExitCode != 1 {
		t.Fatalf("later reuse not used: %+v", o)
	}
	feedOutcomeRecord(t, p, processCallRecord("poll", "write_stdin", `{"session_id":7}`))
	s = feedOutcomeRecord(t, p, processResultRecord("poll", "Unknown process id 7"))
	if callOutcome(t, s, "poll").State != model.Failed {
		t.Fatal("poll did not fail")
	}
	o = executionOf(callOutcome(t, s, "c"))
	if o.ExitCode == nil || *o.ExitCode != 1 {
		t.Fatalf("poll erased exit: %+v", o)
	}
	// A new exec sighting is a separate lifetime, and must use its own completion.
	feedOutcomeRecord(t, p, processCallRecord("reuse", "exec", ""))
	s = feedOutcomeRecord(t, p, processResultRecord("reuse", "Script completed\n{\"session_id\":7}"))
	if executionOf(callOutcome(t, s, "reuse")).State != model.Unknown {
		t.Fatal("old lifetime reused")
	}
	s = feedOutcomeRecord(t, p, processRecord("7", 0))
	if executionOf(callOutcome(t, s, "reuse")).State != model.Succeeded {
		t.Fatal("new lifetime exit missing")
	}
	o = executionOf(callOutcome(t, s, "c"))
	if o.ExitCode == nil || *o.ExitCode != 1 {
		t.Fatalf("new lifetime erased earlier exit: %+v", o)
	}
}

func TestCodexScriptFailedHeaderWins(t *testing.T) {
	for _, name := range []string{"exec", "wait", "shell", "write_stdin"} {
		s := outcomeSession(t, name, `{"session_id":7}`, "\n  \nScript failed\n{\"exit_code\":0}")
		o := callOutcome(t, s, "c")
		if o.State != model.Failed || o.Evidence != "script failed" {
			t.Fatalf("%s: %+v", name, o)
		}
	}
}

func TestCodexAmbiguousRuntimeAndEmptyOutput(t *testing.T) {
	p := NewCodexParser("synthetic.jsonl")
	records := []string{`{"type":"session_meta","payload":{"session_id":"s"}}`, processCallRecord("c", "exec", ""), processResultRecord("c", "Script completed\n{\"session_id\":7}"), processRecord("7", 0), processRecord("7", 1)}
	for i, r := range records {
		if _, err := p.Feed([]byte(r), uint64(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	s, _ := p.Session()
	o := executionOf(callOutcome(t, s, "c"))
	if o.State != model.Unknown {
		t.Fatalf("ambiguous correlation guessed: %+v", o)
	}
	for _, name := range []string{"exec", "shell"} {
		s = outcomeSession(t, name, "", "Script completed\nOutput:\n")
		if executionOf(callOutcome(t, s, "c")).SuccessfulExecution() {
			t.Fatal("empty output proved success")
		}
	}
}

func TestCodexWaitCompletionRetainsRuntimeExit(t *testing.T) {
	p := NewCodexParser("synthetic.jsonl")
	feedOutcomeRecord(t, p, `{"type":"session_meta","payload":{"session_id":"s"}}`)
	feedOutcomeRecord(t, p, processCallRecord("c", "exec", ""))
	before := feedOutcomeRecord(t, p, processResultRecord("c", "Script running with cell ID 9\n{\"session_id\":7,\"status\":\"running\"}"))
	feedOutcomeRecord(t, p, processRecord("7", 1))
	feedOutcomeRecord(t, p, processCallRecord("w", "wait", `{"cell_id":"9"}`))
	s := feedOutcomeRecord(t, p, processResultRecord("w", "Script completed\n"))
	o := executionOf(callOutcome(t, s, "c"))
	if o.ExitCode == nil || *o.ExitCode != 1 || o.State != model.Failed || o.Phase != model.PhaseFinished {
		t.Fatalf("wait lost exit: %+v", o)
	}
	old := executionOf(callOutcome(t, before, "c"))
	if old.ExitCode != nil || old.Phase != model.PhaseRunning {
		t.Fatalf("old snapshot mutated: %+v", old)
	}
	if len(o.EvidenceRefs) == 0 {
		t.Fatal("runtime evidence source missing")
	}
}

func TestCodexRuntimeBetweenCallAndResult(t *testing.T) {
	for _, exit := range []int{0, 1} {
		t.Run(fmt.Sprintf("exit=%d", exit), func(t *testing.T) {
			p := NewCodexParser("synthetic.jsonl")
			feedOutcomeRecord(t, p, processRecord("7", 2)) // An older PID lifetime must be excluded.
			feedOutcomeRecord(t, p, processCallRecord("c", "exec", ""))
			feedOutcomeRecord(t, p, processRecord("7", exit))
			output := "Script completed\n{\"session_id\":7}\n{\"exit_code\":0}"
			if exit == 0 {
				output += "\n{\"session_id\":8}"
			}
			s := feedOutcomeRecord(t, p, processResultRecord("c", output))
			o := executionOf(callOutcome(t, s, "c"))
			if exit == 1 {
				if o.State != model.Failed || o.ExitCode == nil || *o.ExitCode != 1 {
					t.Fatalf("pre-result completion lost: %+v", o)
				}
				return
			}
			if o.State != model.Unknown || o.Evidence != "missing process-exit evidence" {
				t.Fatalf("neighbor exit completed pending session: %+v", o)
			}
			s = feedOutcomeRecord(t, p, processRecord("8", 0))
			o = executionOf(callOutcome(t, s, "c"))
			if !o.SuccessfulExecution() || o.ExitCode == nil || *o.ExitCode != 0 {
				t.Fatalf("aggregate completion lost: %+v", o)
			}
		})
	}
}

func TestCodexEmptyMetadataWithRuntime(t *testing.T) {
	for _, metadata := range []string{"{}", "[]", `[{"name":"test","description":"Tool catalog entry","parameters":{}}]`} {
		for _, beforeResult := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/before=%v", metadata, beforeResult), func(t *testing.T) {
				p := NewCodexParser("synthetic.jsonl")
				feedOutcomeRecord(t, p, processCallRecord("c", "exec", ""))
				if beforeResult {
					feedOutcomeRecord(t, p, processRecord("7", 0))
				}
				s := feedOutcomeRecord(t, p, processResultRecord("c", "Script completed\n"+metadata+"\n{\"session_id\":7}"))
				if !beforeResult {
					o := executionOf(callOutcome(t, s, "c"))
					if o.State != model.Unknown || o.Evidence != "missing process-exit evidence" {
						t.Fatalf("metadata proved success: %+v", o)
					}
					s = feedOutcomeRecord(t, p, processRecord("7", 0))
				}
				o := executionOf(callOutcome(t, s, "c"))
				if !o.SuccessfulExecution() || o.ExitCode == nil || *o.ExitCode != 0 {
					t.Fatalf("metadata erased completion: %+v", o)
				}
			})
		}
	}
}

func TestCodexFailedRuntimeEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, exitField, evidence string
		code                      *int64
	}{
		{"nonzero exit", `,"exit_code":1`, "exit_code 1", func() *int64 { n := int64(1); return &n }()},
		{"no exit", "", "status failed", nil},
		{"zero exit", `,"exit_code":0`, "result failed", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewCodexParser("synthetic.jsonl")
			feedOutcomeRecord(t, p, processCallRecord("c", "exec", ""))
			feedOutcomeRecord(t, p, processResultRecord("c", "Script completed\n{\"session_id\":7}"))
			s := feedOutcomeRecord(t, p, `{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","process_id":7,"status":"failed"`+tc.exitField+`}}}`)
			o := executionOf(callOutcome(t, s, "c"))
			if o.State != model.Failed || o.Phase != model.PhaseFinished || !o.Complete || o.Evidence != tc.evidence {
				t.Fatalf("unexpected runtime outcome: %+v", o)
			}
			if tc.code == nil {
				if o.ExitCode != nil || o.EvidenceKind != model.EvidenceProtocolError {
					t.Fatalf("status evidence changed: %+v", o)
				}
			} else if o.ExitCode == nil || *o.ExitCode != *tc.code || o.EvidenceKind != model.EvidenceExitCode {
				t.Fatalf("exit evidence missing: %+v", o)
			}
		})
	}
}
