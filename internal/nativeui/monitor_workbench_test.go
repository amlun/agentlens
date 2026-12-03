package nativeui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

// Everything here is synthetic. No discovery, real logs, clipboard or backend
// work is needed to test native rendering and in-memory navigation controls.
func monitorFixture() *App {
	app := &App{
		listFilter: "all", timelineFilter: "all", showSessions: true, showInspector: true,
		leftWidth: 272, centerWidth: 620,
		collapsedProjects: map[string]bool{}, revealedProjects: map[string]bool{}, expandedClusters: map[string]bool{},
	}
	app.sessions = []bindings.SessionSummary{{ID: "demo-session", Path: "/sanitized/session.jsonl", CWD: "/sanitized/demo", Objective: "Review a sanitized example", Activity: "ended", UpdatedAt: "2026-11-28T11:00:00Z", RiskLevel: "p1"}}
	app.selected = app.sessions[0].Path
	app.events = []bindings.Event{
		{ID: "request", TurnID: "turn-1", Type: "user", Text: "Review a sanitized example", Line: 1, Sequence: 1},
		{ID: "read-a", TurnID: "turn-1", Type: "tool", Line: 2, Sequence: 2, Tool: &bindings.Tool{Name: "read", Input: "src/example.go", State: "succeeded", Category: "explore", Paths: []bindings.PathTouch{{Path: "src/example.go", Direction: "read"}}}},
		{ID: "read-b", TurnID: "turn-1", Type: "tool", Line: 3, Sequence: 3, Tool: &bindings.Tool{Name: "read", Input: "src/other.go", State: "succeeded", Category: "explore", Paths: []bindings.PathTouch{{Path: "src/other.go", Direction: "read"}}}},
		{ID: "test-run", TurnID: "turn-1", Type: "tool", Line: 4, Sequence: 4, Record: "commandExecution", RawLine: `{"type":"tool_call","input":"go test ./example"}`, ResultRawLine: `{"exit_code":1}`, EvidenceRawLines: []bindings.RawEvidenceLine{{Line: 6, RawLine: `{"note":"sanitized evidence"}`}}, Tool: &bindings.Tool{Name: "exec", Input: `{"cmd":"/bin/zsh -lc 'go test ./example'"}`, Output: "sanitized test failure", State: "failed", StateEvidence: "exit_code=1", Category: "verify", CallID: "sanitized-call", ResultLine: 5, Paths: []bindings.PathTouch{{Path: "src/example.go", Direction: "read"}}}},
		{ID: "reply", TurnID: "turn-2", Type: "assistant", Text: "Sanitized review complete", Line: 7, Sequence: 7},
	}
	app.session = &bindings.SessionView{
		Summary:  app.sessions[0],
		Turns:    []bindings.Turn{{ID: "turn-1", Objective: "Review a sanitized example", Tools: 3, Failed: 1, Paths: 2, Status: "ended", Phases: bindings.PhaseCounts{Explore: 2, Verify: 1}}, {ID: "turn-2", Objective: "Summarize evidence", Status: "ended"}},
		Digest:   bindings.SessionDigest{Objective: "Review a sanitized example", TotalTools: 3, FilesRead: 2, VerifyRuns: 1, UnresolvedFailures: 1, Phases: bindings.PhaseCounts{Explore: 2, Verify: 1}, Files: []bindings.FileImpact{{Path: "src/example.go", Reads: 2}, {Path: "src/other.go", Reads: 1}}},
		Risk:     guardrails.Evaluation{RiskLevel: "p1", RiskScore: 24, FindingCount: 1, Findings: []guardrails.Finding{{ID: "synthetic-risk", Severity: "p1", Title: "Review verification evidence", WhyItMatters: "Sanitized rule explanation", EvidenceIDs: []string{"test-run"}}}},
		Coverage: bindings.Coverage{Records: 7, Ignored: 1},
	}
	return app
}

func monitorAssertRect(t *testing.T, tester *ui.Tester, label string, windowWidth float32) ui.Rect {
	t.Helper()
	r, ok := tester.Find(label)
	if !ok {
		t.Fatalf("missing native element %q; texts=%q", label, tester.Texts())
	}
	if r.X < -0.5 || r.W <= 0 || r.X+r.W > windowWidth+.5 {
		t.Fatalf("%q overflows width %.0f: %+v", label, windowWidth, r)
	}
	return r
}

