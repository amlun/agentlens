package nativeui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/audit"
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func calmAssertNoDecorativeCopy(t *testing.T, tester *ui.Tester) {
	t.Helper()
	for _, copy := range []string{
		"ANALYSIS /", "PREFERENCES /", "LOCAL EVIDENCE", "LOCAL WORKBENCH",
		"本机日志 · 只读接入", "所有偏好与审查规则保存在本机", "从全局概览到文件与规则",
		"管理界面偏好、审查规则", "搜索本地会话、任务、风险信号或常用操作",
	} {
		if tester.HasText(copy) {
			t.Errorf("decorative or repeated copy still visible: %q", copy)
		}
	}
}

func calmSnapshot(t *testing.T, tester *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("AGENTLENS_CALM_PANELS_SNAPSHOT_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, tester.Image()); err != nil {
		t.Fatal(err)
	}
}

// All dashboards, settings and report content below are synthetic. No tests
// discover logs, export files, install updates, or invoke backend operations.
func TestCalmPanelsSupportedLayouts(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			for page := analyticsOverview; page <= analyticsFindings; page++ {
				t.Run(fmt.Sprintf("analytics-%d/%d/%s", page, width, theme), func(t *testing.T) {
					app := &App{theme: theme, analyticsPage: page, analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
					tester := ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderAnalytics(c) }, width, 850)
					tester.Advance(500 * time.Millisecond)
					for _, label := range []string{"统计与审计", "统计项目", "近 7 天", "刷新", "预览审查报告", "概览与趋势", "文件热点", "规则命中"} {
						assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
					}
					calmAssertNoDecorativeCopy(t, tester)
					if tester.FramePending() {
						t.Fatal("settled panel still requests animation frames")
					}
					calmSnapshot(t, tester, fmt.Sprintf("analytics-%d-%s-%d", page, theme, width))
				})
			}
			for page := settingsAppearance; page <= settingsIndex; page++ {
				t.Run(fmt.Sprintf("settings-%d/%d/%s", page, width, theme), func(t *testing.T) {
					app := sanitizedSettingsApp()
					app.theme, app.settingsPage = theme, page
					tester := ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderSettings(c) }, width, 850)
					tester.Advance(500 * time.Millisecond)
					for _, label := range []string{"设置", "返回会话 ⌘1", "外观与更新", "审查规则", "索引维护"} {
						assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
					}
					calmAssertNoDecorativeCopy(t, tester)
					calmSnapshot(t, tester, fmt.Sprintf("settings-%d-%s-%d", page, theme, width))
				})
			}
		}
	}
}

