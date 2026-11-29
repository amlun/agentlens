package nativeui

import (
	"fmt"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// A result marker reports recorded facts, never guesses from output words.
// Wrapper completion, permission approval and command completion are distinct.
type monitorOutcomeMark struct{ Label, Glyph, State string }

func monitorEventOutcomeMark(event bindings.Event) monitorOutcomeMark {
	if event.Type != "tool" || event.Tool == nil {
		return monitorOutcomeMark{}
	}
	tool := event.Tool
	if tool.Name == "" {
		return monitorOutcomeMark{"未配对", "info", "unknown"}
	}
	state := monitorToolState(tool)
	if tool.Outcome != nil && tool.Outcome.Kind == "authorization" {
		switch state {
		case "succeeded":
			return monitorOutcomeMark{"已批准", "rules", "permission"}
		case "failed":
			return monitorOutcomeMark{"已拒绝", "stop", "failed"}
		default:
			return monitorOutcomeMark{"待确认", "pending", "unknown"}
		}
	}
	if state == "succeeded" && tool.Outcome != nil && tool.Outcome.Execution != nil {
		execution := tool.Outcome.Execution
		if execution.State == "failed" {
			return monitorOutcomeMark{"命令失败", "stop", "failed"}
		}
		if !execution.Complete || execution.State != "succeeded" || execution.Phase == "running" {
			return monitorOutcomeMark{"命令待结果", "pending", "unknown"}
		}
	}
	switch state {
	case "succeeded":
		return monitorOutcomeMark{"成功", "check", "succeeded"}
	case "failed":
		return monitorOutcomeMark{"失败", "stop", "failed"}
	case "pending", "running":
		return monitorOutcomeMark{"待结果", "pending", "pending"}
	case "completed":
		return monitorOutcomeMark{"已完成", "info", "unknown"}
	default:
		return monitorOutcomeMark{"未知", "info", "unknown"}
	}
}

func monitorOutcomeMarkColor(c *ui.Context, mark monitorOutcomeMark) ui.Color {
	p, t := designPalette(c), c.Theme()
	color := p.Muted
	switch mark.State {
	case "succeeded":
		color = t.Success
	case "failed":
		color = t.Danger
	case "pending":
		color = designSemanticColor(c, "warning")
	case "permission":
		color = designSemanticColor(c, "permission")
	}
	return designReadableColor(color, p.Text, p.Canvas, p.Sidebar, p.Card, p.Tint, t.SurfaceHover, t.SurfacePressed)
}

func monitorEventRelationHint(event bindings.Event) string {
	parts := []string{}
	if event.TurnID != "" {
		parts = append(parts, "同一任务："+event.TurnID)
	}
	if event.Tool != nil {
		if event.Tool.CallID != "" {
			parts = append(parts, "调用关联键："+event.Tool.CallID)
		}
		if event.Tool.ResultLine > 0 {
			parts = append(parts, fmt.Sprintf("调用已配对结果，第 %d 行", event.Tool.ResultLine))
		}
	}
	return strings.Join(parts, "；")
}

func monitorEventRecovery(session *bindings.SessionView, eventID string) string {
	if session == nil {
		return ""
	}
	for _, failure := range session.Digest.Failures {
		if failure.EventID == eventID && failure.Resolved {
			return failure.ResolvedByEventID
		}
	}
	return ""
}

func monitorEventConnected(events []bindings.Event, event bindings.Event) bool {
	if event.TurnID == "" {
		return false
	}
	for index, candidate := range events {
		if candidate.ID == event.ID {
			return index+1 < len(events) && events[index+1].TurnID == event.TurnID
		}
	}
	return false
}

// monitorEventResultHint is the one short fact a result pill can add: where
// the paired result lives. Turn and call keys stay in the message detail.
func monitorEventResultHint(event bindings.Event) string {
	if event.Tool != nil && event.Tool.ResultLine > 0 {
		return fmt.Sprintf("结果见 #L%d", event.Tool.ResultLine)
	}
	return ""
}
