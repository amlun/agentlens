package nativeui

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// All events are invented; these tests do not discover or read local logs.
func monitorLongReadingFixture() *App {
	app := monitorFixture()
	app.events = nil
	for i := 0; i < 64; i++ {
		turn := "turn-1"
		if i >= 32 {
			turn = "turn-2"
		}
		app.events = append(app.events, bindings.Event{ID: fmt.Sprintf("reading-%02d", i), TurnID: turn, Type: "assistant", Text: fmt.Sprintf("Synthetic reading event %02d", i), Line: uint64(i + 1), Sequence: uint64(i + 1)})
	}
	return app
}

func monitorReadingClick(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	if err := tester.Click(label); err != nil {
		t.Fatal(err)
	}
	tester.Advance(time.Second)
}

func TestMonitorTurnJumpButtonsExposeAccessibleNamesAndCurrentLocation(t *testing.T) {
	app := monitorFixture()
	app.selectedID = "request"
	tester := ui.NewTester(app.renderTimeline, 980, 640)
	for _, tc := range []struct {
		name    string
		current ui.Current
	}{
		{name: "定位任务 T1：Review a sanitized example", current: ui.CurrentLocation},
		{name: "定位任务 T2：Summarize evidence", current: ui.CurrentNone},
	} {
		info, ok := tester.AccessByRole(ui.RoleButton, tc.name)
		if !ok || info.Current != tc.current {
			t.Errorf("turn control %q: exists=%v current=%v, want %v", tc.name, ok, info.Current, tc.current)
		}
	}
}

// Find includes clipped labels. Reach each control through the inspector's
// actual parent viewport before clicking, rather than treating all loaded
// evidence as simultaneously visible in a short window.
func monitorReadingCompatInspectorClick(t *testing.T, tester *ui.Tester, label string) {
	t.Helper()
	var lastError error
	for attempt := 0; attempt < 48; attempt++ {
		viewport, ok := tester.Find("检查器阅读区")
		if !ok || viewport.W <= 0 || viewport.H <= 0 {
			t.Fatal("missing inspector reading viewport")
		}
		if err := tester.Click(label); err == nil {
			tester.Advance(time.Second)
			return
		} else {
			lastError = err
		}
		if target, found := tester.Find(label); found && target.W > 0 && target.H > 0 && target.Y >= viewport.Y && target.Y+target.H <= viewport.Y+viewport.H {
			// A clipboard toast can cover the last control at the scroll edge.
			// Let that transient overlay expire; never click through it.
			tester.Advance(time.Second)
			continue
		}
		dy := float32(160)
		if target, found := tester.Find(label); found && target.Y <= viewport.Y+.5 {
			dy = -160
		}
		tester.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, dy)
		tester.Advance(50 * time.Millisecond)
	}
	target, _ := tester.Find(label)
	viewport, _ := tester.Find("检查器阅读区")
	t.Fatalf("cannot reach inspector control %q: %v; target=%+v viewport=%+v", label, lastError, target, viewport)
}

func monitorReadingAssertVisible(t *testing.T, tester *ui.Tester, id string) ui.Rect {
	t.Helper()
	viewport, ok := tester.Find("时间线阅读区")
	if !ok {
		t.Fatal("missing native timeline viewport")
	}
	row, ok := tester.Find("查看事件 " + id)
	if !ok {
		t.Fatalf("missing event row %q", id)
	}
	if row.Y < viewport.Y-.5 || row.Y+row.H > viewport.Y+viewport.H+.5 {
		t.Fatalf("selected row is outside reading viewport: row=%+v viewport=%+v", row, viewport)
	}
	return row
}

func TestMonitorReadingExpandCollapseAllKeepsFilteredEvidence(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.renderTimeline, 340, 640)
	monitorReadingClick(t, tester, "收起全部任务")
	for _, event := range app.events {
		if _, ok := tester.Find("查看事件 " + event.ID); ok {
			t.Fatalf("collapse all retained event %q", event.ID)
		}
	}
	for _, text := range []string{"任务 1", "任务 2", "1 失败", "P1"} {
		if !tester.HasText(text) {
			t.Errorf("collapsed headers lost status %q", text)
		}
	}
	monitorReadingClick(t, tester, "异常 1")
	monitorReadingAssertVisible(t, tester, "test-run")
	if !tester.HasText("匹配 1 / 5") {
		t.Fatal("filtered loaded-range count missing")
	}
	monitorReadingClick(t, tester, "收起全部任务")
	monitorReadingAssertVisible(t, tester, "test-run")
	monitorReadingClick(t, tester, "清除所有筛选")
	if _, ok := tester.Find("查看事件 test-run"); ok {
		t.Fatal("filtering erased the manually collapsed state")
	}
	monitorReadingClick(t, tester, "展开全部任务")
	for _, event := range app.events {
		if _, ok := tester.Find("查看事件 " + event.ID); !ok {
			t.Errorf("expand all lost evidence %q", event.ID)
		}
	}
	if tester.HasText("匹配") || tester.FramePending() {
		t.Fatal("unfiltered timeline kept a search count or perpetual animation")
	}
}

