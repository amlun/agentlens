package nativeui

import (
	"encoding/json"
	"github.com/amlun/agentlens/internal/i18n"
	"path"
	"strings"
	"time"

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
	connected := false
	if len(visibleConnection) > 0 {
		connected = visibleConnection[0] && event.TurnID != ""
	} else {
		connected = monitorEventConnected(a.events, event)
	}
	recovery := monitorEventRecovery(a.session, event.ID)
	a.mu.RUnlock()
	t := c.Theme()
	button := monitorQuietButton(c.Key("event-"+event.ID), "").Role(ui.RoleOption).Label(i18n.T("view_event")+event.ID).
		FillWidth().MinWidth(0).MinHeight(56).Padding(6, 12, 6, 10).Radius(9).AlignItems(ui.Start).
		Border(1, ui.Transparent).BorderStartWidth(3).
		Description(i18n.T("see_details_on_the_right")).OnClick(func() { a.inspectTimelineEvent(event) })
	button = monitorRowSurface(c, button, selected)
	switch {
	case selected:
		button.BorderColor(p.Accent)
	case mark.State == "failed" && recovery == "" && !button.Hovered() && !button.Pressed() && !c.Preferences().HighContrast:
		button.Background(t.Danger.Alpha(.06).Over(p.Canvas))
	}
	button.Children(func() {
		// Do not call Pressed/designFeedback on any child: all row regions
		// must reach the outer selection button, including icon and timestamp.
		ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Width(30).Shrink(0).AlignItems(ui.Center).Gap(3).Children(func() {
				tile := ui.Row(c.Key("summary-tile")).Size(30, 30).Shrink(0).Radius(8).AlignItems(ui.Center).Justify(ui.Center)
				if !c.Preferences().HighContrast {
					tile = tile.Background(ink.Alpha(.20).Over(p.Canvas))
				} else {
					tile = tile.Border(1, p.Rim)
				}
				tile.Children(func() {
					designGlyphElement(c.Key("summary-icon"), monitorEventIcon(event), 14, ink).Label(i18n.T("event_icon"))
				})
				if connected {
					ui.Box(c.Key("turn-connection")).Label(i18n.T("same_turn_links")).Width(1.5).Grow(1).MinHeight(6).Radius(1).Background(p.Rim)
				}
			})
			// Two aligned lines: what happened and when; then its kind and the
			// recorded result. Time and result share one stable right edge.
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Justify(ui.Center).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Text(c.Key("summary-text"), monitorListEventHeadline(event)).Grow(1).MinWidth(0).SingleLine().FontSize(workbenchTextSize(c, 15)).TextColor(p.Text)
					ui.Row(c.Key("summary-time")).Label(monitorListEventTime(event)).Tooltip(monitorListTimeTooltip(event.Time, i18n.T("event"))).Shrink(0).Gap(5).AlignItems(ui.Center).Children(func() {
						if date != "" && clock != "" {
							ui.Text(c.Key("summary-date"), date).SingleLine().FontSize(workbenchTextSize(c, 12)).TextColor(p.Muted)
						}
						shown := clock
						if shown == "" {
							shown = date
						}
						ui.Text(c.Key("summary-clock"), shown).SingleLine().FontSize(workbenchTextSize(c, 12)).TextColor(p.Muted)
					})
				})
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Row(c.Key("summary-kind")).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c.Key("summary-kind-label"), monitorListEventKind(event)).MinWidth(0).SingleLine().FontSize(workbenchTextSize(c, 12)).FontWeight(600).TextColor(ink)
					})
					if recovery != "" {
						monitorQuietButton(c.Key("recovery-mark"), "").Label(i18n.T("view_recovery") + event.ID).Shrink(0).Padding(0).Radius(10).Tooltip(i18n.T("jump_to_pass_record")).OnClick(func() { a.jumpToEvent(recovery) }).Children(func() {
							inspectorPill(c, "recovery-pill", i18n.T("recovered"), "check", inspectorStateColor(c, "succeeded"))
						})
					}
					if mark.Label != "" {
						ui.Row(c.Key("outcome-mark")).Label(i18n.T("result_mark") + event.ID + " " + mark.Label).Shrink(0).Tooltip(monitorEventResultHint(event)).Children(func() {
							monitorOutcomeBadge(c, "outcome-pill", mark).Label(i18n.T("result_icon") + event.ID)
						})
					}
				})
			})
		})
	})
	return button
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

// monitorListEventKind shows only the category. The inspector retains the
// original tool name alongside its input and output.
func monitorListEventKind(event bindings.Event) string {
	return monitorMessagePresentation(event).Label
}

// monitorListEventTime never uses sequence, line number, another event, file
// freshness or the current clock as a substitute for the recorded event time.
func monitorListEventTime(event bindings.Event) string {
	return monitorListTimestamp(event.Time)
}

// Visible rows use the shared readable formatter. Accessibility and the
// tooltip retain the complete recorded time.
func monitorListEventTimeParts(event bindings.Event) (date, clock string) {
	label := readableTime(event.Time, time.Now())
	if index := strings.LastIndexByte(label, ' '); index >= 0 && strings.Contains(label[index+1:], ":") {
		return label[:index], label[index+1:]
	}
	return label, ""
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
		text := strings.TrimSpace(displayEventText(event.Text))
		if json.Valid([]byte(text)) && (strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[")) {
			return i18n.T("structured_record")
		}
		if strings.Contains(text, "*** Begin Patch") || strings.HasPrefix(text, "diff --git ") || strings.HasPrefix(text, "--- ") && strings.Contains(text, "\n+++ ") {
			return i18n.T("patch_record")
		}
		if text != "" {
			return monitorListCompactText(text, monitorListSummaryLimit)
		}
		return i18n.T("no_summary_recorded")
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
	if strings.Contains(tool.Input, "*** Begin Patch") || strings.HasPrefix(tool.Input, "diff --git ") || strings.HasPrefix(tool.Input, "--- ") && strings.Contains(tool.Input, "\n+++ ") {
		return i18n.T("patch_record")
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
				operation = i18n.T("run")
			}
			return monitorListCompactText(operation+" · "+command, monitorListSummaryLimit)
		}
	}
	if strings.EqualFold(tool.Name, "web.search") {
		if tool.Input != "" {
			return monitorListCompactText(i18n.T("search")+tool.Input, monitorListSummaryLimit)
		}
		return i18n.T("web_search")
	}
	if tool.Name != "" {
		return i18n.T("no_summary_recorded")
	}
	return operation
}
