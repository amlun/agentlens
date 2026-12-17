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
	verify, verifyNote := "—", i18n.T("unverified")
	if digest.VerifyRuns > 0 {
		verify = fmt.Sprintf("%.0f%%", 100*float64(digest.VerifyPassed)/float64(digest.VerifyRuns))
		verifyNote = fmt.Sprintf(i18n.T("d_d_passed"), digest.VerifyPassed, digest.VerifyRuns)
	}
	tokens, tokenNote := "—", i18n.T("usage_not_recorded")
	if inspectorUsageKnown(session.Usage) {
		tokens, tokenNote = fmt.Sprint(session.Usage.Input+session.Usage.Output), i18n.T("input_output")
	}
	return []inspectorSummaryMetric{
		{i18n.T("verification_pass_rate"), verify, verifyNote}, {i18n.T("total_tokens"), tokens, tokenNote},
		{i18n.T("session_turns"), fmt.Sprint(len(session.Turns)), i18n.T("full_session")}, {i18n.T("tool_call"), fmt.Sprint(digest.TotalTools), i18n.T("full_session")},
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
			monitorIconButton(c.Key("copy-"+title), i18n.T("copy")+title, monitorCopy).OnClick(func() { c.WriteClipboard(original); c.Toast(i18n.T("copied_source_text_to_the_clipboard")) })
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
			ui.Textf(c, i18n.T("same_turn_t_d_d_tool"), index+1, turn.Tools).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			monitorQuietButton(c.Key("inspector-turn-"+turn.ID), i18n.T("jump_to_turn")).OnClick(func() { a.jumpToTurn(turn.ID) })
			break
		}
		a.mu.RLock()
		events := append([]bindings.Event(nil), a.events...)
		a.mu.RUnlock()
		for _, related := range events {
			if related.ID == event.ID || event.Tool == nil || related.Tool == nil || event.Tool.CallID == "" || related.Tool.CallID != event.Tool.CallID {
				continue
			}
			monitorQuietButton(c.Key("inspector-paired-"+related.ID), fmt.Sprintf(i18n.T("linked_call_result_line_d"), related.Line)).OnClick(func() { a.jumpToEvent(related.ID) })
		}
		if event.Tool != nil && event.Tool.ResultLine > 0 {
			ui.Textf(c, i18n.T("call_l_d_paired_result_l"), event.Line, event.Tool.ResultLine).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
		}
		for _, failure := range session.Digest.Failures {
			if failure.ResolvedByEventID == event.ID && failure.EventID != event.ID {
				monitorQuietButton(c.Key("inspector-recovered-from-"+failure.EventID), fmt.Sprintf(i18n.T("recovered_a_prior_failure_line_d"), failure.Line)).OnClick(func() { a.jumpToEvent(failure.EventID) })
			}
		}
	})
}