func TestCalmAnalyticsKPIMethodologyIsAvailableNotRepeated(t *testing.T) {
	app := &App{analytics: sanitizedAnalyticsDashboard(), analyticsDays: 7}
	tester := ui.NewTesterWith(app.renderAnalytics, 980, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	for _, text := range []string{"75%", "$0.12", "P0 1 · P1 2", "统计口径", "Token 用量"} {
		if !tester.HasText(text) {
			t.Errorf("missing KPI data or methodology entry %q", text)
		}
	}
	if tester.HasText("按每个会话的最高规则级别计数") || tester.HasText("失败后未观察到同类命令通过") {
		t.Fatal("KPI methodology should not occupy every card")
	}
	// Token usage and methodology are always-visible cards now, not collapsibles.
	for _, text := range []string{"非账单", "缓存命中 50%", "Token 构成", "不是账单", "统计整个会话", "之后没有新变更"} {
		if !tester.HasText(text) {
			t.Errorf("token or methodology card lost %q", text)
		}
	}
	if tester.HasText("索引覆盖") {
		t.Fatal("analytics overview should no longer show index coverage")
	}
}

func TestCalmRulesEmptyDataAndNoMatchesAreDistinct(t *testing.T) {
	for _, filters := range []struct{ query, enabled string }{{"", "all"}, {"absent", "disabled"}} {
		app := sanitizedSettingsApp()
		app.rules, app.ruleQuery, app.ruleEnabled = nil, filters.query, filters.enabled
		tester := ui.NewTester(app.renderSettings, 980, 850)
		if !tester.HasText("暂无规则") || tester.HasText("没有匹配的规则") || tester.HasText("清除筛选") {
			t.Fatal("empty rule store was incorrectly presented as a filter mismatch")
		}
		for _, label := range []string{"＋ 新增自定义规则", "恢复默认"} {
			assertNativeControlWithinWindow(t, tester, label, 980, 850)
		}
		if err := tester.Click("＋ 新增自定义规则"); err != nil {
			t.Fatal(err)
		}
		if app.ruleEditor == nil || !app.ruleEditor.Creating {
			t.Fatal("empty rule list has no working creation path")
		}
	}
	app := sanitizedSettingsApp()
	app.ruleQuery = "unmatched-demo"
	tester := ui.NewTester(app.renderSettings, 980, 850)
	if !tester.HasText("没有匹配的规则") || tester.HasText("暂无规则") {
		t.Fatal("filtered rules should show a filter mismatch, not missing data")
	}
	if err := tester.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if app.ruleQuery != "" || app.ruleEnabled != "all" || !tester.HasText("测试配置访问") {
		t.Fatal("clear filters failed to restore existing rules")
	}
}

func TestCalmEmptyAnalyticsActionsAreCompact(t *testing.T) {
	app := &App{analytics: &store.AnalyticsDashboard{}, analyticsDays: 7}
	tester := ui.NewTester(app.renderAnalytics, 980, 700)
	title, _ := tester.Find("当前范围内暂无会话")
	for _, label := range []string{"查看全部项目和时间", "前往索引维护 →"} {
		assertNativeControlWithinWindow(t, tester, label, 980, 700)
		action, _ := tester.Find(label)
		if action.Y-title.Y > 80 {
			t.Fatalf("empty action separated from title by decoration: title=%+v action=%+v", title, action)
		}
	}
	if tester.HasText("验证闭环率") {
		t.Fatal("empty dashboard invents KPI data")
	}
}

func calmInspectorApp() *App {
	event := bindings.Event{
		ID: "demo-event", TurnID: "demo-turn", Type: "tool", Line: 4, Sequence: 4, Time: "2026-11-28T10:42:00Z", RawLine: `{"demo":"source"}`,
		ResultRawLine: `{"exit_code":1}`, RawLineTruncated: true,
		Tool: &bindings.Tool{Name: "exec", Input: `{"cmd":"go test ./demo"}`, Output: "synthetic failure", State: "failed", StateEvidence: "观察到的状态：观察到 exit_code=1", ResultLine: 5, Paths: []bindings.PathTouch{{Path: "synthetic/demo.go", Direction: "read"}}},
	}
	return &App{selectedID: event.ID, events: []bindings.Event{event}, session: &bindings.SessionView{
		Summary:  bindings.SessionSummary{ID: "demo", Agent: "demo-agent", Path: "/tmp/demo.jsonl"},
		Turns:    []bindings.Turn{{ID: "demo-turn", FirstEventID: event.ID, Tools: 1}},
		Digest:   bindings.SessionDigest{TotalTools: 1, VerifyRuns: 1, FilesRead: 1, Phases: bindings.PhaseCounts{Verify: 1}},
		Risk:     guardrails.Evaluation{RiskLevel: "p1", RiskScore: 24, FindingCount: 1, Findings: []guardrails.Finding{{ID: "demo-rule", Severity: "p1", Title: "核查失败证据", WhyItMatters: "虚构失败原因，需回查输出。", EvidenceIDs: []string{event.ID}}}},
		Warnings: []string{"未知记录格式（合成）"}, Coverage: bindings.Coverage{Records: 5, Unknown: 1},
	}}
}

func TestCalmInspectorEvidenceAndQuietRisk(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			for _, reduced := range []bool{false, true} {
				t.Run(fmt.Sprintf("%d/%s/reduced=%v", width, theme, reduced), func(t *testing.T) {
					app := calmInspectorApp()
					app.theme, app.message = theme, "重复的全局消息（合成）"
					event := app.events[0]
					tester := ui.NewTesterWith(func(c *ui.Context) {
						app.applyWorkbenchTheme(c)
						ui.Row(c).Fill().Children(func() {
							ui.Spacer(c)
							ui.Column(c).Width(320).FillHeight().Children(func() { app.renderInspector(c) })
						})
					}, width, 850, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduced}})
					tester.Advance(500 * time.Millisecond)
					for _, label := range []string{"证据检查器", "总览", "消息详情", "提示", "检查器阅读区", "会话总览", "验证通过率", "Token 总量"} {
						assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
					}
					if app.inspectorTab != inspectorOverview || inspectorOverview != 0 {
						t.Fatal("initial inspector did not show the first overview tab")
					}
					for _, hidden := range []string{"复制命令", "复制输出", "来源原始证据", event.Tool.Output, event.RawLine, event.ResultRawLine, "观察到 exit_code=1"} {
						if tester.HasText(hidden) {
							t.Errorf("session overview repeated selected-message evidence: %q", hidden)
						}
					}
					if tester.HasText("按命令与工具名分类，不代表执行结果") || tester.HasText("定位任务 T1") {
						t.Fatal("overview process details were not on-demand")
					}
					compatSelectionClick(t, tester, "执行分布")
					compatSelectionReveal(t, tester, "1 次")
					compatSelectionReveal(t, tester, "按命令与工具名分类，不代表执行结果")
					compatSelectionClick(t, tester, "任务记录")
					compatSelectionReveal(t, tester, "定位任务 T1")
					if err := tester.Click("消息详情"); err != nil {
						t.Fatal(err)
					}
					compatSelectionAssertMessageTab(t, app, tester)
					for _, text := range []string{"失败", "观察到 exit_code=1", event.Tool.Output, "部分内容过长，已截断展示；复制保留已载入原文，源日志保持不变。"} {
						compatSelectionReveal(t, tester, text)
					}
					if tester.HasText("定位到任务") || tester.HasText("虚构失败原因，需回查输出。") || tester.HasText("聚焦路径 synthetic/demo.go") {
						t.Fatal("message tab stacked association details ahead of disclosure")
					}
					compatSelectionClick(t, tester, "关联与诊断")
					for _, text := range []string{"同一任务 · T1 · 1 次工具调用", "调用 #L4 → 配对结果 #L5 · 原文见来源", "虚构失败原因，需回查输出。"} {
						compatSelectionReveal(t, tester, text)
					}
					if tester.HasText("观察到的状态：") || tester.HasText(app.message) || tester.HasText("只读") {
						t.Fatal("inspector repeats a presentation prefix or global feedback")
					}
					compatSelectionClick(t, tester, "复制命令")
					if tester.Clipboard() != event.Tool.Input {
						t.Fatal("command copy replaced the original DTO with the normalized display")
					}
					compatSelectionClick(t, tester, "复制输出")
					if tester.Clipboard() != event.Tool.Output {
						t.Fatal("output copy lost the original tool evidence")
					}
					compatSelectionClick(t, tester, "聚焦路径 synthetic/demo.go")
					if app.focusedPath != "synthetic/demo.go" || app.timelineFilter != "all" {
						t.Fatal("path control no longer focuses original path without narrowing scope")
					}
					if tester.HasText(event.RawLine) || tester.HasText(event.ResultRawLine) {
						t.Fatal("immediate message details bypassed the separate source disclosure")
					}
					compatSelectionClick(t, tester, "来源原始证据")
					for _, text := range []string{event.Time, app.session.Summary.Path, event.RawLine, event.ResultRawLine} {
						compatSelectionReveal(t, tester, text)
					}
					for _, source := range []struct{ label, original string }{
						{"复制源日志路径", app.session.Summary.Path},
						{"复制来源日志 · 第 4 行", event.RawLine},
						{"复制结果日志 · 第 5 行", event.ResultRawLine},
					} {
						compatSelectionClick(t, tester, source.label)
						if tester.Clipboard() != source.original {
							t.Fatalf("%s changed original source evidence", source.label)
						}
					}
					calmSnapshot(t, tester, fmt.Sprintf("inspector-%s-%d-reduced-%v", theme, width, reduced))
					compatSelectionClick(t, tester, "来源原始证据")
					if tester.HasText(event.RawLine) || tester.HasText(event.ResultRawLine) {
						t.Fatal("source collapse failed to hide raw evidence")
					}
					compatSelectionClick(t, tester, "定位到任务")
					if app.selectedID != event.ID || app.detail == nil || app.detail.TurnID != event.TurnID || !app.timelinePaused {
						t.Fatal("turn relation no longer selects its original loaded event")
					}
					app.session.Risk = guardrails.Evaluation{}
					if err := tester.Click("提示"); err != nil {
						t.Fatal(err)
					}
					compatSelectionReveal(t, tester, "未命中风险规则")
					compatSelectionReveal(t, tester, "未知记录格式（合成）")
					if app.inspectorTab != inspectorRisk || tester.HasText("规则命中 · 0") {
						t.Fatal("quiet risk state lost its tab or added redundant empty groups")
					}
					r := compatSelectionReveal(t, tester, "未命中风险规则")
					tester.Move(r.X+r.W/2, r.Y+r.H/2)
					tester.Frame()
					tester.Advance(time.Second)
					if !tester.HasText("未命中不代表安全") || !tester.HasText("规则匹配不是行为拦截") {
						t.Fatal("quiet risk tooltip no longer explains its limits")
					}
					tester.Move(0, 0)
					tester.Advance(5 * time.Second)
					if tester.FramePending() {
						t.Fatal("inspector disclosure or risk interaction leaves decorative frames running")
					}
				})
			}
		}
	}
	for _, input := range []string{"exit_code=1", "观察到 exit_code=1", "未知：未见退出码", "观察到的状态：观察到的状态：观察到 exit_code=1"} {
		got := inspectorStateEvidence(input)
		if strings.Contains(got, "观察到的状态：") || got == "" {
			t.Fatalf("stacked evidence prefix: %q", got)
		}
	}
}

