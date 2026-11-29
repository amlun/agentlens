package model

import "testing"

func TestOutcomeSuccessRequiresExecutionTerminalAndCompleteEvidence(t *testing.T) {
	valid := ToolOutcome{Kind: OutcomeExecution, Phase: PhaseFinished, State: Succeeded, Complete: true, EvidenceKind: EvidenceExitCode}
	if !valid.SuccessfulExecution() {
		t.Fatal("valid execution evidence rejected")
	}
	for _, change := range []func(*ToolOutcome){
		func(o *ToolOutcome) { o.Phase = PhaseRunning },
		func(o *ToolOutcome) { o.Complete = false },
		func(o *ToolOutcome) { o.Kind = OutcomeAuthorization },
		func(o *ToolOutcome) { o.Kind = OutcomeInteraction },
		func(o *ToolOutcome) { o.Kind = OutcomeTool },
		func(o *ToolOutcome) { o.EvidenceKind = EvidenceApproval },
		func(o *ToolOutcome) { code := int64(1); o.ExitCode = &code },
	} {
		o := valid
		change(&o)
		if o.SuccessfulExecution() {
			t.Fatalf("unsafe execution success: %+v", o)
		}
	}
}
