package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func TestMatchesSessionFilters(t *testing.T) {
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	recent := bindings.SessionSummary{UpdatedAt: now.Add(-time.Hour).Format(time.RFC3339), RiskLevel: "p1"}
	old := bindings.SessionSummary{UpdatedAt: now.Add(-8 * 24 * time.Hour).Format(time.RFC3339), RiskLevel: "none"}
	if !matchesSessionFilter(recent, "recent", now) || matchesSessionFilter(old, "recent", now) {
		t.Fatal("recent filter did not use the seven-day window")
	}
	if !matchesSessionFilter(recent, "risk", now) || matchesSessionFilter(old, "risk", now) {
		t.Fatal("risk filter should include only P0 and P1 sessions")
	}
	if !matchesSessionFilter(old, "all", now) {
		t.Fatal("all filter unexpectedly excluded a session")
	}
}

func TestMatchesTimelineEvent(t *testing.T) {
	event := bindings.Event{
		ID: "event-1", Type: "tool", Text: "running tests",
		Tool: &bindings.Tool{Name: "exec", Input: "go test ./...", State: "failed"},
	}
	if !matchesTimelineEvent(event, "tools", "") {
		t.Fatal("tool filter excluded a tool event")
	}
	if !matchesTimelineEvent(event, "failed", "test") {
		t.Fatal("failure filter excluded a failed matching tool event")
	}
	for _, recordedFailure := range []bindings.Event{
		{Type: "system", Record: "error"},
		{Type: "lifecycle", Text: "task_failed"},
	} {
		if !matchesTimelineEvent(recordedFailure, "failed", "") {
			t.Fatalf("failure filter excluded recorded Cursor failure: %+v", recordedFailure)
		}
	}
	if matchesTimelineEvent(event, "messages", "") {
		t.Fatal("message filter included a tool event")
	}
	if matchesTimelineEvent(event, "all", "missing") {
		t.Fatal("search included an event without the requested text")
	}
}

func TestMergeTimelineDeduplicatesSortsAndCaps(t *testing.T) {
	older := []bindings.Event{{ID: "1", Sequence: 1}, {ID: "2", Sequence: 2}}
	newer := []bindings.Event{{ID: "2", Sequence: 2, Text: "updated"}, {ID: "3", Sequence: 3}}
	merged := mergeTimeline(older, newer, 2)
	if len(merged) != 2 || merged[0].ID != "2" || merged[0].Text != "updated" || merged[1].ID != "3" {
		t.Fatalf("unexpected merge: %+v", merged)
	}
	long := make([]bindings.Event, 400)
	for i := range long {
		long[i] = bindings.Event{ID: fmt.Sprint(i), Sequence: uint64(i + 1)}
	}
	merged = mergeTimeline(nil, long, 360)
	if len(merged) != 360 || merged[0].Sequence != 41 || merged[len(merged)-1].Sequence != 400 {
		t.Fatalf("unexpected bounded timeline: len=%d range=%d..%d", len(merged), merged[0].Sequence, merged[len(merged)-1].Sequence)
	}
}

func TestNativeMonitorControlsBuildAndRespond(t *testing.T) {
	app := &App{
		listFilter: "all", timelineFilter: "all", showSessions: true, showInspector: true,
		leftWidth: 275, centerWidth: 760,
	}
	tester := ui.NewTester(app.viewContent, 1440, 900)
	if tester.HasText("AgentLens") || !tester.HasText("打开一个会话") || !tester.HasText("隐藏会话 ⌘B") {
		t.Fatalf("monitor did not render expected navigation and empty state: %q", tester.Texts())
	}
	if err := tester.Click("最近 7 天"); err != nil {
		t.Fatal(err)
	}
	if app.listFilter != "recent" {
		t.Fatalf("session filter = %q, want recent", app.listFilter)
	}
	app.session = &bindings.SessionView{Summary: bindings.SessionSummary{CWD: "/tmp/demo"}}
	app.events = []bindings.Event{{ID: "failed-event", Type: "tool", Tool: &bindings.Tool{Name: "exec", State: "failed"}}}
	tester.Frame()
	if err := tester.Click("异常 1"); err != nil {
		t.Fatal(err)
	}
	if app.timelineFilter != "issue" {
		t.Fatalf("timeline filter = %q, want issue", app.timelineFilter)
	}
}

func TestAnalyticsAndSettingsViewsRenderNativeControls(t *testing.T) {
	analytics := &App{
		view: viewAnalytics, analyticsDays: 7,
		analytics: &store.AnalyticsDashboard{
			TotalSessions: 4, VerifiedSessions: 2, UnresolvedFailures: 1,
			Daily: []store.DailyBucket{{Date: "2026-11-28", Sessions: 4, CostUSD: 0.12}},
		},
	}
	analyticsTester := ui.NewTester(analytics.viewContent, 1440, 900)
	for _, label := range []string{"统计与审计", "每日活动", "文件热点", "预览审查报告", "概览与趋势", "规则命中"} {
		if !analyticsTester.HasText(label) {
			t.Errorf("analytics view is missing %q", label)
		}
	}
	if err := analyticsTester.Click("文件热点"); err != nil {
		t.Fatal(err)
	}
	if !analyticsTester.HasText("文件触碰热点") {
		t.Errorf("file hotspot module did not open: %q", analyticsTester.Texts())
	}

	settings := &App{
		view: viewSettings, settingsPage: settingsRules, theme: "system",
		rules: []guardrails.Rule{{ID: "rule-1", Name: "安全检查", Description: "说明", Severity: "p1", Enabled: true}},
	}
	settingsTester := ui.NewTester(settings.viewContent, 1440, 900)
	for _, label := range []string{"设置", "审查规则", "安全检查", "恢复默认", "新增自定义规则"} {
		if !settingsTester.HasText(label) {
			t.Errorf("settings view is missing %q", label)
		}
	}

	indexSettings := &App{view: viewSettings, settingsPage: settingsIndex, theme: "system", status: &store.Status{IndexedSessions: 3, TotalFindings: 4, FileSize: 1024}}
	indexTester := ui.NewTester(indexSettings.viewContent, 1440, 900)
	for _, label := range []string{"本机索引", "重建索引", "清空索引", "数据库路径"} {
		if !indexTester.HasText(label) {
			t.Errorf("index settings view is missing %q", label)
		}
	}
}

func TestRuleEditorEscapeClosesDiscardConfirmation(t *testing.T) {
	app := &App{
		view: viewSettings, settingsPage: settingsRules, theme: "system",
		rules: []guardrails.Rule{{ID: "rule-1", Name: "安全检查", Description: "说明", Severity: "p1", Enabled: true}},
	}
	tester := ui.NewTester(app.viewContent, 1440, 900)
	if err := tester.Click("＋ 新增自定义规则"); err != nil {
		t.Fatal(err)
	}
	app.ruleEditor.Draft.Name = "未保存规则"
	tester.Frame()
	if err := tester.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if app.ruleEditor == nil || !app.ruleEditor.ConfirmDiscard {
		t.Fatal("cancel should ask before discarding a changed rule")
	}
	tester.Key(0, ui.KeyEscape)
	if app.ruleEditor == nil || app.ruleEditor.ConfirmDiscard {
		t.Fatal("Escape should close the discard confirmation and keep the rule editor open")
	}
	if tester.HasText("放弃未保存的修改？") {
		t.Fatal("discard confirmation remained visible after Escape")
	}
}
