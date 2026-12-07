package nativeui

import (
	"errors"
	"fmt"
	"testing"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/egoist/mygo/ui"
)

func readyReportApp() *App {
	return &App{reportTicket: 1, report: reportPreviewState{Open: true, Redact: true, Scope: "project", Report: syntheticShareReport()}}
}

func TestReportExportFailureRetryCancellationKeepsSnapshot(t *testing.T) {
	a := readyReportApp()
	a.errorText, a.message = "synthetic settings error", "synthetic live status"
	snapshot := a.report.Report
	request, _ := a.beginReportExport(false)
	if request.report != *snapshot || request.format != "markdown" || request.name != "agentlens-project-audit" {
		t.Fatal("export did not capture the reviewed report and format")
	}
	if _, started := a.beginReportExport(true); started {
		t.Fatal("duplicate export was not coalesced")
	}
	a.rebuildReport(false)
	if !a.report.Redact || a.report.Loading || a.report.Report != snapshot {
		t.Fatal("pending export changed the reviewed privacy setting")
	}
	tester := ui.NewTester(a.reportPreview, 760, 620)
	for _, label := range []string{"导出到文件", "导出分享包", "脱敏后分享"} {
		info, ok := tester.Access(label)
		if !ok || !info.Disabled {
			t.Fatalf("pending export allowed %s", label)
		}
	}
	tester.UseScreenReader()
	if err := tester.Click("JSON"); err != nil {
		t.Fatal(err)
	}
	if reportSelectedFormat(a.report) != "json" || request.format != "markdown" {
		t.Fatal("format browsing changed the pending export snapshot")
	}
	a.finishReportExport(request, errors.New("synthetic write failure"))
	tester.Frame()
	if _, ok := tester.AccessByRole(ui.RoleAlert, "导出失败：synthetic write failure"); !ok {
		t.Fatal("write failure was not announced in the preview")
	}
	if a.report.Exporting || a.report.Report != snapshot || a.report.Error != "" {
		t.Fatal("export failure discarded the ready preview")
	}
	retry, started := a.beginReportExport(true)
	if !started || retry.format != "zip" || retry.report != *snapshot || a.report.ExportError != "" {
		t.Fatal("retry did not use the same snapshot or clear old feedback")
	}
	a.finishReportExport(request, nil)
	if !a.report.Exporting || a.report.ExportMessage != "" {
		t.Fatal("previous completion replaced the pending retry")
	}
	a.finishReportExport(retry, fmt.Errorf("dialog: %w", errExportCanceled))
	if a.report.Exporting || a.report.ExportError != "" || a.report.ExportMessage != "" || a.report.Report != snapshot {
		t.Fatal("canceling export showed a result or discarded the report")
	}
	if a.errorText != "synthetic settings error" || a.message != "synthetic live status" {
		t.Fatal("report feedback overwrote unrelated page state")
	}
}

func TestReportExportCloseAndReopenRejectsOldFeedback(t *testing.T) {
	a := readyReportApp()
	old, _ := a.beginReportExport(false)
	a.closeReport()
	if a.report.Exporting || a.report.ExportError != "" || a.report.ExportMessage != "" {
		t.Fatal("closing preview retained pending export state")
	}
	a.report = readyReportApp().report
	a.reportTicket++
	current, _ := a.beginReportExport(false)
	a.finishReportExport(old, errors.New("synthetic old save failure"))
	if !a.report.Exporting || a.report.ExportError != "" {
		t.Fatal("closed preview feedback leaked into a new preview")
	}
	a.finishReportExport(current, nil)
	if a.report.Exporting || a.report.ExportMessage != "审计报告已导出" {
		t.Fatal("current export result was discarded")
	}
}

func TestReportExportRejectsUnsafeOrClosedPreview(t *testing.T) {
	for _, change := range []func(*App){
		func(a *App) { a.closed = true },
		func(a *App) { a.report.Open = false },
		func(a *App) { a.report.Loading = true },
		func(a *App) { a.report.Error = "synthetic generation failure" },
		func(a *App) { a.report.Redact = false },
		func(a *App) { a.report.Report = nil },
	} {
		a := readyReportApp()
		change(a)
		if _, started := a.beginReportExport(false); started {
			t.Fatal("unavailable or inconsistent preview was exported")
		}
	}
	a := readyReportApp()
	request, _ := a.beginReportExport(false)
	a.closed = true
	a.finishReportExport(request, nil)
	if a.report.ExportMessage != "" {
		t.Fatal("closed app received export feedback")
	}
}

func TestReportBuildRejectsOldOrClosedResults(t *testing.T) {
	for _, resultErr := range []error{nil, errors.New("synthetic generation failure")} {
		a := &App{reportTicket: 2, report: reportPreviewState{Open: true, Loading: true, Redact: true}}
		a.finishReportBuild(1, *syntheticShareReport(), resultErr)
		if !a.report.Loading || a.report.Report != nil || a.report.Error != "" {
			t.Fatal("previous report response changed current preview")
		}
		a.closed = true
		a.finishReportBuild(2, *syntheticShareReport(), resultErr)
		if !a.report.Loading || a.report.Report != nil || a.report.Error != "" {
			t.Fatal("closed app received a report response")
		}
	}
	a := &App{reportTicket: 2, report: reportPreviewState{Open: true, Loading: true, Redact: true}}
	a.finishReportBuild(2, audit.Report{}, errors.New("synthetic generation failure"))
	if a.report.Loading || a.report.Report != nil || a.report.Error == "" {
		t.Fatal("current generation failure did not offer recovery")
	}
}
