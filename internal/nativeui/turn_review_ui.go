package nativeui

import (
	"fmt"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// The review card follows the selected event's Turn, falling back to the
// latest Turn when the overview is opened without a message selection.
func (a *App) inspectorOverviewTurnReview(c *ui.Context, session *bindings.SessionView) {
	if session == nil || len(session.Turns) == 0 {
		return
	}
	turnID := session.Current
	a.mu.RLock()
	if a.detail != nil && a.detail.ID == a.selectedID && a.detail.TurnID != "" {
		turnID = a.detail.TurnID
	}
	a.mu.RUnlock()
	var selected *bindings.Turn
	for index := range session.Turns {
		if session.Turns[index].ID == turnID {
			selected = &session.Turns[index]
			break
		}
	}
	if selected == nil {
		selected = &session.Turns[len(session.Turns)-1]
	}
	if selected.Review.Status == "" {
		return
	}

	p := designPalette(c)
	label, glyph, semantic := turnReviewStatusAppearance(selected.Review.Status)
	color := inspectorStateColor(c, semantic)
	selectedTurnID := selected.ID
	inspectorCaption(c, "当前任务审查", fmt.Sprintf("T%d · %d 条消息", turnReviewIndex(session.Turns, selectedTurnID)+1, selected.Review.MessageCount))
	inspectorCard(c, "turn-review-"+selectedTurnID).Children(func() {
		ui.Column(c.Key("turn-review-content-" + selectedTurnID)).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(9).Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(7).AlignItems(ui.Center).Children(func() {
				monitorIcon(c, glyph, color)
				ui.Text(c, label).Bold().FontSize(13).TextColor(color)
				ui.Box(c).Grow(1)
				monitorQuietButton(c.Key("turn-review-locate-"+selectedTurnID), "定位任务").Shrink(0).OnClick(func() { a.jumpToTurn(selectedTurnID) })
			})
			if selected.Review.Summary != "" {
				ui.Text(c, selected.Review.Summary).FillWidth().Wrap().FontSize(12).LineHeight(1.45).TextColor(p.Text)
			}
			for _, check := range selected.Review.Checks {
				ui.Column(c.Key("turn-review-check-" + selectedTurnID + "-" + check.ID)).FillWidth().MinWidth(0).Gap(4).Children(func() {
					checkLabel, checkGlyph, checkSemantic := turnReviewStatusAppearance(check.Status)
					checkColor := inspectorStateColor(c, checkSemantic)
					ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
						monitorIcon(c, checkGlyph, checkColor)
						ui.Text(c, check.Title).Grow(1).MinWidth(0).Wrap().FontSize(12).TextColor(p.Text)
						ui.Text(c, checkLabel).Shrink(0).FontSize(10).TextColor(checkColor)
					})
					if check.Detail != "" {
						ui.Text(c, check.Detail).FillWidth().Wrap().FontSize(11).LineHeight(1.4).TextColor(p.Muted)
					}
					for index, evidence := range check.Evidence {
						if evidence.EventID == "" {
							continue
						}
						evidence := evidence
						label := "查看证据"
						if evidence.Line > 0 {
							label = fmt.Sprintf("查看证据 · 第 %d 行", evidence.Line)
						}
						monitorQuietButton(c.Key(fmt.Sprintf("turn-review-evidence-%s-%s-%d", selectedTurnID, check.ID, index)), label).TextColor(p.Accent).OnClick(func() { a.jumpToEvent(evidence.EventID) })
					}
					if check.EvidenceCount > len(check.Evidence) {
						ui.Textf(c, "另有 %d 条相关证据", check.EvidenceCount-len(check.Evidence)).FillWidth().Wrap().FontSize(10).TextColor(p.Muted)
					}
				})
			}
			a.renderTurnReviewDetails(c, selectedTurnID, selected.Review)
		})
	})
}

func turnReviewIndex(turns []bindings.Turn, id string) int {
	for index := range turns {
		if turns[index].ID == id {
			return index
		}
	}
	return 0
}

func turnReviewStatusAppearance(status string) (string, *ui.SVG, string) {
	switch status {
	case "verified":
		return "已验证", monitorCheck, "succeeded"
	case "failed":
		return "已失败", monitorStop, "failed"
	case "waiting":
		return "等待结果", monitorRefresh, "pending"
	case "missing_evidence":
		return "缺少证据", monitorWarning, "pending"
	default:
		return "无法判断", monitorCircle, "unknown"
	}
}