func TestMonitorReadingCmdFFlagAndNativeEscape(t *testing.T) {
	app := monitorFixture()
	app.focusTimelineSearch = true
	var takesText bool
	tester := ui.NewTester(func(c *ui.Context) {
		app.renderTimeline(c)
		takesText = c.FocusTakesText()
	}, 620, 640)
	tester.Frame() // FocusTakesText reads the committed input identity.
	if app.focusTimelineSearch || !takesText || !tester.Focused("搜索事件") {
		t.Fatalf("CmdF flag not consumed by native search: flag=%t takesText=%t", app.focusTimelineSearch, takesText)
	}
	tester.Type("src/example")
	if app.timelineQuery != "src/example" || !tester.HasText("匹配 2 / 5") {
		t.Fatalf("search input did not filter loaded events: query=%q texts=%q", app.timelineQuery, tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	if app.timelineQuery != "" || !takesText || !tester.Focused("搜索事件") {
		t.Fatal("first Escape must clear through SearchField and retain its text focus")
	}
	tester.Key(0, ui.KeyEscape)
	active, _ := tester.TextInputActive()
	if takesText || active || !tester.Focused("会话时间线") {
		t.Fatalf("second Escape must leave the empty search input: takesText=%t active=%t query=%q", takesText, active, app.timelineQuery)
	}
	tester.Type("unfocused text")
	if app.timelineQuery != "" {
		t.Fatal("released search still accepted typing")
	}
	app.focusTimelineSearch = true
	tester.Frame()
	tester.Type("failure")
	if app.timelineQuery != "failure" || app.focusTimelineSearch {
		t.Fatal("a later CmdF flag did not restore focus once")
	}
}

func TestMonitorReadingSelectionRevealsOnceWithoutAppendFollow(t *testing.T) {
	app := monitorLongReadingFixture()
	tester := ui.NewTester(app.renderTimeline, 620, 520)
	app.stepSelection(-1) // No current selection: K chooses the last visible event.
	tester.Frame()
	tester.Advance(time.Second)
	if app.selectedID != "reading-63" {
		t.Fatalf("K selection=%q", app.selectedID)
	}
	monitorReadingAssertVisible(t, tester, app.selectedID)
	viewport, _ := tester.Find("时间线阅读区")
	tester.Scroll(viewport.X+30, viewport.Y+30, 0, -180)
	tester.Advance(time.Second)
	before, _ := tester.Find("查看事件 reading-63")
	if before.Y+before.H <= viewport.Y+viewport.H {
		t.Fatal("fixture did not scroll the selection away for manual reading")
	}
	app.events = append(app.events, bindings.Event{ID: "reading-append", TurnID: "turn-2", Type: "assistant", Text: "Synthetic appended event", Line: 65, Sequence: 65})
	tester.Frame()
	tester.Advance(time.Second)
	after, _ := tester.Find("查看事件 reading-63")
	if math.Abs(float64(before.Y-after.Y)) > .5 {
		t.Fatalf("append or stable render interrupted manual reading: before=%+v after=%+v", before, after)
	}
	if tester.FramePending() {
		t.Fatal("selection reveal kept requesting frames")
	}
	app.stepSelection(-1)
	tester.Frame()
	tester.Advance(time.Second)
	monitorReadingAssertVisible(t, tester, "reading-62")
	app.jumpToTurn("turn-1")
	tester.Frame()
	tester.Advance(time.Second)
	monitorReadingAssertVisible(t, tester, "reading-00")
}

func TestMonitorReadingEdgeNavigationRespectsEveryFilter(t *testing.T) {
	for _, test := range []struct {
		name, filter, query, path, first, last string
	}{
		{"all", "all", "", "", "request", "reply"},
		{"dialogue", "dialogue", "", "", "request", "reply"},
		{"command", "command", "", "", "read-a", "test-run"},
		{"file", "file", "", "", "read-a", "test-run"},
		{"issue", "issue", "", "", "test-run", "test-run"},
		{"query", "all", "src", "", "read-a", "test-run"},
		{"path", "all", "", "src/example.go", "read-a", "test-run"},
		{"combined", "command", "go test", "src/example.go", "test-run", "test-run"},
	} {
		t.Run(test.name, func(t *testing.T) {
			app := monitorFixture()
			app.timelineFilter, app.timelineQuery, app.focusedPath = test.filter, test.query, test.path
			before := append([]bindings.Event(nil), app.events...)
			app.detail = &bindings.Event{ID: "stale-detail"}
			app.jumpSelectionEdge(false) // A nil backend proves this is loaded-only.
			if app.selectedID != test.first || app.detail == nil || app.detail.ID != test.first || app.inspectorTab != inspectorEvent {
				t.Fatalf("first selection=%q detail=%+v", app.selectedID, app.detail)
			}
			app.jumpSelectionEdge(true)
			if app.selectedID != test.last || app.detail == nil || app.detail.ID != test.last || !reflect.DeepEqual(before, app.events) {
				t.Fatalf("last selection=%q or loaded evidence mutated", app.selectedID)
			}
			app.timelineQuery = "no-synthetic-match"
			app.jumpSelectionEdge(false)
			if app.selectedID != test.last {
				t.Fatal("empty filtered scope selected an unrelated event")
			}
		})
	}
}

func TestMonitorReadingSelectedAroundTargetSurvivesFilterUntilChanged(t *testing.T) {
	app := monitorFixture()
	app.timelineQuery = "no-synthetic-match"
	tester := ui.NewTester(app.renderTimeline, 620, 520)
	app.selectedID = "around-target"
	tester.Frame() // Selection before GetTimelineAround's page has arrived.
	app.events = append(app.events, bindings.Event{ID: "around-target", Type: "system", Text: "Synthetic out-of-filter evidence", RawLine: `{"synthetic":"evidence"}`, Line: 99, Sequence: 99})
	tester.Frame()
	tester.Advance(time.Second)
	monitorReadingAssertVisible(t, tester, "around-target")
	if app.timelineQuery != "no-synthetic-match" || !tester.HasText("匹配 0 / 6") {
		t.Fatal("explicit reveal cleared the user's filter or falsely counted a match")
	}
	app.timelineQuery = "Sanitized review"
	tester.Frame()
	tester.Advance(time.Second)
	if _, ok := tester.Find("查看事件 around-target"); ok {
		t.Fatal("a later deliberate filter retained the temporary out-of-filter reveal")
	}
	app.timelineQuery = "go test"
	app.jumpToTurn("turn-1")
	tester.Frame()
	tester.Advance(time.Second)
	if app.selectedID != "test-run" {
		t.Fatal("turn navigation ignored its matching loaded event")
	}
	monitorReadingAssertVisible(t, tester, "test-run")
	app.jumpToTurn("turn-2") // No matching event: explicit evidence still visible.
	tester.Frame()
	tester.Advance(time.Second)
	monitorReadingAssertVisible(t, tester, "reply")
}

func TestMonitorReadingCompactHeaderPreservesDetailsAndSingleBody(t *testing.T) {
	for _, width := range []int{340, 620} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			app := monitorFixture()
			// Keep the evidence body's wording different, so an objective appears
			// only once across the header and matching first-turn summary.
			app.events[0].Text = "Synthetic prompt body\n" + strings.Repeat("complete evidence ", 24)
			app.session.Turns[0].Objective = "  Review a sanitized\nexample  "
			app.session.Turns[0].Model = "synthetic-model"
			app.session.Usage = bindings.Usage{Input: 100, CachedInput: 40, Output: 25}
			app.session.Risk.Cost.TotalUSD = .0123
			app.events[1].Tool.State = "unknown"
			app.events[0].Time = "2026-11-28T11:00:01Z"
			app.events[0].RawLine = `{"synthetic":"complete prompt source"}`
			app.events[1].RawLine = `{"synthetic":"unknown read source"}`
			tester := ui.NewTester(app.renderTimeline, width, 800)
			inspector := ui.NewTester(app.renderInspector, 360, 640)
			objectiveCount := 0
			for _, text := range tester.Texts() {
				if text == "Review a sanitized example" {
					objectiveCount++
				}
			}
			if objectiveCount != 0 || tester.HasText("会话目标") || tester.HasText("任务目标") || tester.HasText("阶段与用量") || tester.HasText("Markdown") || tester.HasText("synthetic-model") {
				t.Fatalf("compact timeline repeated overview-only objective or auxiliary copy: texts=%q", tester.Texts())
			}
			for _, text := range inspector.Texts() {
				if text == "Review a sanitized example" {
					objectiveCount++
				}
			}
			if app.inspectorTab != 0 || objectiveCount != 1 || !inspector.HasText("会话总览") || !inspector.HasText("任务目标") || inspector.HasText(app.events[0].Text) {
				t.Fatal("overview must carry the objective exactly once without selected-message body")
			}
			for _, event := range app.events {
				if _, ok := tester.Find(monitorListEventHeadline(event)); !ok {
					t.Errorf("compact list lost event summary %q", event.ID)
				}
			}
			if tester.HasText(app.events[0].Text) || tester.HasText("#L2") || tester.HasText("exit_code=1") || tester.HasText(app.events[3].Tool.Output) {
				t.Fatal("compact list disclosed full evidence or source lines")
			}
			if _, ok := tester.Find("结果标记 read-a 未知"); !ok || !tester.HasText(monitorListEventTime(app.events[0])) {
				t.Fatal("compact event lost its recorded time or unknown result mark")
			}
			viewport := monitorAssertRect(t, tester, "时间线阅读区", float32(width))
			if viewport.Y > 245 {
				t.Fatalf("compact closed header consumed excessive reading height: %+v", viewport)
			}
			for _, label := range []string{"审查报告", "搜索事件", "展开全部任务", "收起全部任务"} {
				monitorAssertRect(t, tester, label, float32(width))
			}
			monitorReadingCompatInspectorClick(t, inspector, "用量与口径")
			for _, text := range []string{"输入 100 · 输出 25", "缓存输入 40 · 已含在输入中，不重复计入 Token", "缓存 / 输入 40%", "估算费用 $0.0123 · 非账单"} {
				if !inspector.HasText(text) {
					t.Errorf("overview usage details lost %q", text)
				}
			}
			monitorReadingCompatInspectorClick(t, inspector, "用量与口径")
			monitorReadingCompatInspectorClick(t, inspector, "执行分布")
			for _, text := range []string{"探索", "2 次", "验证", "1 次", "按命令与工具名分类，不代表执行结果"} {
				if !inspector.HasText(text) {
					t.Errorf("overview execution details lost %q", text)
				}
			}
			monitorReadingCompatInspectorClick(t, inspector, "执行分布")
			row := monitorReadingAssertVisible(t, tester, "request")
			summary := monitorAssertRect(t, tester, monitorListEventHeadline(app.events[0]), float32(width))
			if summary.Y < row.Y || summary.Y+summary.H > row.Y+row.H {
				t.Fatal("prompt summary is not in its selectable event row")
			}
			tester.ClickAt(summary.X+4, summary.Y+summary.H/2)
			tester.Advance(time.Second)
			if app.selectedID != "request" || app.detail == nil || app.detail.Text != app.events[0].Text || app.inspectorTab != 1 {
				t.Fatal("summary click did not select the original prompt DTO")
			}
			inspector.Frame()
			if !inspector.HasText("消息详情内容") || !inspector.HasText(app.events[0].Text) || inspector.HasText("会话总览") || inspector.HasText("查看消息详情") || inspector.HasText("收起消息详情") || inspector.HasText(app.events[0].RawLine) {
				t.Fatal("selection must immediately show complete prompt in the second tab without a repeated overview or raw source")
			}
			monitorReadingCompatInspectorClick(t, inspector, "关联与诊断")
			if !inspector.HasText(app.events[0].Text) || !inspector.HasText("同一任务 · T1") || inspector.HasText(app.events[0].RawLine) {
				t.Fatal("on-demand associations lost complete prompt or disclosed source early")
			}
			monitorReadingCompatInspectorClick(t, inspector, "复制正文")
			if inspector.Clipboard() != app.events[0].Text {
				t.Fatal("prompt copy changed original multiline evidence")
			}
			monitorReadingCompatInspectorClick(t, inspector, "来源原始证据")
			if !inspector.HasText(app.events[0].RawLine) {
				t.Fatal("explicit source disclosure lost prompt raw evidence")
			}
			row = monitorReadingAssertVisible(t, tester, "read-a")
			tester.ClickAt(row.X+row.W/2, row.Y+row.H/2)
			tester.Advance(time.Second)
			inspector.Frame()
			if app.selectedID != "read-a" || app.inspectorTab != inspectorMessage || !inspector.HasText("未知") || !inspector.HasText(app.events[1].Tool.Input) || inspector.HasText(app.events[0].Text) || inspector.HasText(app.events[0].RawLine) || inspector.HasText("会话总览") || inspector.HasText("同一任务 · T1") {
				t.Fatal("new selection lost immediate input/unknown state or retained previous body/source/associations")
			}
			if !inspector.HasText("#L2") || inspector.HasText(app.events[1].RawLine) {
				t.Fatal("immediate unknown event lost source line or opened raw source early")
			}
			monitorReadingCompatInspectorClick(t, inspector, "来源原始证据")
			monitorReadingCompatInspectorClick(t, inspector, "复制来源日志 · 第 2 行")
			if inspector.Clipboard() != app.events[1].RawLine {
				t.Fatal("unknown event source copy changed original DTO")
			}
			if inspector.FramePending() || tester.FramePending() {
				t.Fatal("compact reading disclosures kept requesting frames")
			}
		})
	}
}

