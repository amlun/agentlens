package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// All metrics use the full-session DTO, never the loaded timeline window.
type inspectorSummaryMetric struct{ Label, Value, Note string }

func inspectorUsageKnown(usage bindings.Usage) bool {
	return strings.TrimSpace(usage.Basis) != "" || usage.Input != 0 || usage.Output != 0 || usage.CachedInput != 0 || usage.CacheWrite != 0 || usage.Reasoning != 0
}

func inspectorSummaryMetrics(session *bindings.SessionView) []inspectorSummaryMetric {
	digest := session.Digest
	verify, verifyNote := "—", i18n.T("未验证")
	if digest.VerifyRuns > 0 {
		verify = fmt.Sprintf("%.0f%%", 100*float64(digest.VerifyPassed)/float64(digest.VerifyRuns))
		verifyNote = fmt.Sprintf(i18n.T("%d / %d 次通过"), digest.VerifyPassed, digest.VerifyRuns)
	}
	tokens, tokenNote := "—", i18n.T("用量未记录")
	if inspectorUsageKnown(session.Usage) {
		tokens, tokenNote = fmt.Sprint(session.Usage.Input+session.Usage.Output), i18n.T("输入 + 输出")
	}
	return []inspectorSummaryMetric{
		{i18n.T("验证通过率"), verify, verifyNote}, {i18n.T("Token 总量"), tokens, tokenNote},
		{i18n.T("会话任务"), fmt.Sprint(len(session.Turns)), i18n.T("完整会话")}, {i18n.T("工具调用"), fmt.Sprint(digest.TotalTools), i18n.T("完整会话")},
	}
}

// The inspector's single parent scroll owns all reading. Keep shared
// evidenceBlock/copyRow unchanged for other views. Display and clipboard values
// are deliberately separate so a normalized command never replaces DTO input.
func (a *App) inspectorEvidence(c *ui.Context, title, shown, original string, presentation messagePresentation) {
	if original == "" && shown == "" {
		return
	}
	p := designPalette(c)
	ui.Column(c.Key("inspector-evidence-" + title)).FillWidth().MinWidth(0).Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).Grow(1).MinWidth(0).Bold().FontSize(11).TextColor(p.Muted)
			monitorIconButton(c.Key("copy-"+title), i18n.T("复制")+title, monitorCopy).OnClick(func() { c.WriteClipboard(original); c.Toast(i18n.T("已复制原文到剪贴板")) })
		})
		content := ui.Text(c.Key("inspector-content-"+title), shown).FillWidth().Wrap().PreserveSpaces().FontSize(14).LineHeight(1.65).TextColor(p.Text)
		if presentation.Format == "code" || presentation.Format == "command" {
			content.Font(workbenchMonoFont).FontSize(13)
		}
	})
}

func (a *App) inspectorCodeEvidence(c *ui.Context, title, value string) {
	a.inspectorEvidence(c, title, value, value, messagePresentation{Format: "code"})
}

func (a *App) inspectorMessageRelations(c *ui.Context, session *bindings.SessionView, event bindings.Event) {
	p := designPalette(c)
	ui.Column(c.Key("inspector-relations-" + event.ID)).FillWidth().Gap(5).Children(func() {
		for index, turn := range session.Turns {
			if turn.ID != event.TurnID {
				continue
			}
			ui.Textf(c, i18n.T("同一任务 · T%d · %d 次工具调用"), index+1, turn.Tools).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			monitorQuietButton(c.Key("inspector-turn-"+turn.ID), i18n.T("定位到任务")).OnClick(func() { a.jumpToTurn(turn.ID) })
			break
		}
		a.mu.RLock()
		events := append([]bindings.Event(nil), a.events...)
		a.mu.RUnlock()
		for _, related := range events {
			if related.ID == event.ID || event.Tool == nil || related.Tool == nil || event.Tool.CallID == "" || related.Tool.CallID != event.Tool.CallID {
				continue
			}
			monitorQuietButton(c.Key("inspector-paired-"+related.ID), fmt.Sprintf(i18n.T("关联调用 / 结果 · 第 %d 行"), related.Line)).OnClick(func() { a.jumpToEvent(related.ID) })
		}
		if event.Tool != nil && event.Tool.ResultLine > 0 {
			ui.Textf(c, i18n.T("调用 #L%d → 配对结果 #L%d · 原文见来源"), event.Line, event.Tool.ResultLine).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		for _, failure := range session.Digest.Failures {
			if failure.ResolvedByEventID == event.ID && failure.EventID != event.ID {
				monitorQuietButton(c.Key("inspector-recovered-from-"+failure.EventID), fmt.Sprintf(i18n.T("恢复了先前失败 · 第 %d 行"), failure.Line)).OnClick(func() { a.jumpToEvent(failure.EventID) })
			}
		}
	})
}
