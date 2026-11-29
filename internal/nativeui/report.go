package nativeui

import (
	"github.com/amlun/agentlens/internal/audit"
)

func (a *App) openSessionReport() {
	a.mu.Lock()
	path, returnView, redact := a.selected, a.view, a.report.Redact
	if path == "" {
		a.mu.Unlock()
		return
	}
	a.report = reportPreviewState{Open: true, Loading: true, Redact: redact, Scope: "session", Path: path, ReturnView: returnView}
	a.reportTicket++
	ticket := a.reportTicket
	a.mu.Unlock()
	a.buildReport(ticket)
}

func (a *App) openProjectReport() {
	a.mu.Lock()
	project, days, returnView, redact := a.analyticsProject, a.analyticsDays, a.view, a.report.Redact
	a.report = reportPreviewState{Open: true, Loading: true, Redact: redact, Scope: "project", Project: project, Days: days, ReturnView: returnView}
	a.reportTicket++
	ticket := a.reportTicket
	a.mu.Unlock()
	a.buildReport(ticket)
}

func (a *App) rebuildReport(redact bool) {
	a.mu.Lock()
	if !a.report.Open || a.report.Loading {
		a.mu.Unlock()
		return
	}
	a.report.Redact = redact
	a.report.Report = nil
	a.report.Error = ""
	a.report.Loading = true
	a.reportTicket++
	ticket := a.reportTicket
	a.mu.Unlock()
	a.buildReport(ticket)
}

func (a *App) buildReport(ticket uint64) {
	a.mu.RLock()
	request := a.report
	a.mu.RUnlock()
	go func() {
		var report audit.Report
		var err error
		if request.Scope == "session" {
			report, err = a.backend.BuildSessionAuditReport(request.Path, request.Redact)
		} else {
			report, err = a.backend.BuildProjectAuditReport(request.Project, request.Days, request.Redact)
		}
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ticket != a.reportTicket || !a.report.Open {
				return
			}
			a.report.Loading = false
			if err != nil {
				a.report.Error = err.Error()
				a.report.Report = nil
				return
			}
			a.report.Error = ""
			a.report.Report = &report
		})
	}()
}

func (a *App) closeReport() {
	a.mu.Lock()
	a.report.Open = false
	a.report.Report = nil
	a.report.Error = ""
	a.mu.Unlock()
}