func TestMonitorReadingPreferenceChangesAndRevealsSettle(t *testing.T) {
	app := monitorLongReadingFixture()
	tester := ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		app.renderTimeline(c)
	}, 620, 640, ui.TesterOptions{})
	inspector := ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		app.renderInspector(c)
	}, 360, 640, ui.TesterOptions{})
	for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}, {}} {
		tester.SetPreferences(prefs)
		inspector.SetPreferences(prefs)
		monitorReadingClick(t, tester, "收起全部任务")
		app.jumpSelectionEdge(true)
		tester.Frame()
		tester.Advance(time.Second)
		monitorReadingAssertVisible(t, tester, app.selectedID)
		inspector.Frame()
		if app.inspectorTab != 1 || app.detail == nil || !inspector.HasText(app.detail.Text) || inspector.HasText("会话总览") {
			t.Fatalf("preference reveal lost immediate selected body: %+v", prefs)
		}
		monitorReadingClick(t, tester, "展开全部任务")
		monitorReadingClick(t, inspector, "总览")
		for _, label := range []string{"用量与口径", "执行分布", "文件影响", "任务记录"} {
			monitorReadingCompatInspectorClick(t, inspector, label)
			monitorReadingCompatInspectorClick(t, inspector, label)
		}
		if tester.FramePending() || inspector.FramePending() {
			t.Fatalf("reading interactions did not settle under preferences %+v", prefs)
		}
		// The next selection must be a change to request another reveal.
		app.jumpSelectionEdge(false)
		tester.Frame()
		tester.Advance(time.Second)
	}
}