// These helpers operate on the rendered viewport and send real pointer/scroll
// input. Find/HasText alone also report clipped labels, so they cannot establish
// that an inspector control can actually be read or clicked.
func monitorWorkbenchCompactReach(t *testing.T, tester *ui.Tester, viewport, label string) ui.Rect {
	t.Helper()
	for attempt := 0; attempt < 60; attempt++ {
		area, ok := tester.Find(viewport)
		if !ok || area.W <= 0 || area.H <= 0 {
			t.Fatalf("missing reading viewport %q: %+v", viewport, area)
		}
		target, found := tester.Find(label)
		// A selected message can contain the same text as its list preview or
		// sidebar title. Only a candidate in the requested pane establishes that
		// the original body is actually readable there.
		for _, candidate := range tester.AccessAll() {
			r := candidate.Bounds
			if candidate.Name == label && r.W > 0 && r.H > 0 && r.X >= area.X-.5 && r.X+r.W <= area.X+area.W+.5 && r.Y >= area.Y-.5 && r.Y+r.H <= area.Y+area.H+.5 {
				return r
			}
		}
		if found && target.W > 0 && target.H > 0 && target.X >= area.X-.5 && target.X+target.W <= area.X+area.W+.5 && target.Y >= area.Y-.5 && target.Y+target.H <= area.Y+area.H+.5 {
			return target
		}
		dy := float32(140)
		if found && target.Y < area.Y+8 {
			dy = -140
		}
		tester.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, dy)
		tester.Advance(50 * time.Millisecond)
	}
	t.Fatalf("cannot read %q in %q; texts=%q", label, viewport, tester.Texts())
	return ui.Rect{}
}

func monitorWorkbenchCompactClick(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
}

func monitorWorkbenchCompactInspectorClick(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", label)
	monitorWorkbenchCompactClick(t, tester, label)
}

// This scoped assertion distinguishes a previous inspector body from the same
// still-valid message preview in the timeline and session sidebar.
func monitorReadingWorkbenchV2InspectorContains(tester *ui.Tester, text string) bool {
	area, ok := tester.Find("检查器阅读区")
	if !ok {
		return false
	}
	for _, candidate := range tester.AccessAll() {
		r := candidate.Bounds
		if strings.Contains(candidate.Name, text) && r.X >= area.X-.5 && r.X < area.X+area.W {
			return true
		}
	}
	return false
}

func TestMonitorLayoutFitsBothWindowWidths(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, prefs := range [][2]float32{{272, 620}, {275, 760}, {2000, 2000}, {50, 50}} {
			t.Run(fmt.Sprintf("%d/%g/%g", width, prefs[0], prefs[1]), func(t *testing.T) {
				app := monitorFixture()
				app.leftWidth, app.centerWidth = prefs[0], prefs[1]
				tester := ui.NewTester(app.renderMonitor, width, 800)
				left := monitorAssertRect(t, tester, "会话导航", float32(width))
				center := monitorAssertRect(t, tester, "会话时间线", float32(width))
				right := monitorAssertRect(t, tester, "证据检查器", float32(width))
				if left.W < 199 || center.W < 339 || right.W < 279 {
					t.Fatalf("minimum pane widths lost: left=%+v center=%+v right=%+v", left, center, right)
				}
				if left.X+left.W > center.X+.5 || center.X+center.W > right.X+.5 {
					t.Fatalf("panes overlap: %+v %+v %+v", left, center, right)
				}
				for _, label := range []string{"全部 5", "对话 2", "命令 3", "文件 3", "异常 1", "总览", "消息详情", "提示", "审查报告"} {
					r := monitorAssertRect(t, tester, label, float32(width))
					pane := center
					if label == "总览" || label == "消息详情" || label == "提示" {
						pane = right
					}
					if r.X < pane.X-.5 || r.X+r.W > pane.X+pane.W+.5 {
						t.Fatalf("control %q extends outside its pane: control=%+v pane=%+v", label, r, pane)
					}
				}
			})
		}
	}
}

func TestMonitorResizePreservesPreferencesAndHiddenPanes(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.renderMonitor, 1440, 800)
	tester.SetSize(980, 800)
	monitorAssertRect(t, tester, "证据检查器", 980)
	if app.leftWidth != 272 || app.centerWidth != 620 {
		t.Fatal("window resizing erased preferred splitter sizes")
	}
	tester.SetSize(1440, 800)
	center := monitorAssertRect(t, tester, "会话时间线", 1440)
	if center.W < 619 {
		t.Fatalf("center did not restore preferred width: %+v", center)
	}
	for _, flags := range [][2]bool{{false, true}, {true, false}, {false, false}, {true, true}} {
		app.showSessions, app.showInspector = flags[0], flags[1]
		tester.Frame()
		monitorAssertRect(t, tester, "会话时间线", 1440)
		if flags[0] {
			monitorAssertRect(t, tester, "会话导航", 1440)
		}
		if flags[1] {
			monitorAssertRect(t, tester, "证据检查器", 1440)
		}
	}
}

