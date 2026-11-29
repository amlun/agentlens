package nativeui

import (
	"encoding/json"
	"path"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

const monitorListSummaryLimit = 96

// monitorSummaryEventRow is the list-only presentation. Evidence remains in the
// original DTO and the inspector; no input/output, code card or fold lives here.
func (a *App) monitorSummaryEventRow(c *ui.Context, event bindings.Event, selected bool, visibleConnection ...bool) ui.Element {
	p := designPalette(c)
	presentation := monitorMessagePresentation(event)
	ink := designSemanticColor(c, presentation.Semantic)
	mark := monitorEventOutcomeMark(event)
	date, clock := monitorListEventTimeParts(event)
	a.mu.RLock()
	connected := monitorEventConnected(a.events, event)
	recovery := monitorEventRecovery(a.session, event.ID)
	a.mu.RUnlock()
	if len(visibleConnection) > 0 {
		connected = visibleConnection[0] && event.TurnID != ""
	}
	t := c.Theme()
	button := monitorQuietButton(c.Key("event-"+event.ID), "").Label("查看事件 "+event.ID).
		FillWidth().MinWidth(0).MinHeight(52).Padding(8, 10, 8, 8).Radius(8).AlignItems(ui.Start).
		BorderStartWidth(3).BorderColor(ui.Transparent).
		Description("在右侧查看详情").OnClick(func() { a.inspectTimelineEvent(event) })
	switch {
	case selected:
		button.Background(p.Tint).BorderColor(p.Accent)
	case mark.State == "failed" && recovery == "" && !c.Preferences().HighContrast:
		button.Background(t.Danger.Alpha(.06).Over(p.Canvas))
	}
	button.Children(func() {
		// Do not call Pressed/designFeedback on any child: all row regions
		// must reach the outer selection button, including icon and timestamp.
		ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(26).Shrink(0).AlignItems(ui.Center).Gap(3).Children(func() {
				tile := ui.Row(c.Key("summary-tile")).Size(26, 26).Shrink(0).Radius(7).AlignItems(ui.Center).Justify(ui.Center)
				if !c.Preferences().HighContrast {
					tile = tile.Background(ink.Alpha(.13).Over(p.Canvas))
				} else {
					tile = tile.Border(1, p.Rim)
				}
				tile.Children(func() {
					designGlyphElement(c.Key("summary-icon"), monitorEventIcon(event), 14, ink).Label("事件图标")
				})
				if connected {
					ui.Box(c.Key("turn-connection")).Label("同回合关联").Width(1.5).Grow(1).MinHeight(6).Radius(1).Background(p.Rim)
				}
			})
			// Two aligned lines: what happened and when; then its kind and the
			// recorded result. Time and result share one stable right edge.
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Justify(ui.Center).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c.Key("summary-text"), monitorListEventHeadline(event)).Grow(1).MinWidth(0).SingleLine().FontSize(13).TextColor(p.Text)
					ui.Row(c.Key("summary-time")).Label(monitorListEventTime(event)).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
						if date != "" && clock != "" {
							ui.Text(c.Key("summary-date"), monitorListShortDate(date)).Label(date).SingleLine().FontSize(11).TextColor(p.Muted)
						}
						shown := clock
						if shown == "" {
							shown = date
						}
						ui.Text(c.Key("summary-clock"), shown).SingleLine().Font("Menlo").FontSize(11).TextColor(p.Muted)
					})
				})
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Row(c.Key("summary-kind")).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c.Key("summary-kind-label"), monitorMessagePresentation(event).Label).Shrink(0).SingleLine().FontSize(11).FontWeight(500).TextColor(p.Muted)
						if event.Tool != nil && event.Tool.Name != "" && !strings.Contains(monitorMessagePresentation(event).Label, event.Tool.Name) {
							ui.Text(c.Key("summary-kind-tool"), event.Tool.Name).MinWidth(0).SingleLine().Font("Menlo").FontSize(10.5).TextColor(p.Muted.Alpha(.78))
						}
					})
					if recovery != "" {
						monitorQuietButton(c.Key("recovery-mark"), "").Label("查看恢复 " + event.ID).Shrink(0).Padding(0).Radius(10).Tooltip("跳到通过记录").OnClick(func() { a.jumpToEvent(recovery) }).Children(func() {
							inspectorPill(c, "recovery-pill", "已恢复", "check", inspectorStateColor(c, "succeeded"))
						})
					}
					if mark.Label != "" {
						color := inspectorStateColor(c, mark.State)
						ui.Row(c.Key("outcome-mark")).Label("结果标记 " + event.ID + " " + mark.Label).Shrink(0).Tooltip(monitorEventResultHint(event)).Children(func() {
							inspectorPill(c, "outcome-pill", mark.Label, mark.Glyph, color).Label("结果图标 " + event.ID)
						})
					}
				})
			})
		})
	})
	return button
}