func TestCalmDialogLayoutsAndSingleReportDisclosure(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			for _, redacted := range []bool{true, false} {
				app := &App{theme: theme, report: reportPreviewState{Open: true, Scope: "project", Project: "/tmp/demo", Redact: redacted, Report: &audit.Report{Redacted: redacted, Markdown: "# 合成报告\n\n估算费用 $0.12", GeneratedAt: "2026-11-28T12:00:00Z"}}}
				tester := ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.reportPreview(c) }, width, 850)
				tester.Advance(500 * time.Millisecond)
				for _, label := range []string{"项目审查报告", "脱敏后分享", "← 返回", "复制报告", "导出到文件", "导出分享包"} {
					assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
				}
				if strings.Count(strings.Join(tester.Texts(), "\n"), "提示词、命令、输出、路径和敏感文件名") != 1 || !tester.HasText("成本为估算") {
					t.Fatal("report repeats or loses redaction and estimate disclosure")
				}
				if !redacted && !tester.HasText("脱敏已关闭，报告包含原文") {
					t.Fatal("unredacted report does not expose sharing risk")
				}
				if redacted {
					calmSnapshot(t, tester, fmt.Sprintf("report-%s-%d", theme, width))
				}
				tester.Key(0, ui.KeyEscape)
				if app.report.Open {
					t.Fatal("report no longer dismisses with Escape")
				}
			}
			app := sanitizedSettingsApp()
			app.theme = theme
			app.newCustomRule()
			tester := ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderSettings(c) }, width, 850)
			tester.Advance(500 * time.Millisecond)
			for _, label := range []string{"新增自定义规则", "编辑规则名称", "正则表达式", "取消", "保存规则"} {
				assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
			}
			calmSnapshot(t, tester, fmt.Sprintf("rule-editor-%s-%d", theme, width))
			if err := tester.Click("保存规则"); err != nil {
				t.Fatal(err)
			}
			if app.ruleError != "请填写规则名称。" || app.ruleBusy {
				t.Fatal("compact editor lost local input validation")
			}
			app = &App{theme: theme, commandOpen: true}
			tester = ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.commandPalette(c) }, width, 850)
			tester.Advance(500 * time.Millisecond)
			for _, label := range []string{"命令面板", "搜索命令", "Esc 关闭", "专注模式"} {
				assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
			}
			calmAssertNoDecorativeCopy(t, tester)
			calmSnapshot(t, tester, fmt.Sprintf("commands-%s-%d", theme, width))
		}
	}
}

