package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// compatSelectionReveal scrolls only the actual inspector reading area. Labels
// can exist outside its clip, so HasText alone is not evidence of visibility.
func compatSelectionReveal(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	for attempt := 0; attempt < 100; attempt++ {
		area, ok := tt.Find("检查器阅读区")
		if !ok || area.W <= 0 || area.H <= 0 {
			t.Fatal("missing visible inspector reading area")
		}
		target, found := tt.Find(label)
		if found && target.W > 0 && target.H > 0 && target.X >= area.X && target.Y >= area.Y && target.X+target.W <= area.X+area.W+1 && target.Y+target.H <= area.Y+area.H+1 {
			return target
		}
		dy := float32(140)
		if found && target.Y <= area.Y+1 {
			dy = -dy
		}
		tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, dy)
		tt.Advance(50 * time.Millisecond)
	}
	target, found := tt.Find(label)
	area, _ := tt.Find("检查器阅读区")
	t.Fatalf("cannot bring %q into the inspector reading viewport: found=%v target=%+v area=%+v", label, found, target, area)
	return ui.Rect{}
}

func compatSelectionClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	compatSelectionReveal(t, tt, label)
	// Click resolves and validates a real coordinate against the input target.
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func compatSelectionAssertMessageTab(t *testing.T, app *App, tt *ui.Tester) {
	t.Helper()
	if inspectorOverview != 0 || inspectorMessage != 1 || inspectorEvent != inspectorMessage || inspectorRisk != 2 || app.inspectorTab != inspectorMessage {
		t.Fatalf("message selection must use second tab: overview=%d message=%d event=%d risk=%d selected=%d", inspectorOverview, inspectorMessage, inspectorEvent, inspectorRisk, app.inspectorTab)
	}
	// A timeline row may legitimately say "查看消息详情 · 同一任务…" in
	// its tooltip. Match the removed inspector buttons exactly, not that hint.
	for _, obsolete := range []string{"查看消息详情", "收起消息详情"} {
		if _, found := tt.Find(obsolete); found {
			t.Fatalf("message tab retained the removed detail disclosure button: %q", obsolete)
		}
	}
	for _, obsolete := range []string{"会话总览", "验证通过率", "Token 总量"} {
		if tt.HasText(obsolete) {
			t.Fatalf("message tab retained obsolete disclosure or repeated overview: %q", obsolete)
		}
	}
	if !tt.HasText("消息详情内容") {
		t.Fatal("selected message has no rendered detail content")
	}
}

func TestMessagePointerClicksShowImmediateDetails(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, region := range []string{"icon", "summary", "time", "space"} {
			app := screenshotApp()
			app.selectedID, app.detail = "", nil
			app.inspectorTab = inspectorRisk
			app.events[1].Time = "2026-11-28T10:41:00Z"
			app.events[1].RawLine = `{"synthetic":"read source"}`
			event := app.events[1]
			tt := ui.NewTester(app.viewContent, width, 800)
			tt.Advance(time.Second)
			row, ok := tt.Find("查看事件 demo-read")
			if !ok || row.W <= 0 || row.H <= 0 {
				t.Fatal("missing selectable message")
			}
			x, y := row.X+40, row.Y+13
			switch region {
			case "icon":
				x, y = row.X+10, row.Y+12
			case "summary":
				text, found := tt.Find(monitorListEventHeadline(event))
				if !found {
					t.Fatal("missing compact message summary")
				}
				x, y = text.X+4, text.Y+text.H/2
			case "time":
				text, found := tt.Find(monitorListEventTime(event))
				if !found {
					t.Fatal("missing recorded message time")
				}
				x, y = text.X+4, text.Y+text.H/2
			case "space":
				x, y = row.X+row.W-9, row.Y+row.H/2
			}
			if x < row.X || x >= row.X+row.W || y < row.Y || y >= row.Y+row.H {
				t.Fatalf("%s target is not in the real selected row: (%v,%v) / %+v", region, x, y, row)
			}
			tt.ClickAt(x, y)
			tt.Advance(time.Second)
			if app.selectedID != "demo-read" || app.detail == nil || app.detail.ID != "demo-read" || !app.showInspector || !app.timelinePaused {
				t.Fatalf("%.0f %s click did not populate inspector: id=%q detail=%+v tab=%d", float64(width), region, app.selectedID, app.detail, app.inspectorTab)
			}
			compatSelectionAssertMessageTab(t, app, tt)
			compatSelectionReveal(t, tt, eventTitle(event))
			compatSelectionReveal(t, tt, event.Tool.Output)
			compatSelectionClick(t, tt, "复制命令")
			if tt.Clipboard() != event.Tool.Input {
				t.Fatal("immediate detail changed the original input DTO")
			}
			compatSelectionClick(t, tt, "复制输出")
			if tt.Clipboard() != event.Tool.Output {
				t.Fatal("immediate detail changed the original output DTO")
			}
			compatSelectionReveal(t, tt, "来源原始证据")
			if tt.HasText("复制源日志路径") || tt.HasText("复制来源日志 · 第 18 行") {
				t.Fatal("row selection bypassed on-demand source disclosure")
			}
			if err := tt.Click("总览"); err != nil {
				t.Fatal(err)
			}
			compatSelectionReveal(t, tt, "任务目标")
			if app.inspectorTab != inspectorOverview || !tt.HasText("会话总览") || tt.HasText("复制输出") || tt.HasText("消息详情内容") {
				t.Fatal("first tab did not show the independent session overview")
			}
			if err := tt.Click("消息详情"); err != nil {
				t.Fatal(err)
			}
			compatSelectionAssertMessageTab(t, app, tt)
			compatSelectionReveal(t, tt, event.Tool.Output)
			tt.Move(0, 0)
			tt.Advance(5 * time.Second)
			if tt.FramePending() {
				t.Fatal("click leaves an infinite decorative animation")
			}
		}
	}
}

