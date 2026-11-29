package analyze

import (
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestRequestVerificationRequiresPairedExecutionEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, evidence string
		resultLine     uint64
		passed         int
	}{
		{"paired execution", "exit_code 0", 3, 1},
		{"unpaired request", "completed", 0, 0},
		{"approval only", "用户已允许", 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event := model.Event{
				ProjectionKind: model.ProjectionRequest,
				ID:             "request", Type: model.ToolEvent,
				Source: model.SourceReference{Record: "response_item/function_call", Line: 2},
				Tool: &model.ToolOperation{
					Name: "shell", Input: `{"command":"go test ./..."}`,
					State: model.Succeeded, StateEvidence: tc.evidence, ResultLine: tc.resultLine,
				},
			}
			d := ComputeDigest(model.Session{Events: []model.Event{event}})
			if d.VerifyRuns != 1 || d.VerifyPassed != tc.passed {
				t.Fatalf("runs=%d passed=%d, want runs=1 passed=%d", d.VerifyRuns, d.VerifyPassed, tc.passed)
			}
		})
	}
}

func TestTypedNonExecutionSuccessCannotPassOrRecoverVerification(t *testing.T) {
	for _, kind := range []model.OutcomeKind{model.OutcomeAuthorization, model.OutcomeInteraction, model.OutcomeTool} {
		failed := model.Event{ID: "f", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Failed}}
		next := model.Event{ID: "n", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Succeeded, Outcome: &model.ToolOutcome{Kind: kind, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceToolResult}}}
		d := ComputeDigest(model.Session{Events: []model.Event{failed, next}})
		if d.VerifyPassed != 0 || d.ResolvedFailures != 0 || d.UnresolvedFailures != 1 {
			t.Fatalf("%s was execution proof: %+v", kind, d)
		}
	}
}
