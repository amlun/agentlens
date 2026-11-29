package nativeui

import (
	"testing"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/egoist/mygo/ui"
)

func TestAuditReportOverlayNarrowFormatAndEscape(t *testing.T) {
	app := &App{report: reportPreviewState{
		Open: true, Scope: "project", Project: "/tmp/agentlens-demo", Days: 7, Redact: true,
		Report: &audit.Report{Redacted: true, Markdown: "# Sanitized audit\n\nNo private session data.", JSON: `{"scope":"demo","redacted":true}`, GeneratedAt: "2026-11-28T12:00:00Z"},
	}}
	backgroundClicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Button(c, "后台操作").OnClick(func() { backgroundClicks++ })
		app.reportPreview(c)
	}, 760, 620)
	for _, label := range []string{"← 返回", "Markdown", "JSON", "复制报告", "导出到文件"} {
		assertNativeControlWithinWindow(t, tester, label, 760, 620)
	}
	if err := tester.Click("后台操作"); err == nil || backgroundClicks != 0 {
		t.Fatal("report overlay did not isolate background input")
	}
	if err := tester.Click("JSON"); err != nil {
		t.Fatal(err)
	}
	if !app.report.JSON {
		t.Fatal("format selector did not update report state")
	}
	text, ready := reportPreviewText(app.report)
	if !ready || text != app.report.Report.JSON {
		t.Fatal("JSON preview does not use the ready report")
	}
	tester.Key(0, ui.KeyEscape)
	if app.report.Open || tester.HasText("项目审查报告") {
		t.Fatal("Escape did not close report overlay")
	}
	if err := tester.Click("后台操作"); err != nil {
		t.Fatal(err)
	}
	if backgroundClicks != 1 {
		t.Fatal("background input was not restored after report dismissal")
	}
}

func TestAuditReportNeverShowsStaleOrEmptyContent(t *testing.T) {
	for _, state := range []reportPreviewState{
		{Redact: true, Report: &audit.Report{Redacted: false, Markdown: "private stale preview"}},
		{Redact: true, Loading: true, Report: &audit.Report{Redacted: true, Markdown: "old loading preview"}},
		{Redact: true, Error: "demo failure", Report: &audit.Report{Redacted: true, Markdown: "failed preview"}},
		{Redact: true, Report: &audit.Report{Redacted: true}},
	} {
		if text, ready := reportPreviewText(state); text != "" || ready {
			t.Fatalf("unsafe or empty preview was exportable: %q", text)
		}
	}
}

func TestAuditReportOpticalSupportedWidthsAndPreferences(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, prefs := range []ui.Preferences{{ReduceMotion: true}, {HighContrast: true}} {
			app := &App{report: reportPreviewState{
				Open: true, Scope: "project", Project: "/tmp/agentlens-demo", Redact: true,
				Report: &audit.Report{Redacted: true, Markdown: "# Sanitized preview", GeneratedAt: "2026-11-28T12:00:00Z"},
			}}
			tester := ui.NewTesterWith(app.reportPreview, width, 850, ui.TesterOptions{Preferences: prefs})
			for _, label := range []string{"项目审查报告", "脱敏路径与敏感文件名", "报告全文预览", "复制报告", "导出到文件"} {
				assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
			}
			if !tester.HasText("脱敏不会删除这些正文") || !tester.HasText("成本为估算") {
				t.Fatal("report decoration must retain disclosure and uncertainty copy")
			}
			if tester.FramePending() {
				t.Fatal("accessibility preferences must bypass decorative dialog animation")
			}
		}
	}
}
