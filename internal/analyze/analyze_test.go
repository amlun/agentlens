package analyze

import (
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func TestSignalsExtractSensitivePathFromJSON(t *testing.T) {
	events := []model.Event{{ID: "e1", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "Read", Input: `{"file_path":"/tmp/project/.env"}`}}}
	signals := Signals(events)
	if len(signals) != 1 || signals[0].Kind != "sensitive_path" || len(signals[0].Evidence) != 1 {
		t.Fatalf("signals: %#v", signals)
	}
}

func TestSignalsIgnoreSensitivePathMentionInWriteContent(t *testing.T) {
	events := []model.Event{{ID: "e1", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "Write", Input: `{"file_path":"/tmp/project/README.md","content":"mention .env in docs"}`}}}
	if signals := Signals(events); len(signals) != 0 {
		t.Fatalf("signals: %#v", signals)
	}
}

func TestSignalsFindSensitivePathInsideCommand(t *testing.T) {
	events := []model.Event{{ID: "e1", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: `{"command":"cat .env"}`}}}
	signals := Signals(events)
	if len(signals) != 1 || signals[0].Kind != "sensitive_path" || signals[0].Evidence[0] != "e1" {
		t.Fatalf("signals: %#v", signals)
	}
	if strings.Contains(signals[0].Message, "泄露") || strings.Contains(signals[0].Message, "已读取") {
		t.Fatalf("message overclaims: %s", signals[0].Message)
	}
}

func TestSignalsDetectExactRepeatedOperation(t *testing.T) {
	events := []model.Event{
		{ID: "e1", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec", Input: "cat README.md"}},
		{ID: "e2", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec", Input: "cat README.md"}},
	}
	signals := Signals(events)
	if len(signals) != 1 || signals[0].Kind != "repeated_operation" || signals[0].Count != 2 || signals[0].Rule != "repeated_operation.v1" {
		t.Fatalf("signals: %#v", signals)
	}
}

func TestHighImpactRequiresRecursiveForce(t *testing.T) {
	events := []model.Event{{ID: "e1", Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "shell", Input: "rm notes.txt"}}}
	if signals := Signals(events); len(signals) != 0 {
		t.Fatalf("signals: %#v", signals)
	}
	events[0].Tool.Input = "/bin/zsh -lc rm -rf /tmp/fixture"
	signals := Signals(events)
	if len(signals) != 1 || signals[0].Kind != "high_impact_command" || !strings.Contains(signals[0].Message, "rm -rf") {
		t.Fatalf("signals: %#v", signals)
	}
}

func TestRepeatedOperationRespectsTimeWindow(t *testing.T) {
	start := time.Date(2026, 11, 13, 0, 0, 0, 0, time.UTC)
	events := []model.Event{
		{ID: "e1", Time: start, Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec", Input: "ls"}},
		{ID: "e2", Time: start.Add(11 * time.Minute), Type: model.ToolEvent, Tool: &model.ToolOperation{Name: "exec", Input: "ls"}},
	}
	if signals := Signals(events); len(signals) != 0 {
		t.Fatalf("signals: %#v", signals)
	}
}