// monitorListShortDate keeps the list quiet: month-day only, full value stays in
// the accessible label and tooltip.
func monitorListShortDate(date string) string {
	if len(date) == len("2006-01-02") {
		return date[5:]
	}
	return date
}

// monitorListEventHeadline is the summary without its leading category, which
// the secondary line already shows. Messages keep their full short summary.
func monitorListEventHeadline(event bindings.Event) string {
	summary := monitorListEventSummary(event)
	if event.Tool == nil {
		return summary
	}
	if _, rest, ok := strings.Cut(summary, " · "); ok && strings.TrimSpace(rest) != "" {
		return rest
	}
	return summary
}

// monitorListEventKind is the secondary line: the recorded category and, for
// tools, the tool name. It never repeats input or output.
func monitorListEventKind(event bindings.Event) string {
	label := monitorMessagePresentation(event).Label
	if event.Tool != nil && event.Tool.Name != "" && !strings.Contains(label, event.Tool.Name) {
		return label + " · " + event.Tool.Name
	}
	return label
}

// monitorListEventTime never uses sequence, line number, another event, file
// freshness or the current clock as a substitute for the recorded event time.
func monitorListEventTime(event bindings.Event) string {
	return monitorListTimestamp(event.Time)
}

// monitorListEventTimeParts is presentation only. Its source remains the same
// pure recorded-time formatter used by the rest of the UI and accessibility.
func monitorListEventTimeParts(event bindings.Event) (date, clock string) {
	parts := strings.SplitN(monitorListEventTime(event), " ", 2)
	if len(parts) == 1 {
		return parts[0], ""
	}
	return parts[0], parts[1]
}

func monitorListTimestamp(value string) string {
	stamp := parseTime(value)
	if stamp.IsZero() {
		return "—"
	}
	return stamp.Local().Format("2006-01-02 15:04:05")
}

func monitorListTimeTooltip(value, subject string) string {
	if parseTime(value).IsZero() {
		return "未记录" + subject + "时间；不推测时间。"
	}
	return "记录的" + subject + "时间：" + value
}

func monitorListCompactText(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}

func monitorListEventSummary(event bindings.Event) string {
	presentation := monitorMessagePresentation(event)
	if event.Tool == nil {
		text := strings.TrimSpace(event.Text)
		if json.Valid([]byte(text)) && (strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[")) {
			return "结构化记录"
		}
		if strings.Contains(text, "*** Begin Patch") || strings.HasPrefix(text, "diff --git ") || strings.HasPrefix(text, "--- ") && strings.Contains(text, "\n+++ ") {
			return "补丁记录"
		}
		if text != "" {
			return monitorListCompactText(text, monitorListSummaryLimit)
		}
		return "未记录摘要"
	}
	tool := event.Tool
	operation := presentation.Label
	if len(tool.Paths) > 0 {
		// Only a short leaf belongs in the summary, never a separate path card.
		leaf := path.Base(strings.ReplaceAll(tool.Paths[0].Path, `\`, "/"))
		if leaf != "" && leaf != "." && leaf != "/" {
			return monitorListCompactText(operation+" · "+leaf, monitorListSummaryLimit)
		}
	}
	if presentation.Format == "command" || monitorIsShellTool(tool.Name) {
		command := monitorCommand(tool.Input)
		command = strings.SplitN(command, "\n", 2)[0]
		// Opaque envelopes and patches are not command summaries. Keep just a
		// small command phrase, not the complete invocation or subsequent lines.
		if command != "" && !strings.HasPrefix(strings.TrimSpace(command), "{") && !strings.Contains(command, "*** ") {
			words := strings.Fields(command)
			if len(words) > 4 {
				words = append(words[:4], "…")
			}
			command = monitorListCompactText(strings.Join(words, " "), 56)
			if presentation.Semantic == "command" {
				operation = "运行"
			}
			return monitorListCompactText(operation+" · "+command, monitorListSummaryLimit)
		}
	}
	if tool.Name != "" {
		return monitorListCompactText(operation+" · "+tool.Name, monitorListSummaryLimit)
	}
	return operation
}