func TestMonitorTurnCollapseFilteringAndExploreExpansion(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.renderMonitor, 980, 800)
	monitorWorkbenchCompactClick(t, tester, "任务 1，展开或折叠")
	for _, event := range app.events[:4] {
		if _, ok := tester.Find("查看事件 " + event.ID); ok {
			t.Fatalf("collapsed turn left event %q rendered", event.ID)
		}
	}
	monitorWorkbenchCompactClick(t, tester, "异常 1")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	if app.timelineFilter != "issue" || !tester.HasText(monitorListEventHeadline(app.events[3])) || !tester.HasText("结果标记 test-run 失败") {
		t.Fatal("filter did not auto-expand its matching collapsed turn")
	}
	if _, ok := tester.Find("查看事件 reply"); ok {
		t.Fatal("issue filter retained unrelated dialogue")
	}
	monitorWorkbenchCompactClick(t, tester, "清除所有筛选")
	if app.timelineFilter != "all" {
		t.Fatal("clear did not restore all filter")
	}
	monitorWorkbenchCompactClick(t, tester, "任务 1，展开或折叠")
	monitorWorkbenchCompactClick(t, tester, "聚合探索")
	if !tester.HasText("2 次连续只读探索") {
		t.Fatal("continuous read-only exploration did not cluster")
	}
	monitorWorkbenchCompactClick(t, tester, "展开或收起只读探索")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 read-b")
	if !tester.HasText(monitorListEventHeadline(app.events[2])) {
		t.Fatal("expanding exploration lost its original event")
	}
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 read-b")
	tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "src/other.go")
	if app.selectedID != "read-b" || app.detail == nil || app.detail.Tool.Input != "src/other.go" || app.inspectorTab != 1 || !tester.HasText("消息详情内容") || tester.HasText("会话总览") || tester.HasText("查看消息详情") {
		t.Fatalf("expanded exploration no longer immediately presents the original DTO in the second tab: selected=%q tab=%d detail=%+v row=%+v texts=%q", app.selectedID, app.inspectorTab, app.detail, row, tester.Texts())
	}
}

func TestMonitorInspectorRawEvidenceAndPathFocus(t *testing.T) {
	if inspectorOverview != 0 || inspectorMessage != 1 || inspectorEvent != inspectorMessage || inspectorRisk != 2 {
		t.Fatal("inspector contract must be overview=0, message/event=1, risk=2")
	}
	app := monitorFixture()
	original := monitorFixture().events
	tester := ui.NewTester(app.renderMonitor, 980, 900)
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "会话总览")
	if app.inspectorTab != 0 || !tester.HasText("验证通过率") || !tester.HasText("工具 3") || tester.HasText("消息详情内容") {
		t.Fatal("default first tab must show full-session overview, not selected-message details")
	}
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	tester.ClickAt(row.X+row.W-12, row.Y+row.H/2) // Loaded DTO, no backend read.
	tester.Advance(time.Second)
	if app.selectedID != "test-run" || app.detail == nil || !reflect.DeepEqual(*app.detail, original[3]) || !app.timelinePaused || app.inspectorTab != 1 {
		t.Fatal("message pointer did not select the loaded evidence and immediately switch to the second tab")
	}
	for _, label := range []string{"消息详情内容", "go test ./example", "输出", "sanitized test failure", "exit_code=1", "复制命令", "复制输出"} {
		monitorWorkbenchCompactReach(t, tester, "检查器阅读区", label)
	}
	for _, hidden := range []string{"会话总览", "验证通过率", "Token 总量", "查看消息详情", "收起消息详情", "同一任务 · T1", original[3].RawLine, original[3].ResultRawLine} {
		if tester.HasText(hidden) {
			t.Errorf("immediate message details repeated overview, kept removed controls or prematurely disclosed auxiliary evidence %q", hidden)
		}
	}
	monitorWorkbenchCompactClick(t, tester, "总览")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "会话总览")
	if app.inspectorTab != 0 || app.selectedID != "test-run" || !tester.HasText("工具 3") || tester.HasText("sanitized test failure") || tester.HasText("复制输出") || tester.HasText("消息详情内容") {
		t.Fatal("overview tab must retain selection without repeating its body or copy controls")
	}
	monitorWorkbenchCompactClick(t, tester, "消息详情")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "sanitized test failure")
	if app.inspectorTab != 1 || !tester.HasText("复制输出") || tester.HasText("会话总览") || tester.HasText(original[3].ResultRawLine) {
		t.Fatal("message tab round trip lost immediate body/copy or disclosed source")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "关联与诊断")
	for _, label := range []string{"同一任务 · T1 · 3 次工具调用", "调用 #L4 → 配对结果 #L5 · 原文见来源", "go test ./example", "输出", "sanitized test failure", "exit_code=1"} {
		monitorWorkbenchCompactReach(t, tester, "检查器阅读区", label)
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "复制命令")
	if tester.Clipboard() != original[3].Tool.Input {
		t.Fatal("normalized command copy replaced the original DTO")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "复制输出")
	if tester.Clipboard() != original[3].Tool.Output {
		t.Fatal("output copy changed the original evidence")
	}
	if tester.HasText(original[3].RawLine) || tester.HasText(original[3].ResultRawLine) {
		t.Fatal("opening message details also disclosed raw source")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	for _, evidence := range []struct{ title, value string }{
		{"源日志路径", app.selected},
		{"来源日志 · 第 4 行", original[3].RawLine},
		{"结果日志 · 第 5 行", original[3].ResultRawLine},
		{"关联证据 · 第 6 行", original[3].EvidenceRawLines[0].RawLine},
	} {
		monitorWorkbenchCompactReach(t, tester, "检查器阅读区", evidence.title)
		monitorWorkbenchCompactReach(t, tester, "检查器阅读区", evidence.value)
		monitorWorkbenchCompactInspectorClick(t, tester, "复制"+evidence.title)
		if tester.Clipboard() != evidence.value {
			t.Fatalf("source copy %q changed original DTO: %q", evidence.title, tester.Clipboard())
		}
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "聚焦路径 src/example.go")
	if app.focusedPath != "src/example.go" || app.timelineFilter != "all" {
		t.Fatalf("path focus did not preserve all-event scope: path=%q filter=%q", app.focusedPath, app.timelineFilter)
	}
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	if _, ok := tester.Find("查看事件 read-b"); ok {
		t.Fatal("path focus retained an unrelated file event")
	}
	monitorWorkbenchCompactClick(t, tester, "清除")
	if app.focusedPath != "" {
		t.Fatal("clear path focus did not work")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "定位到任务")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 request")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[0].Text)
	if app.selectedID != "request" || app.inspectorTab != inspectorMessage || !tester.HasText("正文") || !tester.HasText("复制正文") || tester.HasText("sanitized test failure") || tester.HasText(original[3].ResultRawLine) || tester.HasText("同一任务 · T1") || tester.HasText("会话总览") {
		t.Fatal("turn link did not immediately present the first related body and reset source/associations")
	}
	monitorWorkbenchCompactClick(t, tester, "提示")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "Sanitized rule explanation")
	if app.inspectorTab != 2 || !tester.HasText("Sanitized rule explanation") || !monitorReadingHasTooltip(tester, "P1 · 关注", "规则匹配不是行为拦截") {
		t.Fatal("risk inspector lost explanation or evidence distinction")
	}
	monitorWorkbenchCompactClick(t, tester, "总览")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "文件影响")
	if app.inspectorTab != 0 || !tester.HasText("未恢复失败 1 · 已恢复失败 0") || tester.HasText("读 2 · 写 0 · 删 0") || tester.HasText("T1 · 已结束 · 3 工具") {
		t.Fatal("overview lost process summaries or eagerly disclosed file/turn details")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "执行分布")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "按命令与工具名分类，不代表执行结果")
	monitorWorkbenchCompactInspectorClick(t, tester, "文件影响")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "读 2 · 写 0 · 删 0")
	monitorWorkbenchCompactInspectorClick(t, tester, "任务记录")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "T1 · 已结束 · 3 工具")
	if !tester.HasText("src/other.go") || !tester.HasText("本任务失败记录 1 · 恢复状态见会话诊断") {
		t.Fatal("on-demand overview process details lost original file/turn evidence")
	}
	if !reflect.DeepEqual(original, app.events) {
		t.Fatal("selection, disclosure, copies or navigation changed original events")
	}
}

