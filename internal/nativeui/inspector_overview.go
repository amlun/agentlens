package nativeui

import (
	"fmt"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// renderInspectorOverview has no scroll of its own: the inspector reading area
// owns every disclosure. Counts always come from the full-session DTO, including
// when the timeline window or the digest's evidence lists are truncated.
func (a *App) renderInspectorOverview(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	if session == nil {
		ui.Text(c, "选择会话查看总览").FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	identity := session.Summary.ID
	if identity == "" {
		identity = session.Summary.Path
	}
	panel := ui.Column(c.Key("inspector-overview-" + identity)).Label("会话总览").FillWidth().MinWidth(0).Gap(10).Background(p.Sidebar)
	panel.Children(func() {
		inspectorCard(c, "task").Children(func() {
			a.inspectorOverviewObjective(c, session)
			if session.Summary.CWD != "" {
				inspectorCardDivider(c)
				a.inspectorSessionDirectory(c, session)
			}
		})
		a.inspectorOverviewTurnReview(c, session)
		inspectorCaption(c, "关键指标", "完整会话")
		digest := session.Digest
		inspectorCard(c, "metrics").Children(func() {
			metrics := inspectorSummaryMetrics(session)
			ui.Row(c.Key("overview-key-metrics")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(14).Children(func() {
				for index, metric := range metrics[:2] {
					ui.Column(c.Key("overview-metric-" + metric.Label)).Grow(1).MinWidth(0).Gap(5).Children(func() {
						ui.Text(c, metric.Label).SingleLine().FontSize(11).TextColor(p.Muted)
						ui.Text(c, inspectorGroupDigits(metric.Value)).Label(metric.Value).FillWidth().SingleLine().Font(workbenchMonoFont).FontSize(20).Bold().TextColor(p.Text).Tooltip(metric.Value)
						if index == 0 {
							ratio, color := float32(0), p.Muted
							if digest.VerifyRuns > 0 {
								ratio = float32(digest.VerifyPassed) / float32(digest.VerifyRuns)
								color = colorWhen(digest.VerifyPassed == digest.VerifyRuns, inspectorStateColor(c, "succeeded"), inspectorStateColor(c, "pending"))
								if digest.VerifyPassed == 0 {
									color = inspectorStateColor(c, "failed")
								}
							}
							inspectorProgress(c, "verify", ratio, color)
						} else {
							inspectorUsageBar(c, session.Usage)
						}
						ui.Text(c, metric.Note).FillWidth().SingleLine().FontSize(11).TextColor(p.Muted)
					})
				}
			})
			inspectorCardDivider(c)
			ui.Row(c.Key("overview-counts")).FillWidth().MinWidth(0).Padding(10, 6).Children(func() {
				for _, count := range []struct {
					label string
					value int
				}{{"任务", len(session.Turns)}, {"工具", digest.TotalTools}, {"读文件", digest.FilesRead}, {"改文件", digest.FilesModified}} {
					ui.Column(c.Key("overview-count-" + count.label)).Label(fmt.Sprintf("%s %d", count.label, count.value)).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Center).Children(func() {
						ui.Textf(c, "%d", count.value).SingleLine().Font(workbenchMonoFont).FontSize(15).Bold().TextColor(p.Text)
						ui.Text(c, count.label).SingleLine().FontSize(11).TextColor(p.Muted)
					})
				}
			})
		})
		inspectorCaption(c, "检查结论", "")
		inspectorCard(c, "checks").Children(func() { a.inspectorOverviewChecks(c, session) })
		inspectorCaption(c, "明细", "")
		inspectorCard(c, "details").Children(func() {
			inspectorDisclosureRow(c, "usage", "chart", "用量与口径", inspectorUsageNote(session), p.Muted, func() { inspectorOverviewUsage(c, session) })
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "phases", "layers", "执行分布", fmt.Sprintf("%d 次调用", digest.TotalTools), p.Muted, func() {
				inspectorOverviewPhases(c, digest.Phases, func(filter string) { a.mu.Lock(); a.timelineFilter, a.timelinePaused = filter, true; a.mu.Unlock() })
			})
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "files", "files", "文件影响", fmt.Sprintf("%d 个文件", len(digest.Files)), p.Muted, func() { a.inspectorOverviewFiles(c, session) })
			inspectorCardDivider(c)
			inspectorDisclosureRow(c, "turns", "overview", "任务记录", fmt.Sprintf("%d 任务", len(session.Turns)), p.Muted, func() { a.inspectorOverviewTurns(c, session) })
		})
	})
}