func TestCalmCommandsUseSharedPaneAndFocusActions(t *testing.T) {
	app := &App{showSessions: true, showInspector: false}
	items := app.commandItems(viewMonitor, "", nil, nil)
	matches := commandMatches(items, "专注模式")
	if len(matches) != 1 {
		t.Fatal("focus mode command missing")
	}
	matches[0].run()
	if !app.focusMode || app.showSessions || app.showInspector {
		t.Fatal("command did not use shared focus mode")
	}
	commandMatches(items, "切换检查器")[0].run()
	if app.focusMode || app.showSessions || !app.showInspector {
		t.Fatal("manual pane command failed to cancel focus and change only that pane")
	}
	for _, group := range []string{"快捷操作", "外观与应用"} {
		if len(commandMatches(items, group)) == 0 {
			t.Fatalf("command category is not searchable: %s", group)
		}
	}
	if len(commandMatches(items, "搜索事件")) != 0 {
		t.Fatal("event search should not offer a nonexistent input without a session")
	}
	app.session = &bindings.SessionView{}
	items = app.commandItems(viewMonitor, "", nil, app.session)
	search := commandMatches(items, "搜索事件")
	if len(search) != 1 {
		t.Fatal("loaded session is missing its search command")
	}
	search[0].run()
	if !app.focusTimelineSearch || app.view != viewMonitor {
		t.Fatal("event command did not pass focus to the monitor search field")
	}
}

