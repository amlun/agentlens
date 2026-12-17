package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/store"
)

const analyticsCacheLifetime = time.Minute

type analyticsRequest struct {
	ticket   uint64
	project  string
	days     int
	revision uint64
}

func (a *App) beginAnalyticsLoad(force bool) (analyticsRequest, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.indexBusy {
		return analyticsRequest{}, false
	}
	project, days := a.analyticsProject, a.analyticsDays
	var revision uint64
	if a.backend != nil {
		revision = a.backend.GetAnalyticsRevision()
	}
	if a.analyticsLoading && a.analyticsRequest.project == project && a.analyticsRequest.days == days && a.analyticsRequest.revision == revision {
		return a.analyticsRequest, false
	}
	matching := a.analytics != nil && a.analytics.ProjectFilter == project && a.analytics.DaysFilter == days
	if !force && matching && !a.analyticsDirty && a.analyticsRevision == revision && time.Since(a.analyticsLoadedAt) < analyticsCacheLifetime {
		return analyticsRequest{}, false
	}
	if !matching {
		a.analytics, a.selectedHotspot = nil, nil
	}
	a.analyticsTicket++
	a.analyticsRequest = analyticsRequest{ticket: a.analyticsTicket, project: project, days: days, revision: revision}
	a.analyticsLoading, a.analyticsError = true, ""
	return a.analyticsRequest, true
}

func (a *App) finishAnalyticsLoad(request analyticsRequest, dash store.AnalyticsDashboard, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.indexBusy || request.ticket != a.analyticsTicket || request.project != a.analyticsProject || request.days != a.analyticsDays {
		return
	}
	a.analyticsLoading = false
	if err != nil {
		a.analyticsError, a.analyticsDirty = err.Error(), true
		return
	}
	a.analytics, a.selectedHotspot = &dash, nil
	a.analyticsLoadedAt, a.analyticsDirty, a.analyticsError = time.Now(), false, ""
	a.analyticsRevision = request.revision
}

// Invalidating the ticket prevents a read started before an index change from
// making a stale dashboard look current when its response arrives later.
func (a *App) invalidateAnalyticsLocked(drop bool) {
	a.analyticsTicket++
	a.analyticsDirty, a.analyticsLoading, a.analyticsError = true, false, ""
	if drop {
		a.analytics, a.selectedHotspot = nil, nil
	}
}

func (a *App) applyIndexPush(push bindings.IndexPush) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.indexBusy {
		return false
	}
	status := store.Status{}
	if a.status != nil {
		status = *a.status
	}
	status.Indexing, status.IndexDone, status.IndexTotal = push.Indexing, push.Done, push.Total
	a.status = &status
	a.invalidateAnalyticsLocked(false)
	if push.Failed {
		a.errorText = i18n.T("索引过程未能完成；现有源日志仍保留。")
		a.analyticsError = i18n.T("索引更新未能完成，可以重新加载已保存的统计。")
	}
	return !push.Indexing && !push.Failed
}

func (a *App) refreshVisibleAnalytics() {
	a.mu.RLock()
	visible := a.view == viewAnalytics
	a.mu.RUnlock()
	if visible {
		a.queryAnalytics(false)
	}
}
