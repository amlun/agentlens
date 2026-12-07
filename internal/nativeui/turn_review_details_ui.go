package nativeui

import (
	"fmt"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Details share the inspector's existing scroll and disclosure style. Keep
// counts from the full Turn even when the bounded detail lists are shorter.
func (a *App) renderTurnReviewDetails(c *ui.Context, turnID string, review bindings.TurnReview) {
	p := designPalette(c)
	if review.FileCount > 0 {
		inspectorOverviewDisclosure(c, "review-files-"+turnID, "本任务文件", fmt.Sprintf("%d 个", review.FileCount), func() {
			for index, file := range review.Files {
				ui.Column(c.Key(fmt.Sprintf("review-file-%s-%d", turnID, index))).FillWidth().MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, file.Path).FillWidth().Wrap().FontSize(12).TextColor(p.Text).Tooltip(file.ResolvedPath)
					note := fmt.Sprintf("读 %d · 写 %d · 删 %d", file.Reads, file.Writes, file.Deletes)
					if file.Unknowns > 0 {
						note += fmt.Sprintf(" · 未知 %d", file.Unknowns)
					}
					ui.Text(c, note).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					if file.LastModifiedAt != "" {
						ui.Text(c, "最后确认修改："+monitorListTimestamp(file.LastModifiedAt)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted).Tooltip(monitorListTimeTooltip(file.LastModifiedAt, "修改"))
					} else if file.Writes+file.Deletes > 0 {
						ui.Text(c, "修改时间未确认").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					}
					a.turnReviewEvidenceLink(c, fmt.Sprintf("file-%s-%d", turnID, index), "查看文件记录", file.LastEvidence)
				})
			}
			turnReviewRemaining(c, review.FileCount, len(review.Files), "个文件")
		})
	}
	if review.VerificationCount > 0 {
		inspectorOverviewDisclosure(c, "review-verifications-"+turnID, "验证记录", fmt.Sprintf("%d 次", review.VerificationCount), func() {
			ui.Text(c, "范围来自命令参数，不代表代码覆盖率。").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			for index, verification := range review.Verifications {
				key := fmt.Sprintf("verify-%s-%d", turnID, index)
				ui.Column(c.Key("review-" + key)).FillWidth().MinWidth(0).Gap(4).Children(func() {
					label, glyph, semantic := turnReviewStatusAppearance(verification.Status)
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						monitorIcon(c, glyph, inspectorStateColor(c, semantic))
						note := label
						if verification.ExitCode != nil {
							note += fmt.Sprintf(" · 退出码 %d", *verification.ExitCode)
						}
						ui.Text(c, note).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(inspectorStateColor(c, semantic))
					})
					ui.Text(c, verification.Command).FillWidth().Wrap().PreserveSpaces().Font(workbenchMonoFont).FontSize(12).TextColor(p.Text)
					ui.Text(c, turnReviewScopeText(verification.Scope)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					if verification.CWD != "" {
						ui.Text(c, "执行目录："+verification.CWD).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					}
					if verification.Output != "" {
						shown := clip(verification.Output, 240)
						ui.Text(c, shown).FillWidth().Wrap().PreserveSpaces().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
						if verification.OutputTruncated || shown != verification.Output {
							ui.Text(c, "输出已截取，完整内容见证据。").FillWidth().Wrap().FontSize(10).TextColor(p.Muted)
						}
					}
					a.turnReviewEvidenceLink(c, key+"-request", "查看验证调用", verification.Evidence)
					for resultIndex, result := range verification.ResultEvidence {
						a.turnReviewResultEvidenceLink(c, fmt.Sprintf("%s-result-%d", key, resultIndex), verification.Evidence.EventID, result)
					}
				})
			}
			turnReviewRemaining(c, review.VerificationCount, len(review.Verifications), "次验证")
		})
	}
	if review.OperationCount > 0 {
		inspectorOverviewDisclosure(c, "review-operations-"+turnID, "调用与重试", fmt.Sprintf("%d 次", review.OperationCount), func() {
			for index, operation := range review.Operations {
				key := fmt.Sprintf("operation-%s-%d", turnID, index)
				ui.Column(c.Key("review-" + key)).FillWidth().MinWidth(0).Gap(4).Children(func() {
					label := monitorToolPresentation(&bindings.Tool{Name: operation.ToolName, Category: operation.Category}).Label
					ui.Text(c, label+" · "+monitorToolStateLabel(operation.State)).FillWidth().Wrap().FontSize(12).TextColor(p.Text).Tooltip("原始工具：" + operation.ToolName)
					if operation.Command != "" {
						ui.Text(c, clip(operation.Command, 240)).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
					}
					a.turnReviewEvidenceLink(c, key+"-request", "查看调用", operation.Evidence)
					if operation.RetryOf != nil {
						a.turnReviewEvidenceLink(c, key+"-retry", "重试了先前失败", *operation.RetryOf)
					}
					if operation.RecoveredBy != nil {
						a.turnReviewEvidenceLink(c, key+"-recovery", "查看恢复证据", *operation.RecoveredBy)
					}
				})
			}
			turnReviewRemaining(c, review.OperationCount, len(review.Operations), "次调用")
		})
	}
}

func (a *App) turnReviewResultEvidenceLink(c *ui.Context, key, ownerID string, evidence bindings.TurnReviewEvidence) {
	if ownerID == "" {
		return
	}
	label := "查看验证结果"
	if evidence.Line > 0 {
		label += fmt.Sprintf(" · 第 %d 行", evidence.Line)
	}
	monitorQuietButton(c.Key("review-link-"+key), label).TextColor(designPalette(c).Accent).OnClick(func() { a.jumpToReviewResult(ownerID, evidence.Line) })
}

func (a *App) turnReviewEvidenceLink(c *ui.Context, key, title string, evidence bindings.TurnReviewEvidence) {
	if evidence.EventID == "" {
		return
	}
	label := title
	if evidence.Line > 0 {
		label += fmt.Sprintf(" · 第 %d 行", evidence.Line)
	}
	monitorQuietButton(c.Key("review-link-"+key), label).TextColor(designPalette(c).Accent).OnClick(func() { a.jumpToEvent(evidence.EventID) })
}

func turnReviewRemaining(c *ui.Context, count, shown int, unit string) {
	if count > shown {
		ui.Textf(c, "另有 %d %s，可在时间线中查看。", count-shown, unit).FillWidth().Wrap().FontSize(10).TextColor(designPalette(c).Muted)
	}
}

func turnReviewScopeText(scope bindings.TurnReviewVerificationScope) string {
	text := "验证范围未确定"
	switch scope.Kind {
	case "repository":
		text = "命令根目录下的递归目标"
	case "targets":
		text = "目标：" + strings.Join(scope.Targets, "、")
	case "command":
		text = "命令未声明具体目标"
	}
	if scope.Narrowed {
		text += " · 有筛选条件"
	}
	return text
}