func TestMonitorReadingCollapsedUnmappedTurnKeepsWarnings(t *testing.T) {
	app := monitorFixture()
	app.events = []bindings.Event{{ID: "synthetic-parse-warning", Type: "parse_warning", Text: "Synthetic unreadable record", Line: 1, Sequence: 1}}
	tester := ui.NewTester(app.renderTimeline, 340, 640)
	monitorReadingClick(t, tester, "收起全部任务")
	if !tester.HasText("初始化记录") || !tester.HasText("1 失败") {
		t.Fatal("collapsing an unmapped turn hid its parse warning")
	}
	monitorReadingClick(t, tester, "异常 1")
	if !tester.HasText("Synthetic unreadable record") {
		t.Fatal("issue filtering lost the original warning evidence")
	}
}

func TestMonitorReadingEdgeSelectionKeepsFocusAndPairedEvidence(t *testing.T) {
	app := monitorFixture()
	app.focusMode, app.showInspector = true, false
	app.timelineFilter = "issue"
	app.jumpSelectionEdge(true)
	if app.showInspector || app.selectedID != "test-run" {
		t.Fatal("loaded-only edge navigation reopened the inspector during focus mode")
	}
	tester := ui.NewTester(app.renderInspector, 360, 640)
	if app.inspectorTab != 1 || !tester.HasText("消息详情内容") || !tester.HasText("失败") || !tester.HasText(app.events[3].Tool.Output) || !tester.HasText("exit_code=1") || tester.HasText("会话总览") || tester.HasText("查看消息详情") || tester.HasText("收起消息详情") || tester.HasText(app.events[3].RawLine) || tester.HasText(app.events[3].ResultRawLine) {
		t.Fatal("edge selection must immediately show the complete loaded call/result in the second tab with source still closed")
	}
	monitorReadingCompatInspectorClick(t, tester, "关联与诊断")
	if !tester.HasText("同一任务 · T1") || !tester.HasText("调用 #L4 → 配对结果 #L5") || tester.HasText(app.events[3].RawLine) || tester.HasText(app.events[3].ResultRawLine) {
		t.Fatal("on-demand associations lost turn/result relation or disclosed raw source early")
	}
	monitorReadingCompatInspectorClick(t, tester, "复制命令")
	if tester.Clipboard() != app.events[3].Tool.Input {
		t.Fatal("normalized command copy replaced original DTO input")
	}
	monitorReadingCompatInspectorClick(t, tester, "复制输出")
	if tester.Clipboard() != app.events[3].Tool.Output {
		t.Fatal("output copy lost original paired result")
	}
	monitorReadingCompatInspectorClick(t, tester, "来源原始证据")
	for _, text := range []string{`{"exit_code":1}`, `{"note":"sanitized evidence"}`} {
		if !tester.HasText(text) {
			t.Errorf("loaded selection lost source evidence %q", text)
		}
	}
	for _, source := range []struct{ label, raw string }{
		{"复制来源日志 · 第 4 行", app.events[3].RawLine},
		{"复制结果日志 · 第 5 行", app.events[3].ResultRawLine},
		{"复制关联证据 · 第 6 行", app.events[3].EvidenceRawLines[0].RawLine},
	} {
		monitorReadingCompatInspectorClick(t, tester, source.label)
		if tester.Clipboard() != source.raw {
			t.Fatalf("copy %q changed original source DTO", source.label)
		}
	}
	monitorReadingCompatInspectorClick(t, tester, "聚焦路径 src/example.go")
	if app.focusedPath != "src/example.go" || app.timelineFilter != "all" {
		t.Fatal("expanded detail path focus lost the all-event scope")
	}
	app.timelineFilter = "issue"
	monitorReadingCompatInspectorClick(t, tester, "定位到任务")
	if app.selectedID != "test-run" || app.timelineFilter != "issue" || app.focusedPath != "src/example.go" || app.showInspector {
		t.Fatal("turn relation navigation changed filtered selection or focus layout")
	}
	if tester.FramePending() {
		t.Fatal("expanded evidence interactions did not settle")
	}
}

