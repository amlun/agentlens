package watch

import (
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestDeltaIncludesUpdatedEarlierToolCall(t *testing.T) {
	call := model.Event{ID: "call-1", Type: model.ToolEvent, Tool: &model.ToolOperation{CallID: "c1", State: model.Pending}}
	changed, snapshot := Delta(nil, []model.Event{call})
	if len(changed) != 1 {
		t.Fatalf("initial delta: %#v", changed)
	}
	updated := call
	tool := *call.Tool
	tool.Output = "done"
	tool.State = model.Succeeded
	updated.Tool = &tool
	changed, _ = Delta(snapshot, []model.Event{updated})
	if len(changed) != 1 || changed[0].ToolOrZero().Output != "done" {
		t.Fatalf("update delta: %#v", changed)
	}
}
