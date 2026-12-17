package nativeui

import (
	"github.com/amlun/agentlens/internal/i18n"
	"github.com/amlun/agentlens/internal/store"
)

func (a *App) beginIndexMaintenance() (uint64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.indexBusy {
		return 0, false
	}
	a.indexBusy, a.loading, a.errorText = true, true, ""
	a.settingsTicket++
	a.listTicket++
	a.listRefreshing, a.loadingList = false, false
	a.invalidateAnalyticsLocked(true)
	return a.settingsTicket, true
}

func (a *App) finishIndexMaintenance(ticket uint64, status store.Status, err error) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || !a.indexBusy || ticket != a.settingsTicket {
		return false
	}
	a.indexBusy, a.loading = false, false
	if err != nil {
		a.errorText = err.Error()
		a.analyticsError = i18n.T("索引维护未能完成，可以重新加载已保存的统计。")
		return false
	}
	a.status, a.errorText = &status, ""
	// The old badges were derived from the previous index. A rebuild's list
	// refresh restores current badges; clearing leaves them unknown until sync.
	for i := range a.sessions {
		a.sessions[i].IndexStatus, a.sessions[i].IndexError = "", ""
		a.sessions[i].RiskLevel, a.sessions[i].FindingCount, a.sessions[i].EstimatedCostUSD = "", 0, 0
	}
	return true
}
