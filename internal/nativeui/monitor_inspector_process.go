package nativeui

import (
	"fmt"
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
		ui.Text(c, "执行概览").Bold().FontSize(13)
		monitorProperty(c, "变更文件", fmt.Sprint(digest.FilesModified))
		monitorProperty(c, "验证通过", fmt.Sprintf("%d/%d", digest.VerifyPassed, digest.VerifyRuns))
		monitorProperty(c, "未恢复失败", fmt.Sprint(digest.UnresolvedFailures))
		monitorProperty(c, "已恢复失败", fmt.Sprint(digest.ResolvedFailures))
		if session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
			ui.Text(c, "部分解析 · 计数仅基于已识别的日志证据").FillWidth().Wrap().FontSize(11).TextColor(t.Warning)
		}
		ui.Divider(c)
		ui.Textf(c, "失败与恢复 · %d", len(digest.Failures)).Bold().FontSize(12)
		if len(digest.Failures) == 0 {
			ui.Text(c, "未见失败").FontSize(11).TextColor(p.Muted)
		}
		for _, failure := range digest.Failures {
			ui.Column(c.Key("failure-row-"+failure.EventID)).FillWidth().Gap(6).Padding(10).Background(p.Card).Border(1, p.Rim).BorderStartWidth(3).BorderColor(colorWhen(failure.Resolved, t.Success, t.Danger)).Radius(12).Children(func() {
				label := failure.Command
				if label == "" {
					label = failure.ToolName
				}
				state := "未观察到后续通过"
				if failure.Resolved {
					state = "已恢复"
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
					ui.Text(c, failure.Evidence).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				}
				if failure.Resolved && failure.ResolvedByEventID != "" {
					monitorQuietButton(c.Key("failure-resolved-"+failure.EventID), fmt.Sprintf("后来通过 · 第 %d 行", failure.ResolvedLine)).TextColor(t.Success).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
				}
			})
		}
		if digest.FailuresTruncated {
			ui.Text(c, "仅列出最近 100 条；顶部计数覆盖完整会话。").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		ui.Divider(c)
		ui.Textf(c, "文件影响 · %d", len(digest.Files)).Bold().FontSize(12)
		if len(digest.Files) == 0 {
			ui.Text(c, "日志里没有碰到文件").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		for _, file := range digest.Files {
			monitorQuietButton(c.Key("turn-focus-"+file.Path), "").FillWidth().Padding(9, 10).Background(p.Card).Border(1, p.Rim).Radius(12).Tooltip("聚焦此路径：" + file.Path).OnClick(func() {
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
					ui.Textf(c, "读 %d · 写 %d · 删 %d", file.Reads, file.Writes, file.Deletes).FontSize(11).TextColor(p.Muted)
					if file.Sensitive {
						ui.Text(c, "敏感路径 · 规则提示").FontSize(11).TextColor(t.Warning)
					}
				})
			})
		}
		if digest.FilesTruncated {
			ui.Text(c, "仅展示前 80 个文件；完整触碰已纳入统计索引。").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		ui.Divider(c)
		ui.Textf(c, "任务记录 · %d", len(session.Turns)).Bold().FontSize(12)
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
					ui.Textf(c, "%d 工具", turn.Tools).FontSize(11).TextColor(p.Muted)
				})
				if turn.Objective != "" {
					ui.Text(c, clip(turn.Objective, 220)).FillWidth().Wrap().FontSize(12)
				}
				if phases := phaseSummary(turn.Phases); phases != "" {
					ui.Text(c, phases).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				}
				if turn.Model != "" {
					monitorProperty(c, "模型", turn.Model)
				}
				if turn.StartedAt != "" {
					monitorProperty(c, "开始", turn.StartedAt)
				}
				if turn.Failed > 0 {
					ui.Textf(c, "这一轮 %d 次失败", turn.Failed).FontSize(11).TextColor(t.Danger)
				}
				monitorQuietButton(c.Key("turn-first-"+turn.ID), "定位到任务").TextColor(p.Accent).OnClick(func() { a.jumpToTurn(turn.ID) })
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
					inspectorPill(c, "risk-level", monitorRiskLabel(risk.RiskLevel), glyph, monitorRiskColor(c, risk.RiskLevel)).Tooltip("未命中不代表安全；规则匹配不是行为拦截。")
					ui.Box(c).Grow(1)
					if risk.FindingCount > 0 {
						ui.Textf(c, "%d 条 · %d/100", risk.FindingCount, risk.RiskScore).Shrink(0).SingleLine().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted).Tooltip("规则命中总数与风险分，不是安全评分或认证")
					}
				})
				if risk.FindingCount > 0 {
					inspectorProgress(c, "risk-score", float32(risk.RiskScore)/100, monitorRiskColor(c, risk.RiskLevel))
				}
			})
			inspectorCardDivider(c)
			inspectorKeyValue(c, "cost", "估算费用", fmt.Sprintf("$%.4f", risk.Cost.TotalUSD), p.Text)
			if risk.Cost.BudgetUSD > 0 {
				inspectorKeyValue(c, "budget", "预算", fmt.Sprintf("$%.2f", risk.Cost.BudgetUSD), p.Text)
			}
			if risk.Cost.CacheSavedUSD > 0 {
				inspectorKeyValue(c, "cache-saved", "缓存节省", fmt.Sprintf("约 $%.4f", risk.Cost.CacheSavedUSD), p.Text)
			}
			if risk.Cost.PricingNote != "" {
				inspectorCardDivider(c)
				inspectorDisclosureRow(c, "risk-pricing-note", "info", "费用口径", "", p.Muted, func() { ui.Text(c, risk.Cost.PricingNote).FillWidth().Wrap().FontSize(11).TextColor(p.Muted) })
			}
		})
		forecasts := append([]guardrails.Forecast(nil), risk.Forecasts...)
		sort.SliceStable(forecasts, func(i, j int) bool { return forecasts[i].Level == "high" && forecasts[j].Level != "high" })
		if len(forecasts) > 0 {
			inspectorCaption(c, fmt.Sprintf("趋势与推断 · %d", len(forecasts)), "")
		}
		for _, forecast := range forecasts {
			inspectorAccentCard(c, "forecast-row-"+forecast.ID, t.Warning, func() {
				label := "推断 · 需要核查"
				if forecast.Level == "high" {
					label = "优先核查 · 启发式推断"
				}
				inspectorPill(c, "forecast-level", label, "warning", t.Warning)
				ui.Text(c, forecast.Title).FillWidth().Wrap().FontWeight(600).FontSize(13).TextColor(p.Text)
				if forecast.Prediction != "" {
					ui.Text(c, "可能影响："+forecast.Prediction).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Muted)
				}
				if forecast.Suggestion != "" {
					ui.Text(c, "建议："+forecast.Suggestion).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Text)
				}
				if forecast.ActionCmd != "" {
					a.copyRow(c, "仅复制，不会执行", forecast.ActionCmd)
				}
				ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
					for _, evidenceID := range forecast.EvidenceIDs {
						monitorQuietButton(c.Key("forecast-evidence-"+forecast.ID+"-"+evidenceID), "查看关联证据").Padding(3, 6).Radius(6).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(evidenceID) })
					}
				})
			})
		}
		findings := append([]guardrails.Finding(nil), risk.Findings...)
		sort.SliceStable(findings, func(i, j int) bool { return findings[i].Severity < findings[j].Severity })
		if len(findings) > 0 {
			inspectorCaption(c, fmt.Sprintf("规则命中 · %d", len(findings)), "")
		}
		ui.Column(c).FillWidth().MinWidth(0).Gap(8).Children(func() {
			for _, finding := range findings {
				inspectorAccentCard(c, "finding-row-"+finding.ID, monitorRiskColor(c, finding.Severity), func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
						inspectorPill(c, "finding-severity", strings.ToUpper(finding.Severity), "", monitorRiskColor(c, finding.Severity))
						ui.Text(c, finding.Title).Grow(1).MinWidth(0).Wrap().FontWeight(600).FontSize(13).TextColor(p.Text)
						if finding.Count > 1 {
							ui.Textf(c, "×%d", finding.Count).Shrink(0).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
						}
					})
					ui.Text(c, finding.WhyItMatters).FillWidth().Wrap().FontSize(12).LineHeight(1.5).TextColor(p.Muted)
					if finding.ActionCmd != "" {
						a.copyRow(c, "核查命令（仅复制）", finding.ActionCmd)
					}
					ui.Row(c).FillWidth().Wrap().Gap(4).Children(func() {
						for _, evidenceID := range finding.EvidenceIDs {
							monitorQuietButton(c.Key("finding-evidence-"+finding.ID+"-"+evidenceID), "查看证据").Padding(3, 6).Radius(6).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(evidenceID) })
						}
					})
				})
			}
		})
		inspectorCaption(c, "日志解析覆盖", "")
		inspectorCard(c, "risk-coverage").Children(func() {
			ui.Box(c).Height(3)
			inspectorKeyValue(c, "records", "已扫描记录", fmt.Sprint(session.Coverage.Records), p.Text)
			inspectorKeyValue(c, "ignored", "已归并记录", fmt.Sprint(session.Coverage.Ignored), p.Text)
			unknownInk := p.Text
			if session.Coverage.Unknown > 0 {
				unknownInk = inspectorToneFor(c, t.Warning).Ink
			}
			inspectorKeyValue(c, "unknown", "未识别记录", fmt.Sprint(session.Coverage.Unknown), unknownInk)
			ui.Box(c).Height(3)
			for index, warning := range session.Warnings {
				if index == 0 {
					inspectorCardDivider(c)
				}
				ui.Row(c).FillWidth().MinWidth(0).Padding(8, inspectorCardPadding).Gap(8).AlignItems(ui.Start).Children(func() {
					monitorIcon(c, monitorWarning, inspectorToneFor(c, t.Warning).Ink)
					ui.Text(c, warning).Grow(1).MinWidth(0).Wrap().FontSize(12).TextColor(inspectorToneFor(c, t.Warning).Ink)
				})
			}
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
		return "P0 · 高危"
	case "p1":
		return "P1 · 关注"
	case "p2":
		return "P2 · 提示"
	default:
		return "未命中风险规则"
	}
}