func TestMonitorCommandNormalizationDoesNotAlterEvidence(t *testing.T) {
	input := `{"cmd":"/bin/zsh -lc 'go test ./example'"}`
	if got := monitorCommand(input); got != "go test ./example" {
		t.Fatalf("normalized command=%q", got)
	}
	app := monitorFixture()
	original := app.events[3].Tool.Input
	_ = ui.NewTester(app.renderMonitor, 980, 800)
	if app.events[3].Tool.Input != original || !strings.Contains(app.events[3].RawLine, "tool_call") {
		t.Fatal("presentation changed raw evidence")
	}
}

func TestMonitorSplitterKeyboardKeepsNativeInteraction(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.renderMonitor, 1440, 800)
	left, _ := tester.Find("会话导航")
	tester.ClickAt(left.X+left.W+0.5, 70)
	tester.Key(0, ui.KeyRight)
	if app.leftWidth <= 272 {
		t.Fatalf("native left splitter did not persist keyboard resize: %g", app.leftWidth)
	}
	center, _ := tester.Find("会话时间线")
	tester.ClickAt(center.X+center.W+0.5, 70)
	tester.Key(0, ui.KeyLeft)
	if app.centerWidth >= 620 {
		t.Fatalf("native center splitter did not persist keyboard resize: %g", app.centerWidth)
	}
	tester.SetSize(980, 800)
	monitorAssertRect(t, tester, "证据检查器", 980)
	for i := 0; i < 90; i++ {
		tester.Key(0, ui.KeyRight)
	}
	center = monitorAssertRect(t, tester, "会话时间线", 980)
	right := monitorAssertRect(t, tester, "证据检查器", 980)
	if center.W < 339 || right.W < 279 {
		t.Fatalf("repeated splitter keys defeated pane minima: center=%+v right=%+v", center, right)
	}
}

