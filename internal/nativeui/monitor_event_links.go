package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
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
	if strings.EqualFold(event.Agent, "cursor") && tool.StateEvidence == "Cursor transcript records the request only" {
		return monitorOutcomeMark{i18n.T("result_not_recorded"), "info", "unknown"}
	}
	if tool.Name == "" {
		return monitorOutcomeMark{i18n.T("unpaired"), "info", "unknown"}
	}
	state := monitorToolState(tool)
	if tool.Outcome != nil && tool.Outcome.Kind == "authorization" {
		switch state {
		case "succeeded":
			return monitorOutcomeMark{i18n.T("approved"), "rules", "permission"}
		case "failed":
			return monitorOutcomeMark{i18n.T("denied"), "result-failure", "failed"}
		default:
			return monitorOutcomeMark{i18n.T("pending_confirmation"), "pending", "unknown"}
		}
	}
	if state == "succeeded" && tool.Outcome != nil && tool.Outcome.Execution != nil {
		execution := tool.Outcome.Execution
		if execution.State == "failed" {
			return monitorOutcomeMark{i18n.T("command_failed"), "result-failure", "failed"}
		}
		if !execution.Complete || execution.State != "succeeded" || execution.Phase == "running" {
			return monitorOutcomeMark{i18n.T("command_awaiting_result"), "pending", "unknown"}
		}
	}
	switch state {
	case "succeeded":
		return monitorOutcomeMark{i18n.T("succeeded"), "result-success", "succeeded"}
	case "failed":
		return monitorOutcomeMark{i18n.T("failed"), "result-failure", "failed"}
	case "pending", "running":
		return monitorOutcomeMark{i18n.T("awaiting_result"), "pending", "pending"}
	case "completed":
		return monitorOutcomeMark{i18n.T("completed"), "info", "unknown"}
	default:
		return monitorOutcomeMark{i18n.T("unknown"), "info", "unknown"}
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

// Recorded success and failure use a bordered badge and circular result glyphs;
// session lifecycle states keep their quiet capsules and instrument glyphs.
func monitorOutcomeBadge(c *ui.Context, key string, mark monitorOutcomeMark) ui.Element {
	color := monitorOutcomeMarkColor(c, mark)
	if mark.State != "succeeded" && mark.State != "failed" {
		return inspectorPill(c, key, mark.Label, mark.Glyph, color)
	}
	tone := monitorOutcomeBadgeTone(c, color)
	border := tone.Ink.Alpha(.55).Over(tone.Fill)
	if c.Preferences().HighContrast {
		border = tone.Ink
	}
	return ui.Row(c.Key(key)).Shrink(0).Height(20).Padding(0, 7).Gap(4).
		AlignItems(ui.Center).Radius(5).Border(1, border).Background(tone.Fill).Children(func() {
		designGlyph(c.Key(key+"-glyph"), mark.Glyph, 13, tone.Ink)
		ui.Text(c, mark.Label).SingleLine().FontWeight(700).FontSize(workbenchTextSize(c, 11)).TextColor(tone.Ink)
	})
}

func monitorOutcomeBadgeTone(c *ui.Context, color ui.Color) inspectorTone {
	p := designPalette(c)
	if c.Preferences().HighContrast {
		return inspectorToneFor(c, color)
	}
	fill := color.Alpha(.20).Over(p.Card)
	return inspectorTone{Ink: designReadableColor(color, p.Text, fill), Fill: fill}
}

func monitorEventRelationHint(event bindings.Event) string {
	parts := []string{}
	if event.TurnID != "" {
		parts = append(parts, i18n.T("same_turn")+event.TurnID)
	}
	if event.Tool != nil {
		if event.Tool.CallID != "" {
			parts = append(parts, i18n.T("call_correlation_key")+event.Tool.CallID)
		}
		if event.Tool.ResultLine > 0 {
			parts = append(parts, fmt.Sprintf(i18n.T("call_paired_with_result_line_d"), event.Tool.ResultLine))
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
		return fmt.Sprintf(i18n.T("result_at_l_d"), event.Tool.ResultLine)
	}
	if event.Tool != nil && strings.EqualFold(event.Agent, "cursor") && event.Tool.StateEvidence == "Cursor transcript records the request only" {
		return i18n.T("cursor_transcripts_only_record_tool_requests")
	}
	return ""
}
