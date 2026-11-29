package correlate

import (
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestPendingWarningsFollowOnlyNewAndPairedCalls(t *testing.T) {
	cursor := NewCursor()
	first := cursor.Apply(sessionWith(call("c1", "echo one", 2)))
	if len(first.Warnings) != 1 || !strings.Contains(first.Warnings[0], `tool call "c1" has no result`) {
		t.Fatalf("first: %#v", first.Warnings)
	}
	second := cursor.Apply(sessionWith(
		call("c1", "echo one", 2),
		call("c2", "echo two", 3),
	))
	if len(second.Warnings) != 2 || !strings.Contains(second.Warnings[0], `"c1"`) || !strings.Contains(second.Warnings[1], `"c2"`) {
		t.Fatalf("second: %#v", second.Warnings)
	}
	third := cursor.Apply(sessionWith(
		call("c1", "echo one", 2),
		call("c2", "echo two", 3),
		result("c1", "ok", 4),
	))
	if len(third.Warnings) != 1 || !strings.Contains(third.Warnings[0], `"c2"`) {
		t.Fatalf("after pair: %#v", third.Warnings)
	}
	if third.Events[0].ToolOrZero().Output != "ok" {
		t.Fatalf("paired call: %#v", third.Events[0])
	}
}

func TestGenericPairingNeverInterpretsProviderOutput(t *testing.T) {
	s := NewCursor().Apply(sessionWith(call("c", "go test ./...", 1), result("c", "Script completed\n{\"exit_code\":0}", 2)))
	if s.Events[0].Tool.State != model.Unknown {
		t.Fatal("generic correlator guessed provider semantics")
	}
}

func TestPairingAcceptsTypedEvidenceFromAnotherAdapterAndCopiesIt(t *testing.T) {
	r := result("c", "different provider's opaque response", 2)
	r.Tool.StateEvidence = "" // typed adapters need no legacy display string
	code := int64(0)
	r.Tool.Outcome = &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceToolResult, ExitCode: &code, Evidence: "provider terminal result"}
	s := NewCursor().Apply(sessionWith(call("c", "go test ./...", 1), r))
	if s.Events[0].Tool.State != model.Succeeded || s.Events[0].Tool.ResultLine != 2 {
		t.Fatalf("normalized outcome not applied: %+v", s.Events[0].Tool)
	}
	*s.Events[0].Tool.Outcome.ExitCode = 9
	if code != 0 {
		t.Fatal("correlator exposed mutable input outcome")
	}
}

func TestCursorResetRetainsAdapterInterpreter(t *testing.T) {
	interpret := func(call, result model.Event) *model.ToolOutcome {
		return &model.ToolOutcome{Kind: model.OutcomeTool, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, EvidenceKind: model.EvidenceToolResult, Evidence: "adapter result"}
	}
	c := NewCursorWithInterpreter(interpret)
	c.Apply(sessionWith(call("a", "first", 1), result("a", "opaque", 2)))
	c.Apply(sessionWith(call("b", "after reset", 1)))
	s := c.Apply(sessionWith(call("b", "after reset", 1), result("b", "opaque", 2)))
	if s.Events[0].Tool.State != model.Succeeded {
		t.Fatal("reset lost adapter semantics")
	}
}

func sessionWith(events ...model.Event) model.Session {
	return model.Session{Agent: "codex", Events: events}
}

func call(id, input string, line uint64) model.Event {
	return model.Event{
		ID: id, Type: model.ToolEvent, Source: model.SourceReference{Line: line},
		Tool: &model.ToolOperation{CallID: id, Name: "shell", Input: input, State: model.Pending},
	}
}

func result(id, output string, line uint64) model.Event {
	return model.Event{
		ID: id + "-result", Type: model.ToolEvent, Source: model.SourceReference{Line: line},
		Tool: &model.ToolOperation{CallID: id, Output: output, State: model.Unknown, StateEvidence: "tool output record"},
	}
}
