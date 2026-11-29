package nativeui

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func sanitizedAnalyticsDashboard() *store.AnalyticsDashboard {
	return &store.AnalyticsDashboard{
		TotalSessions: 8, ReadySessions: 8, MutatingSessions: 4, VerifiedSessions: 3,
		TotalInputTokens: 24000, TotalCachedTokens: 12000, TotalOutputTokens: 3400,
		CacheHitRatio: 0.5, EstimatedCostUSD: 0.12, CacheSavedUSD: 0.04, P0Sessions: 1, P1Sessions: 2,
		Projects: []store.ProjectOption{{Project: "demo", CWD: "/tmp/agentlens-demo", Sessions: 8}},
		Daily: []store.DailyBucket{
			{Date: "2026-11-24", Sessions: 2, CostUSD: 0.02},
			{Date: "2026-11-25", Sessions: 3, CostUSD: 0.05, P0Count: 1},
			{Date: "2026-11-26", Sessions: 3, CostUSD: 0.05},
		},
		Hotspots: []store.HotspotFile{
			{ResourceKey: "demo-main", Path: "src/main.go", ResolvedPath: "/tmp/agentlens-demo/src/main.go", Project: "demo", TotalWrites: 4, TotalReads: 7, SessionsTouched: 3},
			{ResourceKey: "demo-test", Path: "src/main_test.go", Project: "demo", TotalWrites: 1, TotalReads: 12, SessionsTouched: 4},
		},
		Findings: []store.AuditFindingRow{
			{RuleID: "demo-sensitive", Severity: "p0", Title: "敏感配置访问", Message: "核对虚构配置文件的访问范围。", Project: "demo", SessionID: "demo-session-1", SessionPath: "/tmp/demo-session-1.jsonl", Count: 2},
			{RuleID: "demo-verify", Severity: "p1", Title: "缺少验证记录", Message: "未观察到测试通过的证据。", Project: "demo", SessionID: "demo-session-2", SessionPath: "/tmp/demo-session-2.jsonl", Count: 1},
		},
	}
}

func assertNativeControlWithinWindow(t *testing.T, tester *ui.Tester, label string, width, height float32) {
	t.Helper()
	r, ok := tester.Find(label)
	if !ok {
		t.Fatalf("missing control %q: %q", label, tester.Texts())
	}
	if r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > width+1 || r.Y+r.H > height+1 {
		t.Fatalf("%q lies outside %.0fx%.0f window: %+v", label, width, height, r)
	}
}

func TestAuditAnalyticsNarrowModulesAndHotspotModal(t *testing.T) {
	app := &App{analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
	tester := ui.NewTester(app.renderAnalytics, 760, 700)
	for _, label := range []string{"概览与趋势", "文件热点", "规则命中", "预览审查报告", "每日活动"} {
		assertNativeControlWithinWindow(t, tester, label, 760, 700)
	}
	if err := tester.Click("文件热点"); err != nil {
		t.Fatal(err)
	}
	if app.analyticsPage != analyticsFiles {
		t.Fatal("file module did not update state")
	}
	if err := tester.Click("读取"); err != nil {
		t.Fatal(err)
	}
	if !tester.HasText("次读取") {
		t.Fatal("hotspot metric did not change")
	}
	if err := tester.Click("main.go"); err != nil {
		t.Fatal(err)
	}
	if app.selectedHotspot == nil || app.selectedHotspot.ResourceKey != "demo-main" {
		t.Fatal("hotspot selection lost sanitized file")
	}
	assertNativeControlWithinWindow(t, tester, "关闭", 760, 700)
	if err := tester.Click("规则命中"); err == nil {
		t.Fatal("modal must isolate background input")
	}
	tester.Key(0, ui.KeyEscape)
	if app.selectedHotspot != nil || tester.HasText("文件触碰详情") {
		t.Fatal("Escape did not dismiss hotspot dialog")
	}
	if err := tester.Click("规则命中"); err != nil {
		t.Fatal(err)
	}
	if err := tester.Click("P0 高危"); err != nil {
		t.Fatal(err)
	}
	if app.analyticsLevel != "p0" || tester.HasText("未观察到测试通过的证据。") {
		t.Fatal("severity filter did not exclude P1 findings")
	}
}

func TestAuditAnalyticsKPIAndWideContentConstraint(t *testing.T) {
	app := &App{analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
	tester := ui.NewTester(app.renderAnalytics, 1600, 900)
	nav, _ := tester.Find("概览与趋势")
	kpi, _ := tester.Find("验证闭环率")
	if nav.X >= kpi.X || nav.Y > kpi.Y+40 {
		t.Fatalf("modules should be a left sidebar beside content: nav=%+v kpi=%+v", nav, kpi)
	}
	if kpi.X < 400 || kpi.X+kpi.W > 1400 {
		t.Fatalf("analytics content no longer constrained: %+v", kpi)
	}
	if err := tester.Click("P0 1 · P1 2"); err != nil {
		t.Fatal(err)
	}
	if app.analyticsPage != analyticsFindings || app.analyticsLevel != "p0" {
		t.Fatal("risk KPI did not open P0 evidence module")
	}
	if !tester.HasText("敏感配置访问") {
		t.Fatal("risk group missing after KPI navigation")
	}
}

func TestAuditAnalyticsChartGroupingPreservesTotals(t *testing.T) {
	for _, length := range []int{7, 90, 200} {
		t.Run(fmt.Sprint(length), func(t *testing.T) {
			daily := make([]store.DailyBucket, length)
			start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			for i := range daily {
				daily[i] = store.DailyBucket{Date: start.AddDate(0, 0, i).Format("2006-01-02"), Sessions: 2, CostUSD: 0.01, P0Count: 1}
			}
			grain, columns := analyticsChartColumns(daily)
			sessions, p0, cost := 0, 0, 0.0
			for _, column := range columns {
				sessions += column.sessions
				p0 += column.p0
				cost += column.cost
			}
			if sessions != length*2 || p0 != length || math.Abs(cost-float64(length)*0.01) > 0.000001 {
				t.Fatal("chart aggregation changed metric totals")
			}
			if length == 7 && grain != "按日" || length == 90 && grain != "按周" || length == 200 && grain != "按月" {
				t.Fatalf("unexpected grain %s", grain)
			}
		})
	}
}

func TestAuditAnalyticsGroupFindingsCountsUniqueSessions(t *testing.T) {
	rows := sanitizedAnalyticsDashboard().Findings
	duplicate := rows[0]
	duplicate.Count = 3
	rows = append(rows, duplicate)
	groups := analyticsGroupFindings(rows, "p0", "虚构")
	if len(groups) != 1 || groups[0].occurrences != 5 || groups[0].sessions != 1 {
		t.Fatalf("incorrect evidence aggregation: %+v", groups)
	}
}
