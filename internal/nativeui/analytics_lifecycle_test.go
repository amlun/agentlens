package nativeui

import (
	"errors"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/model"
	"github.com/amlun/agentlens/internal/session"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func TestAnalyticsDoesNotDisplaySettingsLoadingOrError(t *testing.T) {
	for _, width := range []int{760, 1280} {
		a := &App{analytics: sanitizedAnalyticsDashboard(), analyticsDays: 7, loading: true, errorText: "synthetic settings failure"}
		tt := ui.NewTester(a.renderAnalytics, width, 850)
		tt.Advance(time.Second)
		for _, text := range []string{"正在更新统计…", "统计未能载入", "synthetic settings failure"} {
			if tt.HasText(text) {
				t.Errorf("width %d: unrelated settings state appeared in analytics: %s", width, text)
			}
		}
	}
}

func TestAnalyticsCacheReusesScopeAndCoalescesRequests(t *testing.T) {
	a := &App{analyticsDays: 7}
	request, start := a.beginAnalyticsLoad(false)
	if !start {
		t.Fatal("first visit did not request statistics")
	}
	if duplicate, start := a.beginAnalyticsLoad(true); start || duplicate != request {
		t.Fatal("same scope started another query while one was pending")
	}
	dash := store.AnalyticsDashboard{DaysFilter: 7, TotalSessions: 3}
	a.finishAnalyticsLoad(request, dash, nil)
	for range 10 {
		a.setView(viewMonitor)
		a.setView(viewAnalytics)
		if a.analyticsLoading || a.analyticsTicket != request.ticket || a.analytics.TotalSessions != 3 {
			t.Fatal("returning to statistics did not reuse the current dashboard")
		}
	}
	if _, start := a.beginAnalyticsLoad(true); !start {
		t.Fatal("manual refresh did not bypass the cache")
	}
}

func TestAnalyticsScopeChangeRejectsOldResultsAndErrors(t *testing.T) {
	a := &App{analyticsDays: 7}
	old, _ := a.beginAnalyticsLoad(false)
	a.analyticsProject, a.analyticsDays = "synthetic-project", 30
	current, start := a.beginAnalyticsLoad(false)
	if !start || current.ticket == old.ticket {
		t.Fatal("changed filters reused the previous request")
	}
	for _, err := range []error{nil, errors.New("synthetic old response")} {
		a.finishAnalyticsLoad(old, store.AnalyticsDashboard{TotalSessions: 99}, err)
		if a.analytics != nil || !a.analyticsLoading || a.analyticsError != "" {
			t.Fatal("old filter response replaced current loading state")
		}
	}
	a.finishAnalyticsLoad(current, store.AnalyticsDashboard{ProjectFilter: current.project, DaysFilter: current.days, TotalSessions: 2}, nil)
	if a.analyticsLoading || a.analytics.TotalSessions != 2 {
		t.Fatal("current response was discarded")
	}
	a.analyticsDays = 0
	if _, start := a.beginAnalyticsLoad(false); !start || a.analytics != nil {
		t.Fatal("new range displayed a dashboard belonging to the old range")
	}
}

func TestAnalyticsExpiredCacheAndFailuresCanReload(t *testing.T) {
	a := &App{analyticsDays: 7, analytics: &store.AnalyticsDashboard{DaysFilter: 7}, analyticsLoadedAt: time.Now().Add(-2 * analyticsCacheLifetime)}
	request, start := a.beginAnalyticsLoad(false)
	if !start {
		t.Fatal("expired rolling time range stayed cached")
	}
	a.finishAnalyticsLoad(request, store.AnalyticsDashboard{}, errors.New("synthetic query failure"))
	if a.analyticsLoading || a.analyticsError != "synthetic query failure" {
		t.Fatal("query failure did not leave a recoverable state")
	}
	retry, start := a.beginAnalyticsLoad(false)
	if !start || a.analyticsError != "" {
		t.Fatal("revisiting after failure did not retry")
	}
	a.finishAnalyticsLoad(retry, store.AnalyticsDashboard{DaysFilter: 7}, nil)
	if a.analyticsDirty || a.analyticsError != "" || a.analyticsLoading {
		t.Fatal("retry did not restore a current dashboard")
	}
}

func TestIndexPushInvalidatesAnalyticsWithoutMutatingPublishedStatus(t *testing.T) {
	previous := &store.Status{IndexedSessions: 3}
	a := &App{status: previous, analyticsDays: 7, analytics: &store.AnalyticsDashboard{DaysFilter: 7}, analyticsLoadedAt: time.Now()}
	request, _ := a.beginAnalyticsLoad(true)
	if a.applyIndexPush(bindings.IndexPush{Indexing: true, Done: 1, Total: 2}) {
		t.Fatal("partial index progress triggered a completion refresh")
	}
	if previous.Indexing || a.status == previous || !a.analyticsDirty {
		t.Fatal("index progress mutated a published status or retained valid cache")
	}
	a.finishAnalyticsLoad(request, store.AnalyticsDashboard{DaysFilter: 7, TotalSessions: 99}, nil)
	if a.analytics.TotalSessions == 99 {
		t.Fatal("query from before index update became current")
	}
	if !a.applyIndexPush(bindings.IndexPush{Done: 2, Total: 2}) {
		t.Fatal("index completion did not request a refresh")
	}
	if _, start := a.beginAnalyticsLoad(false); !start {
		t.Fatal("index completion left stale statistics cached")
	}
}

func TestClearIndexInvalidatesDashboardHotspotAndPendingResponses(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	path := "/synthetic/cache/session.jsonl"
	_, err = st.SyncSessions([]session.Summary{{Path: path, ID: "synthetic", Agent: "codex", Size: 1, UpdatedAt: time.Now()}}, func(string) (model.Session, error) {
		return model.Session{Path: path, ID: "synthetic", Agent: "codex"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{backend: bindings.NewAppWithStore(nil, st), settingsPage: settingsIndex, analyticsDays: 7,
		analytics: &store.AnalyticsDashboard{DaysFilter: 7, TotalSessions: 1}, selectedHotspot: &store.HotspotFile{Path: "synthetic.go"},
		sessions: []bindings.SessionSummary{{Path: path, IndexStatus: "ready", RiskLevel: "p1", FindingCount: 2, EstimatedCostUSD: 1}},
		selected: path, events: []bindings.Event{{ID: "synthetic-event"}}, listRefreshing: true, settingsTicket: 5}
	t.Cleanup(func() { _ = a.Close() })
	old, _ := a.beginAnalyticsLoad(true)
	ticket, start := a.beginIndexMaintenance()
	if !start || ticket == 5 || a.analytics != nil || a.selectedHotspot != nil {
		t.Fatal("maintenance retained old statistics, detail, or settings response identity")
	}
	if _, start := a.beginSessionRefresh(true); start {
		t.Fatal("maintenance allowed a sidebar scan to refill old badges")
	}
	if _, start := a.beginAnalyticsLoad(true); start {
		t.Fatal("maintenance allowed an overlapping statistics query")
	}
	status, err := a.backend.ClearIndex()
	if err != nil || !a.finishIndexMaintenance(ticket, status, err) {
		t.Fatalf("synthetic clear failed: %v", err)
	}
	for _, lateErr := range []error{nil, errors.New("synthetic stale query failure")} {
		a.finishAnalyticsLoad(old, store.AnalyticsDashboard{TotalSessions: 99}, lateErr)
	}
	if a.analytics != nil || a.analyticsLoading || a.analyticsError != "" || a.status.IndexedSessions != 0 || a.indexBusy || a.loading {
		t.Fatal("cleared index was replaced by cached or late state")
	}
	row := a.sessions[0]
	if row.IndexStatus != "" || row.RiskLevel != "" || row.FindingCount != 0 || row.EstimatedCostUSD != 0 {
		t.Fatal("sidebar retained badges from cleared index")
	}
	if a.selected != path || len(a.events) != 1 || a.events[0].ID != "synthetic-event" {
		t.Fatal("clearing derived index disturbed the current session")
	}
	for _, width := range []int{760, 1280} {
		tt := ui.NewTester(a.renderAnalytics, width, 850)
		tt.Advance(time.Second)
		if !tt.HasText("正在准备本机统计数据…") {
			t.Fatal("analytics still rendered cleared statistics")
		}
	}
}

func TestIndexMaintenanceFailureAndClosedAppRejectLateWork(t *testing.T) {
	a := &App{status: &store.Status{IndexedSessions: 3}}
	ticket, _ := a.beginIndexMaintenance()
	if _, start := a.beginIndexMaintenance(); start {
		t.Fatal("duplicate maintenance started")
	}
	if a.applyIndexPush(bindings.IndexPush{Done: 99, Total: 99}) {
		t.Fatal("old index push refreshed during maintenance")
	}
	if a.finishIndexMaintenance(ticket+1, store.Status{}, nil) || !a.indexBusy {
		t.Fatal("unrelated completion released pending maintenance")
	}
	if a.finishIndexMaintenance(ticket, store.Status{}, errors.New("synthetic maintenance failure")) || a.indexBusy || a.loading || a.errorText == "" || a.status.IndexedSessions != 3 {
		t.Fatal("failed maintenance did not leave a retryable state")
	}
	a.closed = true
	if _, start := a.beginAnalyticsLoad(true); start {
		t.Fatal("closed app queried statistics")
	}
	if _, start := a.beginIndexMaintenance(); start {
		t.Fatal("closed app started maintenance")
	}
}

func TestAnalyticsCacheDetectsIndexWritesWithoutProgressEvents(t *testing.T) {
	for _, mutation := range []string{"session write", "prune"} {
		t.Run(mutation, func(t *testing.T) {
			st, err := store.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			backend := bindings.NewAppWithStore(nil, st)
			t.Cleanup(func() { _ = backend.Close() })
			loaded := model.Session{Path: "/synthetic/live.jsonl", ID: "synthetic", Agent: "codex"}
			sum := session.Summary{Path: loaded.Path, ID: loaded.ID, Agent: loaded.Agent, Size: 1, UpdatedAt: time.Now()}
			if _, _, err := st.IndexOne(loaded, sum); err != nil {
				t.Fatal(err)
			}
			a := &App{backend: backend}
			request, _ := a.beginAnalyticsLoad(false)
			dash, err := backend.GetAnalytics("", 0)
			if err != nil {
				t.Fatal(err)
			}
			a.finishAnalyticsLoad(request, dash, nil)
			if _, start := a.beginAnalyticsLoad(false); start {
				t.Fatal("unchanged index was not cached")
			}
			if mutation == "session write" {
				loaded.Usage.Input = 123
				sum.Size++
				if _, _, err := st.IndexOne(loaded, sum); err != nil {
					t.Fatal(err)
				}
			} else if _, err := st.SyncSessions(nil, nil); err != nil {
				t.Fatal(err)
			}
			if _, start := a.beginAnalyticsLoad(false); !start {
				t.Fatal("committed index mutation without a progress event left statistics cached")
			}
		})
	}
}

func TestAnalyticsIndexFailureShowsRetryAfterDiscardingQuery(t *testing.T) {
	a := &App{analyticsDays: 7}
	request, _ := a.beginAnalyticsLoad(false)
	a.applyIndexPush(bindings.IndexPush{Indexing: true, Total: 1})
	a.applyIndexPush(bindings.IndexPush{Failed: true, Total: 1})
	a.finishAnalyticsLoad(request, store.AnalyticsDashboard{DaysFilter: 7}, nil)
	tt := ui.NewTester(a.renderAnalytics, 760, 850)
	tt.Advance(time.Second)
	if !tt.HasText("统计未能载入") || !tt.HasText("重新加载") {
		t.Fatal("failed index left statistics preparing indefinitely without a retry")
	}
}

func TestAnalyticsMaintenanceFailureOffersRetryAfterNavigation(t *testing.T) {
	a := &App{view: viewSettings, analytics: sanitizedAnalyticsDashboard()}
	ticket, _ := a.beginIndexMaintenance()
	a.setView(viewAnalytics)
	a.finishIndexMaintenance(ticket, store.Status{}, errors.New("synthetic maintenance failure"))
	tt := ui.NewTester(a.renderAnalytics, 760, 850)
	tt.Advance(time.Second)
	if !tt.HasText("统计未能载入") || !tt.HasText("重新加载") {
		t.Fatal("failed maintenance left the visible analytics page preparing without recovery")
	}
}
