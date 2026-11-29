package text

import (
	"bytes"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/model"
)

func TestRenderTurnAndToolDetails(t *testing.T) {
	s := model.Session{
		Turns:  []model.Turn{{ID: "t1", Model: "gpt", Status: "completed"}},
		Events: []model.Event{{ID: "e1", TurnID: "t1", Type: model.ToolEvent, Source: model.SourceReference{Line: 7}, Tool: &model.ToolOperation{CallID: "c1", Name: "exec", Input: "echo hi", Output: "hi", State: model.Unknown, StateEvidence: "tool output record"}}},
	}
	var out bytes.Buffer
	if err := RenderTurn(&out, s, "t1", 40); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Turn t1 [completed]") || !strings.Contains(out.String(), "tool exec") {
		t.Fatalf("turn output: %s", out.String())
	}
	out.Reset()
	if err := RenderTool(&out, s, "c1", 40); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Evidence: tool output record") || !strings.Contains(out.String(), "Output: hi") {
		t.Fatalf("tool output: %s", out.String())
	}
}

func TestRenderCountsRunes(t *testing.T) {
	session := model.Session{
		ID:     "s",
		Agent:  "codex",
		Events: []model.Event{{Type: model.UserMessage, Text: "中文测试", Sequence: 1, Source: model.SourceReference{Line: 1}}},
	}
	var out bytes.Buffer
	if err := Render(&out, session, 2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "中文…") {
		t.Fatalf("output: %s", out.String())
	}
}

func TestRenderMarksRuntimeProjection(t *testing.T) {
	session := model.Session{
		ID:    "s",
		Agent: "codex",
		Events: []model.Event{{
			ProjectionKind: model.ProjectionRuntime,
			Type:           model.ToolEvent,
			Sequence:       4,
			Source:         model.SourceReference{Record: "item_completed/CommandExecution", Line: 4},
			Tool:           &model.ToolOperation{Name: "shell", State: model.Succeeded},
		}},
	}
	var out bytes.Buffer
	if err := Render(&out, session, 40); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "tool shell [succeeded runtime]") {
		t.Fatalf("output: %s", out.String())
	}
}