func inspectorUsageNote(session *bindings.SessionView) string {
	if session.Risk.Cost.PricingNote != "" || session.Risk.Cost.TotalUSD != 0 {
		return fmt.Sprintf("约 $%.3f", session.Risk.Cost.TotalUSD)
	}
	return ""
}

// inspectorGroupDigits adds thousands separators to a plain integer only.
func inspectorGroupDigits(value string) string {
	if len(value) <= 3 || strings.Trim(value, "0123456789") != "" {
		return value
	}
	var out []byte
	for index := range value {
		if index > 0 && (len(value)-index)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, value[index])
	}
	return string(out)
}

// inspectorUsageBar splits recorded tokens into input and output. Cached input
// is part of input, so it is never a third segment.
func inspectorUsageBar(c *ui.Context, usage bindings.Usage) {
	p := designPalette(c)
	total := usage.Input + usage.Output
	if !inspectorUsageKnown(usage) || total <= 0 {
		inspectorProgress(c, "usage", 0, p.Muted)
		return
	}
	input := float32(usage.Input) / float32(total)
	ui.Row(c.Key("progress-usage")).FillWidth().Height(4).Gap(2).Children(func() {
		if input > 0 {
			ui.Box(c).Grow(input).Height(4).Radius(2).Background(p.Blue)
		}
		if input < 1 {
			ui.Box(c).Grow(1 - input).Height(4).Radius(2).Background(p.Accent)
		}
	})
}

func inspectorOverviewRule(c *ui.Context) {
	ui.Box(c).FillWidth().Height(1).Background(designPalette(c).Rim)
}

// Deliberately not ui.Collapsible: a quiet, wrapping header works at narrow
// inspector widths and does not introduce an animated content height.
func inspectorOverviewDisclosure(c *ui.Context, key, title, note string, content func()) {
	p := designPalette(c)
	box := ui.Column(c.Key("overview-disclosure-" + key)).FillWidth().MinWidth(0).Gap(8)
	open := ui.Local(box, "open", func() bool { return false })
	box.Children(func() {
		monitorQuietButton(c.Key("overview-toggle-"+key), "").Label(title).FillWidth().MinWidth(0).Padding(3, 0).Radius(3).OnClick(func() { *open = !*open }).Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				icon := monitorChevronRight
				if *open {
					icon = monitorChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Shrink(0).TextColor(p.Muted)
				ui.Text(c, title).Grow(1).MinWidth(0).Wrap().FontSize(13).TextColor(p.Text)
				if note != "" {
					ui.Text(c, note).Shrink(0).FontSize(11).TextColor(p.Muted)
				}
			})
		})
		if *open {
			ui.Column(c.Key("overview-disclosed-" + key)).FillWidth().MinWidth(0).Gap(8).Children(content)
		}
	})
}

func (a *App) inspectorOverviewObjective(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	objective := session.Digest.Objective
	if strings.TrimSpace(objective) == "" {
		objective = session.Summary.Objective
	}
	box := ui.Column(c.Key("overview-objective")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(8)
	open := ui.Local(box, "full-objective", func() bool { return false })
	box.Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			_, color := monitorStatusAppearance(c.Theme(), session.Summary.Activity)
			inspectorPill(c, "overview-lifecycle", strings.TrimSuffix(activityLabel(session.Summary.Activity), " · 日志状态"), "", color).Label("生命周期 · " + activityLabel(session.Summary.Activity)).Tooltip(session.Summary.Evidence)
			meta := session.Summary.Agent
			if len(session.Turns) > 0 && session.Turns[len(session.Turns)-1].Model != "" {
				meta = strings.TrimPrefix(meta+" · "+session.Turns[len(session.Turns)-1].Model, " · ")
			}
			ui.Text(c, meta).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(p.Muted)
			if strings.TrimSpace(objective) != "" {
				monitorIconButton(c.Key("overview-copy-objective"), "复制任务目标", monitorCopy).Size(24, 24).Padding(5).Radius(6).OnClick(func() { c.WriteClipboard(objective); c.Toast("已复制任务目标原文") })
			}
		})
		ui.Text(c, "任务目标").SingleLine().FontSize(11).TextColor(p.Muted)
		if strings.TrimSpace(objective) == "" {
			ui.Text(c, "未记录初始用户请求").FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		} else {
			preview := strings.Join(strings.Fields(objective), " ")
			shown := clip(preview, 160)
			if *open {
				shown = objective
			}
			ui.Text(c, shown).FillWidth().Wrap().PreserveSpaces().FontWeight(600).FontSize(14).LineHeight(1.5).TextColor(p.Text)
			if len([]rune(preview)) > 160 {
				label := "展开任务目标"
				if *open {
					label = "收起任务目标"
				}
				monitorQuietButton(c.Key("overview-objective-toggle"), label).Padding(2, 0).Radius(4).TextColor(p.Accent).OnClick(func() { *open = !*open })
			}
		}
	})
}