func TestEventDetailsImmediateEvenWithoutBackendOrSelectedPath(t *testing.T) {
	app := screenshotApp()
	app.selected, app.selectedID, app.detail = "", "", nil
	app.openEvent("demo-request")
	if app.detail == nil || app.detail.ID != "demo-request" || app.selectedID != "demo-request" || app.eventDetailLoading {
		t.Fatal("selection depended on async backend instead of the loaded record")
	}
	tt := ui.NewTester(app.renderInspector, 340, 700)
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, app.events[0].Text)
	compatSelectionClick(t, tt, "复制正文")
	if tt.Clipboard() != app.events[0].Text {
		t.Fatal("loaded user message is not immediately available in its original form")
	}
}

func TestEventDetailCompletionRejectsOldRequestsIncludingSameID(t *testing.T) {
	app := screenshotApp()
	app.openEvent("demo-request")
	old := app.eventDetailTicket
	app.openEvent("demo-request")
	stale := bindings.Event{ID: "demo-request", Text: "过期的合成详情"}
	app.finishEventDetails(app.selected, "demo-request", old, stale, nil)
	if app.detail.Text == stale.Text {
		t.Fatal("same-event stale response replaced the latest selection")
	}
	app.openEvent("demo-read")
	app.finishEventDetails(app.selected, "demo-request", app.eventDetailTicket, stale, nil)
	if app.detail.ID != "demo-read" {
		t.Fatal("another selected message was overwritten")
	}
	fresh := bindings.Event{ID: "demo-read", Text: "完整合成详情", RawLine: `{"type":"synthetic"}`}
	app.finishEventDetails(app.selected, "demo-read", app.eventDetailTicket, fresh, nil)
	if app.detail.RawLine != fresh.RawLine {
		t.Fatal("matching complete evidence was not accepted")
	}
}

func TestEventDetailFailureIsVisibleAndLoadedContentSurvives(t *testing.T) {
	app := screenshotApp()
	app.openEvent("demo-read")
	app.eventDetailLoading = true
	app.finishEventDetails(app.selected, "demo-read", app.eventDetailTicket, bindings.Event{}, fmt.Errorf("合成读取失败"))
	if app.detail == nil || app.detail.ID != "demo-read" || app.eventDetailLoading {
		t.Fatal("read failure discarded already loaded evidence")
	}
	tt := ui.NewTester(app.renderInspector, 340, 700)
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, "完整证据读取失败：合成读取失败")
	compatSelectionReveal(t, tt, "重试读取详情")
	compatSelectionReveal(t, tt, app.detail.Tool.Output)
	compatSelectionClick(t, tt, "复制输出")
	if tt.Clipboard() != app.detail.Tool.Output {
		t.Fatal("read failure lost already loaded output or original copy")
	}
	oldTicket := app.eventDetailTicket
	compatSelectionClick(t, tt, "重试读取详情")
	if app.eventDetailTicket <= oldTicket || app.eventDetailError != "" || app.detail == nil || app.detail.ID != "demo-read" {
		t.Fatal("coordinate retry failed to retain loaded evidence and start a fresh read")
	}
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, app.detail.Tool.Output)
}

