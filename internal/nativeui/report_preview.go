package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// A stale report generated with another redaction option is never rendered or
// exported, even for the single frame between an option change and a rebuild.
func reportPreviewText(state reportPreviewState) (string, bool) {
	if state.Loading || state.Error != "" || state.Report == nil || state.Report.Redacted != state.Redact {
		return "", false
	}
	content, _, _, err := reportExportData(*state.Report, reportSelectedFormat(state))
	return string(content), err == nil && len(content) > 0
}

// reportPreview only builds the overlay; the workbench remains mounted beneath
// it so closing a preview preserves page selection, scrolling and filters.
func (a *App) reportPreview(c *ui.Context) {
	t := c.Theme()
	p := designPalette(c)
	a.mu.RLock()
	state := a.report
	if state.Report != nil {
		copy := *state.Report
		state.Report = &copy
	}
	a.mu.RUnlock()
	if !state.Open {
		return
	}
	open := state.Open
	modal := auditDialog(c, "audit-report-modal", &open, 840, 740, func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
				title, scope := i18n.T("session_review_report"), filepath.Base(state.Path)
				if state.Scope == "project" {
					title = i18n.T("project_review_report")
					period, project := i18n.T("all_time"), state.Project
					if state.Days > 0 {
						period = fmt.Sprintf(i18n.T("last_d_days"), state.Days)
					}
					if project == "" {
						project = i18n.T("all_projects")
					} else if state.Redact {
						project = filepath.Base(project)
					}
					scope = project + " · " + period
				}
				ui.Text(c, title).Bold().FontSize(20)
				ui.Text(c, scope).Wrap().TextColor(t.TextMuted).FontSize(12)
			})
			auditTextButton(c, "close-report", "").Label(i18n.T("back")).OnClick(a.closeReport).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() { designGlyph(c, "back", 15, p.Muted); ui.Text(c, i18n.T("back_2")).FontSize(12) })
			})
		})
		notice := i18n.T("redaction_on_omit_prompts_commands_output")
		noticeColor := p.Muted
		if !state.Redact {
			notice = i18n.T("redaction_is_off_the_report_includes")
			noticeColor = t.Warning
		}
		ui.Text(c, notice).FillWidth().Wrap().FontSize(12).TextColor(noticeColor)
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			redacted := state.Redact
			if ui.Checkbox(c.Key("report-redact"), &redacted, i18n.T("share_after_redaction")).Tooltip(i18n.T("omit_prompts_commands_output_paths_and")).Disabled(state.Loading || state.Exporting).Changed() {
				a.rebuildReport(redacted)
			}
			ui.Spacer(c)
			ui.Row(c).Wrap().Gap(2).Padding(3).Border(1, t.Border).Radius(t.Radius).Children(func() {
				for _, option := range []struct{ label, format string }{{"Markdown", "markdown"}, {"JSON", "json"}, {"HTML", "html"}, {i18n.T("evidence_list"), "manifest"}} {
					button := auditTextButton(c, "report-format-"+option.format, option.label).OnClick(func() {
						a.mu.Lock()
						a.report.Format, a.report.JSON = option.format, option.format == "json"
						a.mu.Unlock()
					})
					if reportSelectedFormat(state) == option.format {
						button.Background(t.Selection).TextColor(t.Accent)
					}
				}
			})
		})
		preview, ready := reportPreviewText(state)
		status := i18n.T("no_export_preview_available")
		if state.Loading {
			status = i18n.T("generating_preview")
		} else if state.Error != "" {
			status = i18n.T("generation_failed_nothing_exported_yet")
		} else if ready {
			status = i18n.T("preview_ready_cost_is_estimated")
		}
		ui.Row(c).Gap(8).Children(func() {
			if state.Loading {
				ui.Spinner(c)
			}
			ui.Text(c, status).TextColor(t.TextMuted).FontSize(12)
		})
		if state.Error != "" {
			ui.Column(c).Gap(10).Padding(14).FillWidth().Background(t.Background).Border(1, t.Danger).Radius(t.Radius).Children(func() {
				ui.Text(c, i18n.T("report_generation_failed")+i18n.Text(state.Error)).Wrap().TextColor(t.Danger).FontSize(13)
				ui.Button(c.Key("retry-report"), i18n.T("regenerate")).OnClick(func() {
					a.rebuildReport(state.Redact)
				})
			})
		}
		content := preview
		if content == "" && !state.Loading && state.Error == "" {
			content = i18n.T("nothing_to_export_in_the_current")
		}
		ui.TextArea(c.Key("report-content"), &content).Label(i18n.T("full_report_preview")).ReadOnly(true).Grow(1).FillWidth().MinHeight(80).FontSize(12).Background(t.Background).Border(1, p.Rim).Radius(12)
		if ready {
			ui.Text(c, i18n.T("generated_at")+monitorListTimestamp(state.Report.GeneratedAt)).Wrap().TextColor(t.TextMuted).FontSize(12).Tooltip(monitorListTimeTooltip(state.Report.GeneratedAt, i18n.T("generate")))
		}
		if state.Exporting {
			ui.Text(c, i18n.T("exporting")).Role(ui.RoleStatus).TextColor(t.TextMuted).FontSize(12)
		} else if state.ExportError != "" {
			ui.Text(c, i18n.T("export_failed")+i18n.Text(state.ExportError)).Role(ui.RoleAlert).Wrap().TextColor(t.Danger).FontSize(12)
		} else if state.ExportMessage != "" {
			ui.Text(c, state.ExportMessage).Role(ui.RoleStatus).Wrap().TextColor(t.Success).FontSize(12)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			ui.Button(c.Key("copy-report"), i18n.T("copy_report")).Disabled(!ready).OnClick(func() { mygo.Clipboard.WriteText(preview); c.Toast(i18n.T("report_copied")) })
			ui.PrimaryButton(c.Key("export-report"), i18n.T("export_to_file")).Disabled(!ready || state.Exporting).OnClick(func() { a.exportReport(false) })
			ui.Button(c.Key("export-share-package"), i18n.T("export_share_package")).Disabled(!ready || state.Exporting || state.Report == nil || state.Report.HTML == "" || state.Report.Manifest == "").Tooltip(i18n.T("the_zip_includes_markdown_json_html")).OnClick(func() { a.exportReport(true) })
		})
	})
	if modal.Dismissed() {
		a.closeReport()
	}
}
