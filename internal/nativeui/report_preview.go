package nativeui

import (
	"fmt"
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
	if state.JSON {
		return state.Report.JSON, state.Report.JSON != ""
	}
	return state.Report.Markdown, state.Report.Markdown != ""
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
				title, scope := "会话审查报告", filepath.Base(state.Path)
				if state.Scope == "project" {
					title = "项目审查报告"
					period, project := "全部时间", state.Project
					if state.Days > 0 {
						period = fmt.Sprintf("近 %d 天", state.Days)
					}
					if project == "" {
						project = "全部项目"
					} else if state.Redact {
						project = filepath.Base(project)
					}
					scope = project + " · " + period
				}
				ui.Text(c, title).Bold().FontSize(20)
				ui.Text(c, scope).Wrap().TextColor(t.TextMuted).FontSize(12)
			})
			auditTextButton(c, "close-report", "").Label("← 返回").OnClick(a.closeReport).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() { designGlyph(c, "back", 15, p.Muted); ui.Text(c, "返回").FontSize(12) })
			})
		})
		notice := "分享前请核对提示词、命令和代码片段；脱敏不会删除这些正文。"
		noticeColor := p.Muted
		if !state.Redact {
			notice = "脱敏已关闭，报告含绝对路径与敏感文件名。" + notice
			noticeColor = t.Warning
		}
		ui.Text(c, notice).FillWidth().Wrap().FontSize(12).TextColor(noticeColor)
		ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
			redacted := state.Redact
			if ui.Checkbox(c.Key("report-redact"), &redacted, "脱敏路径与敏感文件名").Tooltip("隐藏个人主目录、工作区外路径和敏感文件名；不删除提示词、命令或代码正文。").Disabled(state.Loading).Changed() {
				a.rebuildReport(redacted)
			}
			ui.Spacer(c)
			ui.Row(c).Gap(2).Padding(3).Border(1, t.Border).Radius(t.Radius).Children(func() {
				for index, label := range []string{"Markdown", "JSON"} {
					button := auditTextButton(c, "report-format-"+label, label).OnClick(func() { a.mu.Lock(); a.report.JSON = index == 1; a.mu.Unlock() })
					if state.JSON == (index == 1) {
						button.Background(t.Selection).TextColor(t.Accent)
					}
				}
			})
		})
		preview, ready := reportPreviewText(state)
		status := "暂无可导出预览"
		if state.Loading {
			status = "正在生成预览…"
		} else if state.Error != "" {
			status = "生成失败，尚未导出"
		} else if ready {
			status = "预览已就绪 · 成本为估算"
		}
		ui.Row(c).Gap(8).Children(func() {
			if state.Loading {
				ui.Spinner(c)
			}
			ui.Text(c, status).TextColor(t.TextMuted).FontSize(12)
		})
		if state.Error != "" {
			ui.Column(c).Gap(10).Padding(14).FillWidth().Background(t.Background).Border(1, t.Danger).Radius(t.Radius).Children(func() {
				ui.Text(c, "报告生成失败："+state.Error).Wrap().TextColor(t.Danger).FontSize(13)
				ui.Button(c.Key("retry-report"), "重新生成").OnClick(func() {
					a.mu.Lock()
					a.report.Loading, a.report.Error = true, ""
					a.reportTicket++
					ticket := a.reportTicket
					a.mu.Unlock()
					a.buildReport(ticket)
				})
			})
		}
		content := preview
		if content == "" && !state.Loading && state.Error == "" {
			content = "当前范围没有可导出的报告内容。"
		}
		ui.TextArea(c.Key("report-content"), &content).Label("报告全文预览").ReadOnly(true).Grow(1).FillWidth().MinHeight(80).FontSize(12).Background(t.Background).Border(1, p.Rim).Radius(12)
		if ready {
			ui.Text(c, "生成时间："+state.Report.GeneratedAt).Wrap().TextColor(t.TextMuted).FontSize(12)
		}
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			ui.Button(c.Key("copy-report"), "复制报告").Disabled(!ready).OnClick(func() { mygo.Clipboard.WriteText(preview); c.Toast("报告已复制") })
			ui.PrimaryButton(c.Key("export-report"), "导出到文件").Disabled(!ready).OnClick(func() {
				name := "agentlens-session-audit"
				if state.Scope == "project" {
					name = "agentlens-project-audit"
				}
				a.reportResult(a.saveReport(*state.Report, name, state.JSON))
			})
		})
	})
	if modal.Dismissed() {
		a.closeReport()
	}
}