func TestMonitorReadingDetailFailureRetryPreservesLongParentScroll(t *testing.T) {
	app := monitorFixture()
	app.events[3].Tool.Output = strings.Repeat("Synthetic command output.\n", 80) + "SYNTHETIC_OUTPUT_TAIL"
	before := app.events[3]
	timeline := ui.NewTester(app.renderTimeline, 620, 640)
	row := monitorReadingAssertVisible(t, timeline, before.ID)
	timeline.ClickAt(row.X+row.W-12, row.Y+row.H/2)
	timeline.Advance(time.Second)
	if app.selectedID != before.ID || app.detail == nil || !reflect.DeepEqual(*app.detail, before) || app.inspectorTab != 1 {
		t.Fatal("real row click lost the loaded long-output DTO")
	}
	app.eventDetailLoading = true
	tester := ui.NewTester(app.renderInspector, 360, 640)
	if !tester.HasText("消息详情内容") || !tester.HasText("正在读取完整证据") || !tester.HasText(before.Tool.Output) || !tester.HasText("SYNTHETIC_OUTPUT_TAIL") || tester.HasText("会话总览") || tester.HasText("查看消息详情") || tester.HasText(before.ResultRawLine) {
		t.Fatal("loading must retain the complete long snapshot in the second tab with source closed")
	}
	app.finishEventDetails(app.selected, before.ID, app.eventDetailTicket, bindings.Event{}, fmt.Errorf("synthetic detail read failure"))
	tester.Frame()
	if !tester.HasText("完整证据读取失败：synthetic detail read failure") || !tester.HasText("重试读取详情") || tester.HasText("正在读取完整证据") || !tester.HasText("SYNTHETIC_OUTPUT_TAIL") {
		t.Fatal("failed read lost retry feedback or discarded complete loaded content")
	}
	if !tester.HasText(before.Tool.Output) || !tester.HasText("exit_code=1") || tester.HasText(before.ResultRawLine) {
		t.Fatal("failed read discarded the immediate snapshot or disclosed source early")
	}
	ticket := app.eventDetailTicket
	monitorReadingCompatInspectorClick(t, tester, "重试读取详情")
	if app.eventDetailTicket <= ticket || app.eventDetailError != "" || app.eventDetailLoading || app.detail == nil || !reflect.DeepEqual(*app.detail, before) {
		t.Fatal("retry did not reread the loaded snapshot without mutating evidence")
	}
	if app.inspectorTab != inspectorMessage || !tester.HasText("消息详情内容") || !tester.HasText(before.Tool.Output) || tester.HasText("完整证据读取失败") || tester.HasText("会话总览") {
		t.Fatal("same-event retry left message details, discarded body or retained the stale error")
	}
	monitorReadingCompatInspectorClick(t, tester, "复制输出")
	if tester.Clipboard() != before.Tool.Output {
		t.Fatal("long output copy lost original whitespace or tail")
	}
	// The four-second native clipboard toast otherwise covers the first lines
	// when the output begins at the bottom edge of this short viewport.
	tester.Move(0, 0)
	tester.Advance(5 * time.Second)
	for attempt := 0; attempt < 24; attempt++ {
		output, ok := tester.Find(before.Tool.Output)
		if ok && output.W > 0 && output.H >= 40 {
			break
		}
		viewport, _ := tester.Find("检查器阅读区")
		tester.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, 60)
		tester.Advance(50 * time.Millisecond)
	}
	output, ok := tester.Find(before.Tool.Output)
	if !ok || output.W <= 0 || output.H < 40 {
		t.Fatalf("long output has no readable area after scrolling into its body: %+v", output)
	}
	copyBefore, _ := tester.Find("复制输出")
	sourceBefore, _ := tester.Find("来源原始证据")
	if sourceBefore.W > 0 && sourceBefore.H > 0 {
		t.Fatal("long-output fixture must require scrolling to source")
	}
	// Wheel over the evidence itself, not a blank gutter: its copy header must
	// move with the main viewport, proving there is no nested output scroller.
	tester.Scroll(output.X+output.W/2, output.Y+20, 0, 160)
	tester.Advance(time.Second)
	copyAfter, _ := tester.Find("复制输出")
	if copyAfter.Y >= copyBefore.Y-.5 {
		t.Fatalf("long evidence intercepted the parent scroll: before=%+v after=%+v", copyBefore, copyAfter)
	}
	monitorReadingCompatInspectorClick(t, tester, "来源原始证据")
	monitorReadingCompatInspectorClick(t, tester, "复制结果日志 · 第 5 行")
	if tester.Clipboard() != before.ResultRawLine {
		t.Fatal("scrolling past complete output lost paired result source")
	}
	if tester.FramePending() || timeline.FramePending() || !reflect.DeepEqual(app.events[3], before) {
		t.Fatal("long evidence reading did not settle or changed the original DTO")
	}
}

