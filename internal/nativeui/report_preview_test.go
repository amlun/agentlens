package nativeui

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func TestReportExportResultVisibleInPreview(t *testing.T) {
	for _, outcome := range []struct {
		name string
		err  error
		want string
	}{
		{"failure", errors.New("synthetic save failure"), "导出失败"},
		{"success", nil, "审计报告已导出"},
	} {
		t.Run(outcome.name, func(t *testing.T) {
			app := &App{view: viewAnalytics, report: reportPreviewState{Open: true, Redact: true, Report: syntheticShareReport()}}
			request, started := app.beginReportExport(false)
			if !started {
				t.Fatal("ready preview did not start export")
			}
			app.finishReportExport(request, outcome.err)
			tester := ui.NewTester(app.reportPreview, 760, 620)
			if !tester.HasText(outcome.want) {
				t.Fatalf("export %s is not visible in the active report preview", outcome.name)
			}
		})
	}
}

func TestReportExportFeedbackKeepsControlsReachable(t *testing.T) {
	for _, width := range []int{760, 980} {
		app := readyReportApp()
		request, _ := app.beginReportExport(false)
		app.finishReportExport(request, errors.New(strings.Repeat("synthetic-directory/", 24)+"report.md: synthetic write failure"))
		tester := ui.NewTester(app.reportPreview, width, 620)
		for _, label := range []string{"← 返回", "脱敏后分享", "报告全文预览", "复制报告", "导出到文件", "导出分享包"} {
			assertNativeControlWithinWindow(t, tester, label, float32(width), 620)
		}
		found := make(map[string]bool)
		for range 24 {
			tester.Key(0, ui.KeyTab)
			for _, label := range []string{"复制报告", "导出到文件", "导出分享包"} {
				if tester.Focused(label) {
					found[label] = true
				}
			}
		}
		if len(found) != 3 {
			t.Fatalf("width %d: export recovery actions are not reachable with Tab: %v", width, found)
		}
		tester.Key(0, ui.KeyEscape)
		if app.report.Open || app.report.ExportError != "" {
			t.Fatal("Escape did not dismiss preview and old feedback")
		}
	}
}

func TestAuditReportOverlayNarrowFormatAndEscape(t *testing.T) {
	app := &App{report: reportPreviewState{
		Open: true, Scope: "project", Project: "/tmp/agentlens-demo", Days: 7, Redact: true,
		Report: syntheticShareReport(),
	}}
	backgroundClicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Button(c, "后台操作").OnClick(func() { backgroundClicks++ })
		app.reportPreview(c)
	}, 760, 620)
	for _, label := range []string{"← 返回", "Markdown", "JSON", "HTML", "证据清单", "复制报告", "导出到文件", "导出分享包"} {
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
	for _, option := range []struct{ label, format string }{{"HTML", "html"}, {"证据清单", "manifest"}, {"Markdown", "markdown"}} {
		if err := tester.Click(option.label); err != nil {
			t.Fatal(err)
		}
		if got := reportSelectedFormat(app.report); got != option.format {
			t.Fatalf("format=%q, want %q", got, option.format)
		}
		data, _, _, err := reportExportData(*app.report.Report, option.format)
		if preview, ready := reportPreviewText(app.report); err != nil || !ready || preview != string(data) {
			t.Fatalf("%s preview differs from export: %v", option.format, err)
		}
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
		for _, format := range []string{"markdown", "json", "html", "manifest"} {
			state.Format = format
			if text, ready := reportPreviewText(state); text != "" || ready {
				t.Fatalf("unsafe or empty %s preview was exportable: %q", format, text)
			}
			app := &App{report: state}
			app.report.Open = true
			tester := ui.NewTester(app.reportPreview, 980, 850)
			for _, label := range []string{"复制报告", "导出到文件", "导出分享包"} {
				info, ok := tester.AccessByRole(ui.RoleButton, label)
				if !ok || !info.Disabled {
					t.Fatalf("unsafe %s preview enabled %q", format, label)
				}
			}
		}
	}
}

func TestAuditReportOpticalSupportedWidthsAndPreferences(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, prefs := range []ui.Preferences{{ReduceMotion: true}, {HighContrast: true}} {
			app := &App{report: reportPreviewState{
				Open: true, Scope: "project", Project: "/tmp/agentlens-demo", Redact: true,
				Report: syntheticShareReport(),
			}}
			tester := ui.NewTesterWith(app.reportPreview, width, 850, ui.TesterOptions{Preferences: prefs})
			for _, label := range []string{"项目审查报告", "脱敏后分享", "报告全文预览", "复制报告", "导出到文件", "导出分享包"} {
				assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
			}
			if !tester.HasText("省略提示词、命令、输出、路径和敏感文件名") || !tester.HasText("成本为估算") {
				t.Fatal("report decoration must retain disclosure and uncertainty copy")
			}
			if tester.FramePending() {
				t.Fatal("accessibility preferences must bypass decorative dialog animation")
			}
		}
	}
}

func syntheticShareReport() *audit.Report {
	report := audit.BuildProjectReport(store.AnalyticsDashboard{}, true)
	return &report
}

func TestReportFormatsAndShareArchiveUsePreviewSnapshot(t *testing.T) {
	report := *syntheticShareReport()
	want := map[string]string{"markdown": report.Markdown, "json": report.JSON, "html": report.HTML, "manifest": report.Manifest}
	for format, text := range want {
		data, ext, label, err := reportExportData(report, format)
		if err != nil || string(data) != text || ext == "" || label == "" {
			t.Fatalf("%s export differs from preview: %v", format, err)
		}
	}
	data, ext, _, err := reportExportData(report, "zip")
	if err != nil || ext != ".zip" {
		t.Fatalf("share export: extension=%q, error=%v", ext, err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"report.md": report.Markdown, "report.json": report.JSON, "report.html": report.HTML, "evidence-manifest.json": report.Manifest}
	if len(archive.File) != len(files) {
		t.Fatalf("share package contains %d files", len(archive.File))
	}
	for _, file := range archive.File {
		r, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		content, readErr := io.ReadAll(r)
		r.Close()
		if expected, ok := files[file.Name]; readErr != nil || !ok || string(content) != expected {
			t.Fatalf("%s differs from preview snapshot: %v", file.Name, readErr)
		}
	}
	if _, _, _, err := reportExportData(report, "unsupported"); err == nil {
		t.Fatal("unknown export format should fail")
	}
}
