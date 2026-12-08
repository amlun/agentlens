package bindings

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/model"
)

func BenchmarkSessionViewTurnReviews(b *testing.B) {
	for _, count := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("%d-events", count), func(b *testing.B) {
			s := model.Session{ID: "synthetic", Agent: "codex", CWD: "/tmp/synthetic"}
			for index := 0; index < count; index++ {
				turnID := fmt.Sprintf("turn-%d", index/100)
				if index%100 == 0 {
					s.Turns = append(s.Turns, model.Turn{ID: turnID, Status: "completed", StartedAt: time.Unix(int64(index), 0)})
				}
				event := model.Event{ID: fmt.Sprintf("event-%d", index), TurnID: turnID, Sequence: uint64(index + 1), Time: time.Unix(int64(index), 0), Source: model.SourceReference{Line: uint64(index + 1)}, Type: model.AssistantMessage, Text: "Synthetic bounded task review benchmark"}
				if index%10 == 0 {
					event.Type = model.ToolEvent
					code := int64(0)
					event.Tool = &model.ToolOperation{Name: "shell", Input: "go test ./...", State: model.Succeeded, Outcome: &model.ToolOutcome{Kind: model.OutcomeExecution, Phase: model.PhaseFinished, State: model.Succeeded, Complete: true, ExitCode: &code}}
				}
				s.Events = append(s.Events, event)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for index := 0; index < b.N; index++ {
				view := sessionView(s, SessionSummary{ID: s.ID})
				if len(view.Turns) != len(s.Turns) {
					b.Fatal("missing review turns")
				}
			}
		})
	}
}