func TestCalmInspectorHighContrastImmediateMessageAndSource(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		app := screenshotApp()
		app.theme, app.inspectorTab = theme, inspectorOverview
		tester := ui.NewTesterWith(app.viewContent, 980, 800, ui.TesterOptions{Preferences: ui.Preferences{HighContrast: true, ReduceMotion: true, ReduceTransparency: true}})
		tester.Advance(time.Second)
		if err := tester.Click("查看事件 demo-test"); err != nil {
			t.Fatal(err)
		}
		compatSelectionAssertMessageTab(t, app, tester)
		event := app.events[3]
		compatSelectionReveal(t, tester, event.Tool.StateEvidence)
		if !tester.HasText("成功") {
			t.Fatal("contrast preferences lost the explicit successful outcome")
		}
		compatSelectionReveal(t, tester, event.Tool.Output)
		compatSelectionClick(t, tester, "复制输出")
		if tester.Clipboard() != event.Tool.Output {
			t.Fatal("contrast preferences changed observed result or original output copy")
		}
		if tester.HasText(event.RawLine) || tester.HasText(event.ResultRawLine) {
			t.Fatal("contrast preferences bypassed source disclosure")
		}
		compatSelectionClick(t, tester, "来源原始证据")
		compatSelectionClick(t, tester, "复制结果日志 · 第 31 行")
		if tester.Clipboard() != event.ResultRawLine {
			t.Fatal("contrast preferences lost original paired source")
		}
		tester.Move(0, 0)
		tester.Advance(5 * time.Second)
		if tester.FramePending() {
			t.Fatal("reduced-motion contrast reading retained decorative animation")
		}
	}
}