func TestEventSelectionResetsInspectorReadingPosition(t *testing.T) {
	app := screenshotApp()
	app.openEvent("demo-test")
	tt := ui.NewTester(app.renderInspector, 340, 300)
	tt.Advance(time.Second)
	compatSelectionClick(t, tt, "来源原始证据")
	compatSelectionReveal(t, tt, "复制结果日志 · 第 31 行")
	oldHeading, _ := tt.Find(eventTitle(app.events[3]))
	area, _ := tt.Find("检查器阅读区")
	if oldHeading.W > 0 && oldHeading.H > 0 && oldHeading.Y >= area.Y {
		t.Fatal("test did not move the single reading area away from the message heading")
	}
	app.openEvent("demo-request")
	tt.Frame()
	tt.Advance(time.Second)
	compatSelectionAssertMessageTab(t, app, tt)
	area, _ = tt.Find("检查器阅读区")
	heading, ok := tt.Find(eventTitle(app.events[0]))
	if !ok || heading.W <= 0 || heading.H <= 0 || heading.Y < area.Y || heading.Y > area.Y+inspectorCardPadding+32 {
		t.Fatalf("new selection did not reset its message heading to the top: %+v / %+v", heading, area)
	}
	if tt.HasText(app.events[3].RawLine) || tt.HasText(app.events[3].ResultRawLine) || tt.HasText("复制结果日志 · 第 31 行") || tt.HasText(app.events[3].Tool.Output) {
		t.Fatal("new message retained the previous detail/source disclosure")
	}
	compatSelectionReveal(t, tt, app.events[0].Text)
	compatSelectionClick(t, tt, "复制正文")
	if tt.Clipboard() != app.events[0].Text {
		t.Fatal("new selection did not immediately expose the original requested message")
	}
	compatSelectionReveal(t, tt, "来源原始证据")
	if tt.HasText("复制来源日志 · 第 12 行") {
		t.Fatal("new selection retained the previous open source state")
	}
}

func TestMessageExplicitInspectionReopensOnlyTheRightPane(t *testing.T) {
	app := screenshotApp()
	app.toggleFocusMode()
	app.selectTimelineEvent(app.events[0])
	if !app.focusMode || app.showInspector || app.showSessions {
		t.Fatal("keyboard selection unexpectedly left focused reading")
	}
	app.inspectTimelineEvent(app.events[1])
	if app.focusMode || !app.showInspector || app.showSessions || app.detail == nil || app.detail.ID != app.events[1].ID || app.inspectorTab != inspectorMessage {
		t.Fatal("explicit inspection did not reveal only the right pane's message details")
	}
}

func TestMessagePointerFromFocusRevealsInspector(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		app := screenshotApp()
		app.theme = theme
		app.toggleFocusMode()
		tt := ui.NewTester(app.viewContent, 1440, 800)
		tt.Advance(time.Second)
		if err := tt.Click("查看事件 demo-read"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if app.focusMode || !app.showInspector || app.showSessions || !tt.HasText("消息详情") || !tt.HasText("读取文件 · read_file") {
			t.Fatalf("%s explicit message click did not reveal the inspector", theme)
		}
		compatSelectionAssertMessageTab(t, app, tt)
		compatSelectionReveal(t, tt, app.events[1].Tool.Output)
		compatSelectionClick(t, tt, "复制输出")
		if tt.Clipboard() != app.events[1].Tool.Output {
			t.Fatal("focus-mode pointer selection did not reveal original output copy")
		}
	}
}

func TestSelectedEventLiveResultUpdatesWithoutChangingReadingState(t *testing.T) {
	app := screenshotApp()
	app.openEvent("demo-read")
	app.detail.RawLine = `{"synthetic":"full source"}`
	app.detail.EvidenceRawLines = []bindings.RawEvidenceLine{{Line: 19, RawLine: `{"synthetic":"linked"}`}}
	oldTicket := app.eventDetailTicket
	app.inspectorTab = inspectorOverview
	app.showInspector = false
	incoming := app.events[1]
	tool := *incoming.Tool
	tool.State, tool.Output = "succeeded", "合成工具的新结果"
	incoming.Tool = &tool
	app.applyTimelinePush(bindings.TimelinePush{Path: app.selected, Events: []bindings.Event{incoming}})
	if app.detail.Tool.Output != tool.Output || app.detail.Tool.State != "succeeded" || app.detail.RawLine == "" || len(app.detail.EvidenceRawLines) != 1 {
		t.Fatal("current details did not merge fresh results while retaining complete source")
	}
	if app.showInspector || app.inspectorTab != inspectorOverview || !app.timelinePaused || app.timelineNewEvents != 0 {
		t.Fatal("live result changed the user's reading layout or unread count")
	}
	app.finishEventDetails(app.selected, incoming.ID, oldTicket, bindings.Event{ID: incoming.ID, Text: "过期快照"}, nil)
	if app.detail.Tool == nil || app.detail.Tool.Output != tool.Output {
		t.Fatal("older complete read overwrote the live result")
	}
}

