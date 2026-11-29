package adapter

import (
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/analyze"
	"github.com/amlun/agentlens/internal/model"
)

func TestObservedCodexProjections(t *testing.T) {
	session, err := ParseFile("../testdata/codex/runtime.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if session.Version != "0.164.0" || session.Usage.Basis != "thread_snapshot" || session.Usage.Input != 20 || session.Usage.Output != 4 {
		t.Fatalf("usage: %+v", session.Usage)
	}
	var users, reasoning, systems, assistants, questions int
	var failed, succeeded *model.ToolOperation
	var fileChange model.ToolOperation
	for _, event := range session.Events {
		if strings.Contains(event.Text, "do not show") || strings.Contains(event.Text, "secret") || strings.Contains(event.ToolOrZero().Output, "secret") || strings.Contains(event.ToolOrZero().Input, "secret") {
			t.Fatalf("hidden or file content leaked into event %#v", event)
		}
		switch {
		case event.Type == model.UserMessage && event.Text == "read the notes":
			users++
		case event.Type == model.ReasoningSummary && event.Text == "look":
			reasoning++
		case event.Type == model.SystemMessage && event.Text == "policy":
			systems++
		case event.Type == model.AssistantMessage && event.Text == "done" && event.Source.Record == "message:final_answer":
			assistants++
		case event.Type == model.AssistantMessage && event.Text == "which file?":
			questions++
		case event.ToolOrZero().State == model.Failed:
			tool := event.ToolOrZero()
			failed = &tool
		case event.ToolOrZero().State == model.Succeeded && event.ToolOrZero().Name != "file_change":
			tool := event.ToolOrZero()
			succeeded = &tool
		case event.ToolOrZero().Name == "file_change":
			fileChange = event.ToolOrZero()
		}
	}
	if users != 1 || reasoning != 1 || systems != 1 || assistants != 1 || questions != 1 {
		t.Fatalf("projection counts user=%d reasoning=%d system=%d assistant=%d questions=%d events=%#v", users, reasoning, systems, assistants, questions, session.Events)
	}
	if failed == nil || !strings.Contains(failed.StateEvidence, "exit_code 1") || !strings.Contains(failed.Input, "rm -rf") {
		t.Fatalf("failed command: %#v", failed)
	}
	if succeeded == nil || len(succeeded.Paths) != 1 || succeeded.Paths[0].Direction != model.PathRead {
		t.Fatalf("succeeded command: %#v", succeeded)
	}
	if len(fileChange.Paths) != 1 || fileChange.Paths[0].Path != "/tmp/fixture/.env" || fileChange.Paths[0].Direction != model.PathWrite || fileChange.State != model.Succeeded || fileChange.StateEvidence != "status completed" {
		t.Fatalf("file change: %#v", fileChange)
	}
	if session.Coverage.Ignored < 4 || session.Coverage.Unknown != 0 {
		t.Fatalf("coverage: %+v", session.Coverage)
	}
	signals := analyze.Signals(session.Events)
	var sensitive, impact bool
	for _, signal := range signals {
		if signal.Kind == "sensitive_path" && signal.Rule == "sensitive_path.v1" && strings.Contains(signal.Message, ".env") {
			sensitive = true
		}
		if signal.Kind == "high_impact_command" && signal.Rule == "high_impact_command.v1" && strings.Contains(signal.Message, "rm -rf") {
			impact = true
		}
	}
	if !sensitive || !impact {
		t.Fatalf("signals: %#v", signals)
	}
}