func TestMonitorReadingCmdFShortcutIsolatesDialogBackground(t *testing.T) {
	app := monitorFixture()
	tester := ui.NewTester(app.viewContent, 980, 800)
	tester.Key(ui.Cmd, ui.KeyF)
	tester.Type("go test")
	if app.timelineQuery != "go test" || app.focusTimelineSearch {
		t.Fatal("workbench CmdF did not focus the native event search")
	}
	app.commandOpen, app.commandQuery = true, ""
	tester.Frame()
	tester.Key(ui.Cmd, ui.KeyF)
	if app.focusTimelineSearch || !app.commandOpen || app.timelineQuery != "go test" {
		t.Fatal("CmdF escaped the real command Dialog into its background")
	}
	tester.Type("synthetic command")
	if app.timelineQuery != "go test" || app.commandQuery != "synthetic command" {
		t.Fatal("Dialog text focus leaked into the event search")
	}
}

// Guidance moved off the reading surface is still tested through a real native
// hover, not removed from the safety/evidence assertions.
func monitorReadingHasTooltip(tester *ui.Tester, label, text string) bool {
	r, ok := tester.Find(label)
	if !ok {
		return false
	}
	tester.Move(r.X+r.W/2, r.Y+r.H/2)
	tester.Advance(time.Second)
	found := tester.HasText(text)
	tester.Move(0, 0)
	tester.Advance(time.Second)
	return found
}