func TestMonitorDigestPhaseFiltersAndDuplicateTurnGrouping(t *testing.T) {
	app := monitorFixture()
	app.session.Usage = bindings.Usage{Input: 100, CachedInput: 40}
	// Late evidence can reference an earlier turn. The native view must not
	// build sibling sections with duplicate keys or lose that evidence.
	app.events = append(app.events, bindings.Event{ID: "late-evidence", TurnID: "turn-1", Type: "system", Text: "Synthetic late evidence", Sequence: 8, Line: 8})
	tester := ui.NewTester(app.renderMonitor, 980, 800)
	if !tester.HasText("Synthetic late evidence") {
		t.Fatal("late turn evidence disappeared")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "用量与口径")
	if !tester.HasText("缓存 / 输入 40%") || !tester.HasText("缓存输入 40 · 已含在输入中，不重复计入 Token") {
		t.Fatal("overview usage did not expand with original cache evidence")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "执行分布")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", fmt.Sprintf("验证 %d", app.session.Digest.Phases.Verify))
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "1 次")
	if !tester.HasText("按命令与工具名分类，不代表执行结果") {
		t.Fatal("overview lost phase evidence or conflated classification with result")
	}
	monitorWorkbenchCompactClick(t, tester, "命令 3")
	if app.timelineFilter != "command" {
		t.Fatalf("verify phase filter = %q", app.timelineFilter)
	}
}

func TestMonitorToolSuccessDoesNotClaimVerificationPassed(t *testing.T) {
	app := monitorFixture()
	app.selectedID = "test-run"
	event := app.events[3]
	event.Tool = &bindings.Tool{Name: "exec", State: "succeeded", Input: "go test ./example", Outcome: &bindings.ToolOutcome{State: "succeeded", Execution: &bindings.ToolOutcome{State: "unknown", Phase: "running"}}}
	app.events[3] = event
	app.detail = &event
	tester := ui.NewTester(app.renderMonitor, 980, 900)
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "结果标记 test-run 命令待结果")
	if tester.HasText("调用已完成，子命令结果待后续证据确认。") || tester.HasText("验证通过率 100%") {
		t.Fatal("overview disclosed selected execution text or claimed verification passed")
	}
	tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "调用已完成，子命令结果待后续证据确认。")
	if app.inspectorTab != 1 || !tester.HasText("子命令结果待后续证据确认") || !tester.HasText("未见输出证据") || tester.HasText("会话总览") || tester.HasText("验证通过率 100%") {
		t.Fatal("immediate successful-call details hid incomplete execution evidence or claimed verification passed")
	}
	if monitorToolStateLabel("succeeded") == "通过" {
		t.Fatal("generic tool success was presented as verification passed")
	}
}

func TestMonitorOpticalVariantsPreserveEvidenceAndBounds(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, dark := range []bool{false, true} {
			for _, preferences := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}} {
				t.Run(fmt.Sprintf("%d/dark=%t/reduced=%t/contrast=%t", width, dark, preferences.ReduceMotion, preferences.HighContrast), func(t *testing.T) {
					app := monitorFixture()
					app.events[3].Time = "2026-11-28T11:00:04Z"
					tester := ui.NewTesterWith(func(c *ui.Context) {
						app.applyWorkbenchTheme(c)
						app.renderMonitor(c)
					}, width, 900, ui.TesterOptions{Dark: dark, Preferences: preferences})
					for _, pane := range []string{"会话导航", "会话时间线", "证据检查器"} {
						monitorAssertRect(t, tester, pane, float32(width))
					}
					for _, event := range app.events {
						monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 "+event.ID)
						if !tester.HasText(monitorListEventHeadline(event)) {
							t.Fatalf("variant lost compact summary %q", event.ID)
						}
					}
					for _, event := range []bindings.Event{app.events[0], app.events[4]} {
						row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 "+event.ID)
						tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
						tester.Advance(time.Second)
						monitorWorkbenchCompactReach(t, tester, "检查器阅读区", eventTitle(event))
						monitorWorkbenchCompactReach(t, tester, "检查器阅读区", event.Text)
						monitorWorkbenchCompactInspectorClick(t, tester, "复制正文")
						if app.selectedID != event.ID || app.detail == nil || app.detail.Text != event.Text || app.inspectorTab != 1 || tester.Clipboard() != event.Text || tester.HasText("会话总览") || tester.HasText("查看消息详情") {
							t.Fatal("dialogue pointer lost immediate original body/copy or repeated overview")
						}
					}
					for _, text := range []string{"Review a sanitized example", "探索", "验证", "结果标记 read-a 成功", "结果标记 test-run 失败", "同任务关联", monitorListEventTime(app.events[3]), "消息详情内容"} {
						if !tester.HasText(text) {
							t.Errorf("variant lost evidence or classification %q", text)
						}
					}
					monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
					monitorWorkbenchCompactReach(t, tester, "时间线阅读区", monitorListEventTime(app.events[3]))
					if !monitorReadingHasTooltip(tester, "结果标记 test-run 失败", "结果见 #L5") {
						t.Fatal("compact result mark lost its result line hint")
					}
					row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
					tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
					tester.Advance(time.Second)
					for _, text := range []string{"exit_code=1", "sanitized test failure", "复制命令", "复制输出"} {
						monitorWorkbenchCompactReach(t, tester, "检查器阅读区", text)
					}
					if app.inspectorTab != 1 || tester.HasText("会话总览") {
						t.Fatal("variant did not immediately switch to message details")
					}
					for _, hidden := range []string{"规则提示 · P1", app.events[3].RawLine, app.events[3].ResultRawLine} {
						if tester.HasText(hidden) {
							t.Errorf("variant disclosed auxiliary evidence before its explicit expansion: %q", hidden)
						}
					}
					monitorWorkbenchCompactInspectorClick(t, tester, "关联与诊断")
					for _, text := range []string{"exit_code=1", "sanitized test failure", "规则提示 · P1"} {
						monitorWorkbenchCompactReach(t, tester, "检查器阅读区", text)
					}
					if !monitorReadingHasTooltip(tester, "规则提示 · P1", "仅提示核查，不暂停或拦截代理。") {
						t.Fatal("rule hint lost its non-intervention tooltip")
					}
					monitorWorkbenchCompactClick(t, tester, "提示")
					monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "P1 · 关注")
					if !monitorReadingHasTooltip(tester, "P1 · 关注", "未命中不代表安全；规则匹配不是行为拦截。") {
						t.Fatal("risk panel implied a safety assurance")
					}
					tester.Advance(time.Second)
					if tester.FramePending() {
						t.Fatal("settled monitor requested another frame")
					}
				})
			}
		}
	}
}