// A passed verification is not task completion, and a past pass does not cover
// subsequent mutations. These states describe observed evidence, not safety.
func inspectorOverviewVerificationState(digest bindings.SessionDigest) string {
	switch {
	case digest.MutatedAfterVerify:
		return "变更后未验证 · 通过验证后仍有改动"
	case digest.FilesModified > 0 && digest.VerifyRuns == 0:
		return "改动未验证 · 未记录验证调用"
	case digest.FilesModified > 0 && digest.VerifyPassed == 0:
		return "改动未见通过验证"
	case digest.FilesModified > 0:
		return "未见验证通过后新增变更"
	default:
		return "未记录文件变更"
	}
}

func (a *App) inspectorOverviewChecks(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	digest := session.Digest
	ui.Column(c.Key("overview-checks")).FillWidth().MinWidth(0).Children(func() {
		verifyState, verifyGlyph := "succeeded", "check"
		switch {
		case digest.MutatedAfterVerify || (digest.FilesModified > 0 && digest.VerifyPassed == 0):
			verifyState, verifyGlyph = "pending", "warning"
		case digest.FilesModified == 0:
			verifyState, verifyGlyph = "unknown", "info"
		}
		inspectorCheckRow(c, "verify", verifyGlyph, inspectorStateColor(c, verifyState), inspectorOverviewVerificationState(digest), "")
		inspectorCardDivider(c)
		failures := fmt.Sprintf("未恢复失败 %d · 已恢复失败 %d", digest.UnresolvedFailures, digest.ResolvedFailures)
		failureState, failureGlyph := "succeeded", "check"
		if digest.UnresolvedFailures > 0 {
			failureState, failureGlyph = "failed", "stop"
		}
		if digest.UnresolvedFailures+digest.ResolvedFailures > 0 || len(digest.Failures) > 0 {
			inspectorDisclosureRow(c, "failures", failureGlyph, failures, "", inspectorStateColor(c, failureState), func() { a.inspectorOverviewFailures(c, session) })
		} else {
			inspectorCheckRow(c, "failures", failureGlyph, inspectorStateColor(c, failureState), failures, "")
		}
		if session.Coverage.Records > 0 || session.Coverage.Unknown > 0 || len(session.Warnings) > 0 || session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
			inspectorCardDivider(c)
			label, glyph, color := fmt.Sprintf("日志解析 · 扫描 %d 条记录", session.Coverage.Records), "info", p.Muted
			if session.Summary.IndexStatus == "partial" || session.Summary.IndexStatus == "failed" {
				label, glyph, color = "部分解析 · 统计仅覆盖已识别的会话证据", "warning", inspectorStateColor(c, "pending")
			} else if session.Coverage.Unknown > 0 {
				label = fmt.Sprintf("日志解析 · %d 个未识别项", session.Coverage.Unknown)
			}
			inspectorDisclosureRow(c, "coverage", glyph, label, "", color, func() { inspectorParsingCoverage(c, session) })
		}
	})
}

func inspectorCheckRow(c *ui.Context, key, glyph string, color ui.Color, text, note string) {
	p := designPalette(c)
	ui.Row(c.Key("check-"+key)).FillWidth().MinWidth(0).MinHeight(38).Padding(8, inspectorCardPadding).Gap(9).AlignItems(ui.Center).Children(func() {
		designGlyph(c, glyph, 14, inspectorToneFor(c, color).Ink)
		ui.Text(c, text).Grow(1).MinWidth(0).Wrap().FontSize(13).TextColor(p.Text)
		if note != "" {
			ui.Text(c, note).Shrink(0).FontSize(11).TextColor(p.Muted)
		}
	})
}

