package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"sort"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderTurnInspector(c *ui.Context, session *bindings.SessionView) {
	t := c.Theme()
	p := designPalette(c)
	digest := session.Digest
	processPanel := ui.Column(c.Key("process-inspector")).FillWidth().MinWidth(0).Gap(12)
	designEntrance(c, processPanel, "process-inspector").Children(func() {
		ui.Text(c, i18n.T("execution_overview")).Bold().FontSize(13)
		monitorProperty(c, i18n.T("changed_files"), fmt.Sprint(digest.FilesModified))
		monitorProperty(c, i18n.T("verification_passed"), fmt.Sprintf("%d/%d", digest.VerifyPassed, digest.VerifyRuns))
		monitorProperty(c, i18n.T("unresolved_failures"), fmt.Sprint(digest.UnresolvedFailures))
		monitorProperty(c, i18n.T("recovered_failures"), fmt.Sprint(digest.ResolvedFailures))
		if session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
			ui.Text(c, i18n.T("partial_parse_counts_are_based_only")).FillWidth().Wrap().FontSize(11).TextColor(t.Warning)
		}
		ui.Divider(c)
		ui.Textf(c, i18n.T("failures_recovery_d"), len(digest.Failures)).Bold().FontSize(12)
		if len(digest.Failures) == 0 {
			ui.Text(c, i18n.T("no_failures_seen")).FontSize(11).TextColor(p.Muted)
		}
		for _, failure := range digest.Failures {
			ui.Column(c.Key("failure-row-"+failure.EventID)).FillWidth().Gap(6).Padding(10).Background(p.Card).Border(1, p.Rim).BorderStartWidth(3).BorderColor(colorWhen(failure.Resolved, t.Success, t.Danger)).Radius(12).Children(func() {
				label := failure.Command
				if label == "" {
					label = failure.ToolName
				}
				state := i18n.T("no_later_pass_observed")
				if failure.Resolved {
					state = i18n.T("recovered")
				}
				monitorQuietButton(c.Key("failure-jump-"+failure.EventID), "").FillWidth().Padding(2).OnClick(func() { a.jumpToEvent(failure.EventID) }).Children(func() {
					ui.Column(c).FillWidth().Gap(5).Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							monitorIcon(c, monitorWarning, colorWhen(failure.Resolved, t.Success, t.Danger))
							ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11).Tooltip(label)
							ui.Textf(c, "#L%d", failure.Line).FontSize(11).TextColor(p.Muted)
						})
						ui.Text(c, state).FontSize(11).TextColor(colorWhen(failure.Resolved, t.Success, t.Danger))
					})
				})
				if failure.Evidence != "" {
					ui.Text(c, i18n.Text(failure.Evidence)).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				}
				if failure.Resolved && failure.ResolvedByEventID != "" {
					monitorQuietButton(c.Key("failure-resolved-"+failure.EventID), fmt.Sprintf(i18n.T("later_passed_line_d"), failure.ResolvedLine)).TextColor(t.Success).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
				}
			})
		}
		if digest.FailuresTruncated {
			ui.Text(c, i18n.T("only_the_latest_100_items_are")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		ui.Divider(c)
		ui.Textf(c, i18n.T("file_impact_d"), len(digest.Files)).Bold().FontSize(12)
		if len(digest.Files) == 0 {
			ui.Text(c, i18n.T("no_files_were_touched_in_the")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		for _, file := range digest.Files {
			monitorQuietButton(c.Key("turn-focus-"+file.Path), "").FillWidth().Padding(9, 10).Background(p.Card).Border(1, p.Rim).Radius(12).Tooltip(i18n.T("focus_this_path") + file.Path).OnClick(func() {
				a.mu.Lock()
				a.focusedPath, a.timelineFilter, a.inspectorTab = file.Path, "file", inspectorEvent
				a.mu.Unlock()
			}).Children(func() {
				ui.Column(c).FillWidth().Gap(4).Children(func() {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						monitorIcon(c, monitorFile, p.Muted)
						ui.Text(c, file.Path).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11)
						monitorIcon(c, monitorTarget, p.Accent)
					})
					ui.Textf(c, i18n.T("read_d_write_d_delete_d"), file.Reads, file.Writes, file.Deletes).FontSize(11).TextColor(p.Muted)
					if file.Sensitive {
						ui.Text(c, i18n.T("sensitive_paths_rule_alerts")).FontSize(11).TextColor(t.Warning)
					}
				})
			})
		}
		if digest.FilesTruncated {
			ui.Text(c, i18n.T("only_the_first_80_files_are")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		ui.Divider(c)
		ui.Textf(c, i18n.T("turn_records_d"), len(session.Turns)).Bold().FontSize(12)
		a.mu.RLock()
		selected := a.selectedID
		detail := a.detail
		a.mu.RUnlock()
		activeTurn := ""
		if detail != nil && detail.ID == selected {
			activeTurn = detail.TurnID
		}
		for index, turn := range session.Turns {
			ui.Column(c.Key("turn-detail-"+turn.ID)).FillWidth().Padding(10).Gap(7).Background(colorWhen(activeTurn == turn.ID, p.Tint, p.Card)).Border(1, colorWhen(activeTurn == turn.ID, p.Accent, p.Rim)).Radius(12).Children(func() {
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Textf(c, "T%d", index+1).Bold().FontSize(12)
					monitorStatus(c, turn.Status)
					ui.Text(c, activityLabel(turn.Status)).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(p.Muted)
					ui.Textf(c, i18n.T("d_tools"), turn.Tools).FontSize(11).TextColor(p.Muted)
				})
				if turn.Objective != "" {
					ui.Text(c, clip(turn.Objective, 220)).FillWidth().Wrap().FontSize(12)
				}
				if phases := phaseSummary(turn.Phases); phases != "" {
					ui.Text(c, phases).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				}
				if turn.Model != "" {
					monitorProperty(c, i18n.T("model"), turn.Model)
				}
				if turn.StartedAt != "" {
					ui.Text(c, i18n.T("started")+monitorListTimestamp(turn.StartedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.StartedAt, i18n.T("turn_started")))
				}
				if turn.EndedAt != "" {
					ui.Text(c, i18n.T("ended_2")+monitorListTimestamp(turn.EndedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.EndedAt, i18n.T("turn_ended")))
				}
				if turn.Failed > 0 {
					ui.Textf(c, i18n.T("d_failures_in_this_round"), turn.Failed).FontSize(11).TextColor(t.Danger)
				}
				monitorQuietButton(c.Key("turn-first-"+turn.ID), i18n.T("jump_to_turn")).TextColor(p.Accent).OnClick(func() { a.jumpToTurn(turn.ID) })
				for index, touch := range turn.Touches {
					monitorQuietButton(c.Key(fmt.Sprintf("turn-touch-%s-%d", turn.ID, index)), monitorDirection(touch.Direction)+" · "+touch.Path).FillWidth().Font(workbenchMonoFont).FontSize(11).OnClick(func() { a.mu.Lock(); a.focusedPath, a.timelineFilter = touch.Path, "file"; a.mu.Unlock() })
				}
			})
		}
	})
}