func TestMonitorOpticalInteractionMotionIsFinite(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.renderMonitor, 980, 900)
	tester.Advance(time.Second)
	if tester.FramePending() {
		t.Fatal("initial monitor did not settle")
	}
	for _, label := range []string{"用量与口径", "执行分布", "文件影响", "任务记录"} {
		monitorWorkbenchCompactInspectorClick(t, tester, label)
		monitorWorkbenchCompactInspectorClick(t, tester, label)
		if tester.FramePending() {
			t.Fatalf("overview disclosure %q kept repainting after its finite transition", label)
		}
	}
	for _, label := range []string{"任务 1，展开或折叠", "任务 1，展开或折叠", "消息详情", "提示", "总览"} {
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Advance(time.Second)
		if tester.FramePending() {
			t.Fatalf("interaction %q kept repainting after its finite transition", label)
		}
	}
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tester.Advance(time.Second)
	if app.inspectorTab != 1 || !tester.HasText("sanitized test failure") || tester.HasText("会话总览") || tester.FramePending() || tester.HasText(`{"exit_code":1}`) {
		t.Fatal("immediate message selection lost body, kept repainting or prematurely opened source")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", `{"exit_code":1}`)
	tester.Advance(time.Second)
	if tester.FramePending() || !tester.HasText(`{"exit_code":1}`) {
		t.Fatal("source reveal did not settle with original evidence intact")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	if tester.HasText(`{"exit_code":1}`) || tester.FramePending() {
		t.Fatal("source collapse lost its finite on-demand behavior")
	}
	monitorWorkbenchCompactClick(t, tester, "总览")
	if app.inspectorTab != 0 || tester.HasText("sanitized test failure") || !tester.HasText("会话总览") || tester.FramePending() {
		t.Fatal("overview tab did not return to the settled session summary")
	}
	monitorWorkbenchCompactClick(t, tester, "消息详情")
	if app.inspectorTab != 1 || !tester.HasText("sanitized test failure") || tester.HasText("会话总览") || tester.HasText(`{"exit_code":1}`) || tester.FramePending() {
		t.Fatal("message tab did not restore immediate body with source still on demand")
	}
}

func TestMonitorProjectCollapseAndSearchRevealKeepSelection(t *testing.T) {
	app := monitorFixture()
	group := groupSessions(app.sessions)[0]
	tester := ui.NewTester(app.renderSessionSidebar, 272, 800)
	if err := tester.Click(group.Label); err != nil {
		t.Fatal(err)
	}
	if !app.collapsedProjects[group.Key] || tester.HasText(shortSessionTitle(app.sessions[0])) {
		t.Fatal("project collapse did not hide its session card")
	}
	app.query = "sanitized"
	tester.Frame()
	if !tester.HasText(shortSessionTitle(app.sessions[0])) || app.selected != app.sessions[0].Path {
		t.Fatal("search failed to reveal a collapsed selected session")
	}
	tester.Advance(time.Second)
	if tester.FramePending() {
		t.Fatal("project reveal kept repainting")
	}
}

func TestMonitorOpticalEmptyStateDoesNotClaimExecution(t *testing.T) {
	app := monitorFixture()
	app.sessions, app.session, app.events, app.selected = nil, nil, nil, ""
	tester := ui.NewTester(app.renderMonitor, 980, 800)
	for _, text := range []string{"尚未发现会话", "打开一个会话", "选择会话查看总览", "本地"} {
		if !tester.HasText(text) {
			t.Errorf("empty workbench lost guidance %q", text)
		}
	}
	if !monitorReadingHasTooltip(tester, "本地", "来源：本机 Codex、Claude Code 和 Cursor 会话日志，只读接入。") {
		t.Fatal("empty workbench lost its read-only local source tooltip")
	}
	tester.Advance(time.Second)
	if tester.FramePending() {
		t.Fatal("empty illustration kept repainting")
	}
}

func TestMonitorInspectorLongEvidenceUsesSingleReadingScroll(t *testing.T) {
	app := monitorFixture()
	app.events[3].Tool.Output = strings.Repeat("Synthetic output line kept verbatim.\n", 90) + "SYNTHETIC_OUTPUT_TAIL"
	original := app.events[3].Tool.Output
	tester := ui.NewTester(app.renderMonitor, 980, 700)
	if app.inspectorTab != 0 || tester.HasText(original) || tester.HasText("SYNTHETIC_OUTPUT_TAIL") {
		t.Fatal("long output leaked into the default session overview or compact timeline")
	}
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
	tester.Advance(time.Second)
	if app.inspectorTab != 1 || !tester.HasText(original) || !tester.HasText("SYNTHETIC_OUTPUT_TAIL") || tester.HasText("会话总览") || tester.HasText("查看消息详情") || tester.HasText(app.events[3].ResultRawLine) {
		t.Fatal("real message click lost immediate complete output/tail or disclosed source")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "复制输出")
	if tester.Clipboard() != original {
		t.Fatal("long output copy changed original text or whitespace")
	}
	tester.Move(0, 0)
	tester.Advance(5 * time.Second) // Expire the native clipboard toast before wheel input.
	area, _ := tester.Find("检查器阅读区")
	// Measure while the output copy header is still visible. Find clips a header
	// already above the viewport to its edge, which cannot measure displacement.
	// Wheel over the body, not a header, gutter or scrollbar: a nested output
	// scroll would leave both surrounding detail/source positions unchanged.
	output, ok := tester.Find(original)
	if !ok || output.W <= 0 || output.H <= 0 {
		t.Fatal("long output is not readable at the actual scroll position")
	}
	beforeOutput, _ := tester.Find("复制输出")
	beforeSource, _ := tester.Find("来源原始证据")
	if beforeOutput.Y < area.Y+140 || beforeOutput.Y+beforeOutput.H > area.Y+area.H {
		t.Fatalf("copy header must remain measurable through the body wheel: copy=%+v viewport=%+v", beforeOutput, area)
	}
	tester.Scroll(output.X+output.W/2, output.Y+20, 0, 140)
	tester.Advance(time.Second)
	afterOutput, _ := tester.Find("复制输出")
	afterSource, _ := tester.Find("来源原始证据")
	outputDelta, sourceDelta := beforeOutput.Y-afterOutput.Y, beforeSource.Y-afterSource.Y
	if outputDelta < 100 || sourceDelta < 100 || outputDelta-sourceDelta > .5 || sourceDelta-outputDelta > .5 {
		t.Fatalf("output wheel did not move the single parent reading area: output=%g source=%g", outputDelta, sourceDelta)
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "关联与诊断")
	monitorWorkbenchCompactInspectorClick(t, tester, "聚焦路径 src/example.go")
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", `{"exit_code":1}`)
	monitorWorkbenchCompactInspectorClick(t, tester, "复制结果日志 · 第 5 行")
	if tester.Clipboard() != app.events[3].ResultRawLine || app.focusedPath != "src/example.go" {
		t.Fatal("long output blocked source/path controls or changed paired evidence")
	}
	monitorWorkbenchCompactClick(t, tester, "总览")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "会话总览")
	if app.inspectorTab != 0 || tester.HasText(original) || tester.HasText("来源原始证据") || tester.FramePending() {
		t.Fatal("overview tab did not restore the settled summary without selected evidence")
	}
	monitorWorkbenchCompactClick(t, tester, "消息详情")
	monitorWorkbenchCompactInspectorClick(t, tester, "复制输出")
	if app.inspectorTab != 1 || !tester.HasText(original) || tester.Clipboard() != original || tester.HasText(app.events[3].ResultRawLine) || tester.FramePending() {
		t.Fatal("message tab round trip lost full long-output copy or source's on-demand behavior")
	}
}