func inspectorOverviewUsage(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	usage := session.Usage
	if !inspectorUsageKnown(usage) {
		ui.Text(c, "用量未记录 · Token 与估算费用均为 —").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		return
	}
	ui.Textf(c, "输入 %d · 输出 %d", usage.Input, usage.Output).FillWidth().Wrap().FontSize(13).TextColor(p.Text)
	if total := usage.Input + usage.Output; total > 0 {
		ui.Textf(c, "输入 %.0f%% · 输出 %.0f%%", 100*float64(usage.Input)/float64(total), 100*float64(usage.Output)/float64(total)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	cache := fmt.Sprintf("缓存输入 %d · 已含在输入中，不重复计入 Token", usage.CachedInput)
	ui.Text(c, cache).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	if usage.Input > 0 {
		ui.Textf(c, "缓存 / 输入 %.0f%%", 100*float64(usage.CachedInput)/float64(usage.Input)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	} else {
		ui.Text(c, "缓存 / 输入 — · 无输入分母").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if usage.CacheWrite != 0 || usage.Reasoning != 0 {
		ui.Textf(c, "缓存写入 %d · 推理 %d · 不额外叠加到 Token 总量", usage.CacheWrite, usage.Reasoning).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if usage.Basis != "" {
		ui.Text(c, "用量依据 · "+usage.Basis).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	cost := "—"
	if session.Risk.Cost.PricingNote != "" || session.Risk.Cost.TotalUSD != 0 {
		cost = fmt.Sprintf("$%.4f", session.Risk.Cost.TotalUSD)
	}
	ui.Text(c, "估算费用 "+cost+" · 非账单").FillWidth().Wrap().FontSize(13).TextColor(p.Text)
	if session.Risk.Cost.PricingNote != "" {
		ui.Text(c, session.Risk.Cost.PricingNote).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}

func inspectorOverviewPhases(c *ui.Context, phases bindings.PhaseCounts, selectPhase ...func(string)) {
	p := designPalette(c)
	if phases.Explore+phases.Mutate+phases.Verify+phases.Git+phases.Other == 0 {
		ui.Text(c, "未记录调用分类").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		return
	}
	for _, phase := range []struct {
		label, semantic, filter string
		count                   int
	}{{"探索", "file-read", "command", phases.Explore}, {"变更", "file-write", "file", phases.Mutate}, {"验证", "verify", "command", phases.Verify}, {"Git", "git", "command", phases.Git}, {"其他", "unknown", "all", phases.Other}} {
		var row ui.Element
		if len(selectPhase) > 0 {
			row = monitorQuietButton(c.Key("overview-phase-filter-"+phase.label), "").Label(fmt.Sprintf("%s %d", phase.label, phase.count)).Row().FillWidth().MinWidth(0).Padding(3, 0).Radius(3).Tooltip("按分类筛选已载入事件").OnClick(func() { selectPhase[0](phase.filter) })
		} else {
			row = ui.Row(c.Key("overview-phase-" + phase.label)).FillWidth().MinWidth(0)
		}
		row.Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(3, 12).Background(designSemanticColor(c, phase.semantic))
			ui.Text(c, phase.label).Grow(1).FontSize(11).TextColor(p.Muted)
			ui.Textf(c, "%d 次", phase.count).Font(workbenchMonoFont).FontSize(13).TextColor(p.Text)
		})
	}
	ui.Text(c, "按命令与工具名分类，不代表执行结果").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
}

func (a *App) inspectorOverviewFiles(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	if len(session.Digest.Files) == 0 {
		ui.Text(c, "未列出文件触碰证据").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	for index, file := range session.Digest.Files {
		ui.Column(c.Key(fmt.Sprintf("overview-file-%d", index))).FillWidth().MinWidth(0).Gap(5).Children(func() {
			if file.LastEventID != "" {
				monitorQuietButton(c.Key("overview-file-jump-"+file.LastEventID), "").Label("定位文件证据 · "+file.Path).FillWidth().MinWidth(0).Padding(2, 0).Radius(3).OnClick(func() { a.jumpToEvent(file.LastEventID) }).Children(func() {
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, file.Path).Grow(1).MinWidth(0).Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text)
						ui.Icon(c, monitorTarget).Size(12, 12).Shrink(0).TextColor(p.Accent)
					})
				})
			} else {
				ui.Text(c, file.Path).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text)
			}
			counts := fmt.Sprintf("读 %d · 写 %d · 删 %d", file.Reads, file.Writes, file.Deletes)
			if file.Unknowns > 0 {
				counts += fmt.Sprintf(" · 方向未知 %d", file.Unknowns)
			}
			ui.Text(c, counts).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			if index < len(session.Digest.Files)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
	ui.Text(c, "读写次数是日志中的操作，不是磁盘检查").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	if session.Digest.FilesTruncated {
		ui.Text(c, "文件明细已截断；读 / 改文件计数仍来自完整会话").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}

func (a *App) inspectorOverviewTurns(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	a.mu.RLock()
	activeTurn := ""
	if a.detail != nil && a.detail.ID == a.selectedID {
		activeTurn = a.detail.TurnID
	}
	a.mu.RUnlock()
	if len(session.Turns) == 0 {
		ui.Text(c, "未记录任务").FontSize(11).TextColor(p.Muted)
	}
	for index, turn := range session.Turns {
		ui.Column(c.Key("overview-turn-"+turn.ID)).FillWidth().MinWidth(0).Gap(5).Padding(4, 0).Children(func() {
			ink := p.Text
			if activeTurn != "" && activeTurn == turn.ID {
				ink = p.Accent
			}
			ui.Textf(c, "T%d · %s · %d 工具", index+1, activityLabel(turn.Status), turn.Tools).FillWidth().Wrap().FontSize(13).TextColor(ink)
			if turn.Objective != "" {
				ui.Text(c, turn.Objective).FillWidth().Wrap().PreserveSpaces().FontSize(13).TextColor(p.Text)
			}
			if turn.Failed > 0 {
				ui.Textf(c, "本任务失败记录 %d · 恢复状态见会话诊断", turn.Failed).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			}
			if turn.Model != "" {
				ui.Text(c, "模型 · "+turn.Model).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			}
			if turn.StartedAt != "" {
				ui.Text(c, "开始 · "+monitorListTimestamp(turn.StartedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.StartedAt, "任务开始"))
			}
			if turn.EndedAt != "" {
				ui.Text(c, "结束 · "+monitorListTimestamp(turn.EndedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(turn.EndedAt, "任务结束"))
			}
			if turn.ID != "" {
				monitorQuietButton(c.Key("overview-turn-jump-"+turn.ID), fmt.Sprintf("定位任务 T%d", index+1)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToTurn(turn.ID) })
			}
			if index < len(session.Turns)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
}

func (a *App) inspectorOverviewFailures(c *ui.Context, session *bindings.SessionView) {
	p := designPalette(c)
	for index, failure := range session.Digest.Failures {
		ui.Column(c.Key(fmt.Sprintf("overview-failure-%d", index))).FillWidth().MinWidth(0).Gap(6).Children(func() {
			state := "未恢复 · 未观察到后续通过"
			if failure.Resolved {
				state = "已恢复 · 后续有通过证据"
			}
			ui.Text(c, state).FillWidth().Wrap().FontSize(13).TextColor(p.Text)
			if failure.Command != "" {
				ui.Column(c).FillWidth().MinWidth(0).Padding(6).Background(p.Canvas).Radius(3).Children(func() { a.inspectorCodeEvidence(c, "失败命令", failure.Command) })
			} else if failure.ToolName != "" {
				ui.Text(c, failure.ToolName).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
			}
			if failure.Evidence != "" {
				a.inspectorCodeEvidence(c, "失败证据", failure.Evidence)
			}
			if failure.EventID != "" {
				monitorQuietButton(c.Key("overview-failure-jump-"+failure.EventID), fmt.Sprintf("定位失败证据 · 第 %d 行", failure.Line)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(failure.EventID) })
			}
			if failure.Resolved && failure.ResolvedByEventID != "" {
				monitorQuietButton(c.Key("overview-recovery-jump-"+failure.EventID), fmt.Sprintf("定位恢复证据 · 第 %d 行", failure.ResolvedLine)).Padding(2, 0).Radius(3).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
			}
			if index < len(session.Digest.Failures)-1 {
				inspectorOverviewRule(c)
			}
		})
	}
	if len(session.Digest.Failures) == 0 {
		ui.Text(c, "未列出失败明细").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
	if session.Digest.FailuresTruncated {
		ui.Text(c, "失败明细已截断；未恢复 / 已恢复计数仍来自完整会话").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
	}
}