func (a *App) renderRiskInspector(c *ui.Context, session *bindings.SessionView) {
	t := c.Theme()
	p := designPalette(c)
	risk := session.Risk
	riskPanel := ui.Column(c.Key("risk-inspector")).FillWidth().MinWidth(0).Gap(10)
	designEntrance(c, riskPanel, "risk-inspector").Children(func() {
		inspectorCard(c, "risk-summary").Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(9).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
					glyph := "check"
					if risk.RiskLevel == "p0" || risk.RiskLevel == "p1" {
						glyph = "warning"
					} else if risk.RiskLevel == "p2" {
						glyph = "info"
					}
					inspectorPill(c, "risk-level", monitorRiskLabel(risk.RiskLevel), glyph, monitorRiskColor(c, risk.RiskLevel))
					ui.Box(c).Grow(1)
					if risk.FindingCount > 0 {
						ui.Textf(c, i18n.T("d_items_d_100"), risk.FindingCount, risk.RiskScore).Shrink(0).SingleLine().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted).Tooltip(i18n.T("total_rule_hits_and_risk_score"))
					}
				})
				if risk.FindingCount > 0 {
					inspectorProgress(c, "risk-score", float32(risk.RiskScore)/100, monitorRiskColor(c, risk.RiskLevel))
				}
			})
			inspectorCardDivider(c)
			inspectorKeyValue(c, "cost", i18n.T("estimated_cost_2"), fmt.Sprintf("$%.4f", risk.Cost.TotalUSD), p.Text)
			if risk.Cost.BudgetUSD > 0 {
				inspectorKeyValue(c, "budget", i18n.T("budget"), fmt.Sprintf("$%.2f", risk.Cost.BudgetUSD), p.Text)
			}
			if risk.Cost.CacheSavedUSD > 0 {
				inspectorKeyValue(c, "cache-saved", i18n.T("cache_savings"), fmt.Sprintf(i18n.T("about_4f"), risk.Cost.CacheSavedUSD), p.Text)
			}
			if risk.Cost.PricingNote != "" {
				inspectorCardDivider(c)
				inspectorDisclosureRow(c, "risk-pricing-note", "info", i18n.T("cost_basis"), "", p.Muted, func() {
					ui.Text(c, i18n.Text(risk.Cost.PricingNote)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				})
			}
		})
		forecasts := append([]guardrails.Forecast(nil), risk.Forecasts...)
		sort.SliceStable(forecasts, func(i, j int) bool { return forecasts[i].Level == "high" && forecasts[j].Level != "high" })
		if len(forecasts) > 0 {
			inspectorCaption(c, fmt.Sprintf(i18n.T("trends_inferences_d"), len(forecasts)), "")
		}
		for _, forecast := range forecasts {
			inspectorAccentCard(c, "forecast-row-"+forecast.ID, t.Warning, func() {
				label := i18n.T("inference_needs_review")
				if forecast.Level == "high" {
					label = i18n.T("review_first_heuristic_inference")
				}
				inspectorPill(c, "forecast-level", label, "warning", t.Warning)
				ui.Text(c, i18n.Text(forecast.Title)).FillWidth().Wrap().FontWeight(600).FontSize(13).TextColor(p.Text)
				if forecast.Prediction != "" {
					ui.Text(c, i18n.T("possible_impact")+i18n.Text(forecast.Prediction)).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Muted)
				}
				if forecast.Suggestion != "" {
					ui.Text(c, i18n.T("suggestion")+i18n.Text(forecast.Suggestion)).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Text)
				}
				if forecast.ActionCmd != "" {
					a.copyRow(c, i18n.T("copy_only"), forecast.ActionCmd)
				}
				ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
					for _, evidenceID := range forecast.EvidenceIDs {
						monitorQuietButton(c.Key("forecast-evidence-"+forecast.ID+"-"+evidenceID), i18n.T("view_linked_evidence")).Padding(3, 6).Radius(6).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(evidenceID) })
					}
				})
			})
		}
		findings := append([]guardrails.Finding(nil), risk.Findings...)
		sort.SliceStable(findings, func(i, j int) bool { return findings[i].Severity < findings[j].Severity })
		if len(findings) > 0 {
			inspectorCaption(c, fmt.Sprintf(i18n.T("rule_hits_d"), len(findings)), "")
		}
		ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
			for _, finding := range findings {
				inspectorAccentCard(c, "finding-row-"+finding.ID, monitorRiskColor(c, finding.Severity), func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
						inspectorPill(c, "finding-severity", strings.ToUpper(finding.Severity), "", monitorRiskColor(c, finding.Severity))
						ui.Text(c, i18n.Text(finding.Title)).Grow(1).MinWidth(0).Wrap().FontWeight(600).FontSize(13).TextColor(p.Text)
						if finding.Count > 1 {
							ui.Textf(c, "×%d", finding.Count).Shrink(0).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
						}
					})
					ui.Text(c, i18n.Text(finding.WhyItMatters)).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Muted)
					if finding.ActionCmd != "" {
						a.copyRow(c, i18n.T("review_command_copy_only"), finding.ActionCmd)
					}
					ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
						for _, evidenceID := range finding.EvidenceIDs {
							monitorQuietButton(c.Key("finding-evidence-"+finding.ID+"-"+evidenceID), i18n.T("view_evidence")).Padding(3, 6).Radius(6).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(evidenceID) })
						}
					})
				})
			}
		})
		inspectorCaption(c, i18n.T("log_parsing_coverage"), "")
		inspectorCard(c, "risk-coverage").Children(func() {
			ui.Box(c).Height(3)
			inspectorParsingCoverage(c, session)
			ui.Box(c).Height(3)
		})
	})
}

func monitorRiskColor(c *ui.Context, level string) ui.Color {
	t := c.Theme()
	p := designPalette(c)
	switch level {
	case "p0":
		return t.Danger
	case "p1":
		return t.Warning
	case "p2":
		return p.Accent
	default:
		return p.Muted
	}
}
func monitorRiskLabel(level string) string {
	switch level {
	case "p0":
		return i18n.T("p0_critical")
	case "p1":
		return i18n.T("p1_watch")
	case "p2":
		return i18n.T("p2_notice")
	default:
		return i18n.T("no_risk_rules_matched")
	}
}
