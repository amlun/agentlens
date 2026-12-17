package nativeui

import (
	"errors"
	"github.com/amlun/agentlens/internal/i18n"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/egoist/mygo"
)

var errExportCanceled = errors.New(i18n.T("export_canceled"))

type reportExportRequest struct {
	ticket        uint64
	previewTicket uint64
	report        audit.Report
	name          string
	format        string
}

func (a *App) beginReportExport(sharePackage bool) (reportExportRequest, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || !a.report.Open || a.report.Exporting {
		return reportExportRequest{}, false
	}
	if _, ready := reportPreviewText(a.report); !ready {
		return reportExportRequest{}, false
	}
	format, name := reportSelectedFormat(a.report), "agentlens-session-audit"
	if a.report.Scope == "project" {
		name = "agentlens-project-audit"
	}
	if sharePackage {
		format, name = "zip", "agentlens-evidence"
	}
	a.reportExportTicket++
	a.report.Exporting = true
	a.report.ExportError, a.report.ExportMessage = "", ""
	return reportExportRequest{a.reportExportTicket, a.reportTicket, *a.report.Report, name, format}, true
}

func (a *App) finishReportExport(request reportExportRequest, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || !a.report.Open || !a.report.Exporting || request.ticket != a.reportExportTicket || request.previewTicket != a.reportTicket {
		return
	}
	a.report.Exporting = false
	if errors.Is(err, errExportCanceled) {
		return
	}
	if err != nil {
		a.report.ExportError = err.Error()
		return
	}
	a.report.ExportMessage = i18n.T("audit_report_exported")
}

func (a *App) exportReport(sharePackage bool) {
	request, start := a.beginReportExport(sharePackage)
	if !start {
		return
	}
	go func() {
		err := a.saveReportFormat(request.report, request.name, request.format)
		a.window.Update(func() { a.finishReportExport(request, err) })
	}()
}

func (a *App) saveReportFormat(report audit.Report, name, format string) error {
	data, ext, label, err := reportExportData(report, format)
	if err != nil {
		return err
	}
	filter := mygo.FileFilter{Name: label, Extensions: []string{strings.TrimPrefix(ext, ".")}}
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: a.window, Title: i18n.T("export_audit_report"), DefaultPath: name + ext,
		Filters: []mygo.FileFilter{filter}, CreateDirectories: true,
	})
	if err != nil || path == "" {
		if err == nil {
			return errExportCanceled
		}
		return err
	}
	return writeReportFile(path, data)
}

// Keep an existing report intact if writing or closing the replacement fails.
// The temporary file is on the same filesystem and is private from creation.
func writeReportFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".agentlens-report-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