func TestMonitorInspectorFailureRetryAndRecoveryKeepOriginalEvidence(t *testing.T) {
	app := monitorFixture()
	app.session.Digest.Failures = []bindings.FailureDiagnostic{{EventID: "test-run", Line: 4, Evidence: "Synthetic failed verification", Resolved: true, ResolvedByEventID: "reply", ResolvedLine: 7}}
	original := monitorFixture().events
	tester := ui.NewTester(app.renderMonitor, 980, 760)
	row := monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	// The center also contains a genuine recovery link. The timestamp rail is
	// noninteractive and must reach the surrounding original-message button.
	tester.ClickAt(row.X+row.W-12, row.Y+row.H/2)
	tester.Advance(time.Second)
	if app.selectedID != "test-run" || app.detail == nil || !reflect.DeepEqual(*app.detail, original[3]) {
		t.Fatal("timestamp-rail pointer did not select the original failed message DTO")
	}
	app.eventDetailLoading = true
	tester.Frame()
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "正在读取完整证据…")
	if app.inspectorTab != 1 || !tester.HasText("消息详情内容") || !tester.HasText("sanitized test failure") || tester.HasText("会话总览") || tester.HasText(original[3].ResultRawLine) {
		t.Fatalf("loading removed immediate loaded body or disclosed raw source: selected=%q tab=%d detail=%+v texts=%q", app.selectedID, app.inspectorTab, app.detail, tester.Texts())
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "关联与诊断")
	app.finishEventDetails(app.selected, app.selectedID, app.eventDetailTicket, bindings.Event{}, fmt.Errorf("synthetic detail read failure"))
	tester.Frame()
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "完整证据读取失败：synthetic detail read failure")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "sanitized test failure")
	if app.detail == nil || !reflect.DeepEqual(*app.detail, original[3]) || app.inspectorTab != 1 || !tester.HasText("消息详情内容") || !tester.HasText("后来通过 · 第 7 行") {
		t.Fatal("read failure discarded immediate loaded DTO or its expanded recovery association")
	}
	oldTicket := app.eventDetailTicket
	monitorWorkbenchCompactInspectorClick(t, tester, "重试读取详情")
	if app.eventDetailTicket <= oldTicket || app.eventDetailError != "" || app.selectedID != "test-run" || app.detail == nil || !reflect.DeepEqual(*app.detail, original[3]) {
		t.Fatal("real retry click failed to renew the read without changing selected evidence")
	}
	if tester.HasText("完整证据读取失败") || app.inspectorTab != 1 || !tester.HasText("消息详情内容") || !tester.HasText("后来通过 · 第 7 行") {
		t.Fatal("retry did not visibly clear failure while retaining body and recovery association")
	}
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "sanitized test failure")
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[3].ResultRawLine)
	monitorWorkbenchCompactInspectorClick(t, tester, "后来通过 · 第 7 行")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 reply")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[4].Text)
	if app.selectedID != "reply" || app.detail == nil || app.detail.Text != original[4].Text || app.inspectorTab != 1 || !tester.HasText("正文") || tester.HasText("sanitized test failure") || tester.HasText(original[3].ResultRawLine) || tester.HasText("后来通过 · 第 7 行") || tester.HasText("会话总览") {
		t.Fatal("recovery link did not immediately present its real body and reset previous source/associations")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "关联与诊断")
	monitorWorkbenchCompactInspectorClick(t, tester, "恢复了先前失败 · 第 4 行")
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "sanitized test failure")
	monitorWorkbenchCompactInspectorClick(t, tester, "复制输出")
	if app.selectedID != "test-run" || app.inspectorTab != 1 || tester.Clipboard() != original[3].Tool.Output || !reflect.DeepEqual(original, app.events) || tester.HasText(original[3].ResultRawLine) {
		t.Fatal("recovery backlink lost immediate result/copy, reopened source or mutated the original events")
	}
}