func TestLoadedSelectionCancelsPendingAroundNavigation(t *testing.T) {
	for _, backendRead := range []bool{false, true} {
		app := screenshotApp()
		app.selectionTicket, app.loadingSession = 7, true
		if backendRead {
			app.openEvent("demo-read")
		} else {
			app.selectLoadedTimelineEvent(app.events[1])
		}
		if app.selectionTicket <= 7 || app.loadingSession {
			t.Fatal("loaded message selection left an old around-target navigation active")
		}
	}
}

func TestMessageSelectionCancelsInFlightReturnToLatest(t *testing.T) {
	app := screenshotApp()
	oldTicket := app.selectionTicket
	app.loadingLatest, app.timelineResumeRequested = true, true
	app.latestQueued = []bindings.Event{{ID: "synthetic-queued"}}
	app.inspectTimelineEvent(app.events[1])
	if app.loadingLatest || app.timelineResumeRequested || app.latestQueued != nil {
		t.Fatal("selection left an obsolete return-to-latest request active")
	}
	app.finishLatestTimeline(app.selected, oldTicket, bindings.TimelinePage{Events: []bindings.Event{{ID: "stale-tail"}}}, nil)
	if app.selectedID != "demo-read" || app.events[0].ID != "demo-request" {
		t.Fatal("old tail read overwrote explicit message reading")
	}
}

func TestEventSelectionKeyboardKeepsFocusAndResetsSource(t *testing.T) {
	app := screenshotApp()
	app.selectedID, app.detail = "", nil
	app.events[1].RawLine = `{"synthetic":"read source"}`
	app.events[2].RawLine = `{"synthetic":"edit source"}`
	tt := ui.NewTester(app.viewContent, 1440, 800)
	if err := tt.Click("查看事件 demo-read"); err != nil {
		t.Fatal(err)
	}
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, app.events[1].Tool.Output)
	compatSelectionClick(t, tt, "来源原始证据")
	compatSelectionReveal(t, tt, "复制来源日志 · 第 18 行")
	tt.Key(0, ui.KeyJ)
	if app.selectedID != "demo-edit" || app.detail == nil || app.detail.ID != "demo-edit" || !app.timelinePaused {
		t.Fatal("keyboard next did not retain loaded selection and paused reading")
	}
	compatSelectionAssertMessageTab(t, app, tt)
	if tt.HasText(app.events[1].Tool.Output) || tt.HasText("复制来源日志 · 第 18 行") || tt.HasText("复制来源日志 · 第 24 行") {
		t.Fatal("keyboard selection retained the previous message or expanded source")
	}
	compatSelectionReveal(t, tt, app.events[2].Tool.Output)
	compatSelectionClick(t, tt, "复制输出")
	if tt.Clipboard() != app.events[2].Tool.Output {
		t.Fatal("keyboard next did not immediately provide the original selected output")
	}
	tt.Key(0, ui.KeyK)
	if app.selectedID != "demo-read" || app.detail == nil || app.detail.ID != "demo-read" {
		t.Fatal("keyboard previous lost its original event DTO")
	}
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, app.events[1].Tool.Output)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
	tt.Key(ui.Cmd, ui.KeyUp)
	if !app.focusMode || app.showInspector || app.showSessions || app.selectedID != "demo-request" {
		t.Fatal("keyboard edge selection unexpectedly opened panes or left focused reading")
	}
	for _, label := range []string{"证据检查器", "消息详情内容", "复制正文"} {
		if tt.HasText(label) {
			t.Fatalf("focused keyboard navigation unexpectedly exposes %q", label)
		}
	}
	tt.Key(ui.Cmd, ui.KeyDown)
	if app.selectedID != "demo-reply" || !app.focusMode || app.showInspector || app.showSessions {
		t.Fatal("last loaded message navigation changed the focused layout")
	}
	if err := tt.Click("查看事件 demo-read"); err != nil {
		t.Fatal(err)
	}
	if app.focusMode || !app.showInspector || app.showSessions || app.selectedID != "demo-read" {
		t.Fatal("pointer selection did not reopen only the inspector after keyboard navigation")
	}
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, app.events[1].Tool.Output)
	tt.Move(0, 0)
	tt.Advance(5 * time.Second)
	if tt.FramePending() {
		t.Fatal("keyboard/pointer reading interactions leave decorative frames running")
	}
}