func TestMonitorInspectorKeyboardSelectionImmediatelyShowsMessage(t *testing.T) {
	app := monitorFixture()
	original := monitorFixture().events
	tester := ui.NewTester(app.viewContent, 980, 800)
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "会话总览")
	tester.Key(ui.Cmd, ui.KeyDown)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 reply")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[4].Text)
	if app.selectedID != "reply" || app.detail == nil || !reflect.DeepEqual(*app.detail, original[4]) || app.inspectorTab != 1 || !tester.HasText("正文") || tester.HasText("会话总览") {
		t.Fatal("native last-event shortcut did not immediately present its loaded DTO")
	}
	tester.Key(0, ui.KeyK)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 test-run")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "sanitized test failure")
	monitorWorkbenchCompactInspectorClick(t, tester, "复制输出")
	if app.selectedID != "test-run" || app.inspectorTab != 1 || tester.Clipboard() != original[3].Tool.Output || !tester.HasText("exit_code=1") || tester.HasText(original[3].ResultRawLine) || monitorReadingWorkbenchV2InspectorContains(tester, original[4].Text) || tester.HasText("会话总览") {
		t.Fatal("native previous-event navigation lost immediate paired output/copy or retained previous body")
	}
	monitorWorkbenchCompactInspectorClick(t, tester, "来源原始证据")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[3].ResultRawLine)
	tester.Key(0, ui.KeyJ)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 reply")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", original[4].Text)
	if app.selectedID != "reply" || app.inspectorTab != 1 || !tester.HasText("正文") || tester.HasText(original[3].ResultRawLine) || tester.HasText("sanitized test failure") {
		t.Fatal("native next-event navigation lost immediate body or retained previous message/source")
	}
	tester.Key(ui.Cmd, ui.KeyUp)
	tester.Advance(time.Second)
	monitorWorkbenchCompactReach(t, tester, "时间线阅读区", "查看事件 request")
	monitorWorkbenchCompactReach(t, tester, "检查器阅读区", "用户请求")
	monitorWorkbenchCompactInspectorClick(t, tester, "复制正文")
	if app.selectedID != "request" || app.inspectorTab != 1 || tester.Clipboard() != original[0].Text || !reflect.DeepEqual(original, app.events) || app.leftWidth != 272 || app.centerWidth != 620 || !app.showSessions || !app.showInspector || tester.FramePending() {
		t.Fatal("native edge navigation mutated evidence/layout or failed to settle")
	}
}