func TestEventDetailLongEvidenceScrollsInSingleReadingArea(t *testing.T) {
	app := screenshotApp()
	event := app.events[3]
	tool := *event.Tool
	tool.Output = ""
	for line := 0; line < 120; line++ {
		tool.Output += fmt.Sprintf("synthetic output line %03d\n", line)
	}
	tool.Output += "SYNTHETIC_OUTPUT_TAIL"
	event.Tool = &tool
	app.events[3], app.detail = event, &event
	tt := ui.NewTesterWith(app.renderInspector, 340, 420, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	compatSelectionAssertMessageTab(t, app, tt)
	if !tt.HasText(tool.Output) || !tt.HasText("复制输出") {
		t.Fatal("long evidence or original copy is not immediately rendered")
	}
	heading := compatSelectionReveal(t, tt, "输出")
	body, found := tt.Find(tool.Output)
	area, ok := tt.Find("检查器阅读区")
	// The full paragraph is taller than the viewport. Use its actual visible
	// intersection for the wheel gesture instead of requiring the whole block
	// to fit, or accidentally scrolling an off-screen coordinate.
	visibleTop, visibleBottom := max(body.Y, area.Y), min(body.Y+body.H, area.Y+area.H)
	if !found || !ok || body.W <= 0 || visibleBottom-visibleTop < 10 {
		t.Fatalf("long output has no real visible scrolling target: body=%+v area=%+v", body, area)
	}
	tt.Scroll(body.X+body.W/2, (visibleTop+visibleBottom)/2, 0, 180)
	tt.Advance(time.Second)
	moved, found := tt.Find("输出")
	if !found || moved.Y >= heading.Y-80 {
		t.Fatalf("scrolling inside long output did not move the main reading content: before=%+v after=%+v", heading, moved)
	}
	if tt.HasText(event.RawLine) || tt.HasText(event.ResultRawLine) {
		t.Fatal("immediate long output bypassed the on-demand source disclosure")
	}
	compatSelectionClick(t, tt, "来源原始证据")
	compatSelectionReveal(t, tt, event.RawLine)
	compatSelectionReveal(t, tt, event.ResultRawLine)
	compatSelectionClick(t, tt, "复制结果日志 · 第 31 行")
	if tt.Clipboard() != event.ResultRawLine {
		t.Fatal("paired source beyond long output is no longer reachable or original")
	}
	compatSelectionClick(t, tt, "复制输出")
	if tt.Clipboard() != tool.Output {
		t.Fatal("long evidence copy lost original lines or the complete tail")
	}
	// Copy feedback lives at the bottom of this short window and may cover
	// the source toggle after a long scroll. Let the documented 4s toast
	// expire before validating the toggle's real input target again.
	tt.Move(0, 0)
	tt.Advance(5 * time.Second)
	compatSelectionClick(t, tt, "来源原始证据")
	if tt.HasText(event.RawLine) || tt.HasText(event.ResultRawLine) {
		t.Fatal("source collapse retained raw evidence beyond the long output")
	}
	if err := tt.Click("总览"); err != nil {
		t.Fatal(err)
	}
	if app.inspectorTab != inspectorOverview || !tt.HasText("会话总览") || tt.HasText(tool.Output) || tt.HasText(event.RawLine) || tt.HasText(event.ResultRawLine) || tt.HasText("来源原始证据") {
		t.Fatal("overview tab retained long message evidence or raw source content")
	}
	if err := tt.Click("消息详情"); err != nil {
		t.Fatal(err)
	}
	compatSelectionAssertMessageTab(t, app, tt)
	compatSelectionReveal(t, tt, "复制输出")
	if !tt.HasText(tool.Output) || tt.HasText(event.RawLine) || tt.HasText(event.ResultRawLine) {
		t.Fatal("returning to message tab lost complete output or retained open source")
	}
	tt.Move(0, 0)
	tt.Advance(5 * time.Second)
	if tt.FramePending() {
		t.Fatal("long single-scroll reading does not settle")
	}
}
