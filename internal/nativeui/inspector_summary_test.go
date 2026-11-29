package nativeui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestInspectorSummaryFullSessionMetrics(t *testing.T) {
	session := &bindings.SessionView{Usage: bindings.Usage{Input: 120, Output: 30, CachedInput: 100, Basis: "summed_usage"}, Turns: make([]bindings.Turn, 9), Digest: bindings.SessionDigest{TotalTools: 230, VerifyRuns: 8, VerifyPassed: 6}}
	metrics := inspectorSummaryMetrics(session)
	for index, want := range []string{"75%", "150", "9", "230"} {
		if metrics[index].Value != want {
			t.Fatalf("metric %d = %q, want %q", index, metrics[index].Value, want)
		}
	}
	session.Digest.VerifyRuns, session.Digest.VerifyPassed = 0, 0
	if got := inspectorSummaryMetrics(session)[0]; got.Value != "—" || got.Note != "未验证" {
		t.Fatalf("no verification must not imply 100%%: %+v", got)
	}
	session.Usage = bindings.Usage{}
	if got := inspectorSummaryMetrics(session)[1].Value; got != "—" {
		t.Fatalf("missing usage = %q", got)
	}
	session.Usage.Basis = "thread_snapshot"
	if got := inspectorSummaryMetrics(session)[1].Value; got != "0" {
		t.Fatalf("recorded zero usage = %q", got)
	}
}

func compactInspectorTester(app *App, width, height int, reduce bool) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		ui.Row(c).Fill().Children(func() {
			ui.Spacer(c)
			ui.Column(c).Width(360).FillHeight().Children(func() { app.renderInspector(c) })
		})
	}, width, height, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
}

func compactInspectorClick(t *testing.T, tt *ui.Tester, label string, width, height int) {
	t.Helper()
	for attempt := 0; attempt < 24; attempt++ {
		if err := tt.Click(label); err == nil {
			return
		}
		dy := float32(160)
		if target, ok := tt.Find(label); ok && target.Y < 100 {
			dy = -160
		}
		tt.Scroll(float32(width-180), float32(height-80), 0, dy)
		tt.Advance(50 * time.Millisecond)
	}
	t.Fatalf("cannot reach inspector control %q", label)
}

func TestInspectorSummarySelectionDisclosureAndRawCopy(t *testing.T) {
	app := screenshotApp()
	app.inspectorTab = inspectorOverview
	input := `{"cmd":"/bin/zsh -lc 'go test ./synthetic'"}`
	app.events[3].Tool.Input = input
	app.events[3].Tool.Output = "synthetic output kept verbatim\n  second line"
	app.events[3].Tool.Paths = []bindings.PathTouch{{Path: "synthetic/config.go", Direction: "read"}}
	app.events[3].RawLine = `{"synthetic":"raw source"}`
	app.events[3].ResultRawLine = `{"synthetic":"paired result"}`
	app.detail = &app.events[3]
	tt := compactInspectorTester(app, 980, 1000, true)
	for _, label := range []string{"会话总览", "验证通过率", "Token 总量", "14900", "回合 1", "工具 3", "总览", "消息详情", "提示"} {
		if !tt.HasText(label) {
			t.Errorf("default overview missing %q", label)
		}
	}
	for _, hidden := range []string{app.events[3].Tool.Output, app.events[3].RawLine, app.events[3].ResultRawLine, "复制命令", "来源原始证据"} {
		if tt.HasText(hidden) {
			t.Errorf("selection disclosed detail %q before explicit expansion", hidden)
		}
	}
	compactInspectorClick(t, tt, "消息详情", 980, 1000)
	compactInspectorClick(t, tt, "关联与诊断", 980, 1000)
	for _, label := range []string{"同一回合 · T1", "定位到回合", "配对结果 #L31", "go test ./synthetic", "synthetic output kept verbatim", "来源原始证据"} {
		if !tt.HasText(label) {
			t.Errorf("expanded detail missing %q", label)
		}
	}
	compactInspectorClick(t, tt, "复制命令", 980, 1000)
	if tt.Clipboard() != input {
		t.Fatalf("normalized command replaced DTO clipboard: %q", tt.Clipboard())
	}
	compactInspectorClick(t, tt, "复制输出", 980, 1000)
	if tt.Clipboard() != app.events[3].Tool.Output {
		t.Fatal("output copy changed original whitespace")
	}
	compactInspectorClick(t, tt, "聚焦路径 synthetic/config.go", 980, 1000)
	if app.focusedPath != "synthetic/config.go" || app.timelineFilter != "all" {
		t.Fatal("path focus changed scope")
	}
	compactInspectorClick(t, tt, "来源原始证据", 980, 1000)
	for _, label := range []string{"源日志路径", app.events[3].RawLine, app.events[3].ResultRawLine} {
		if !tt.HasText(label) {
			t.Errorf("source detail missing %q", label)
		}
	}
	compactInspectorClick(t, tt, "复制来源日志 · 第 30 行", 980, 1000)
	if tt.Clipboard() != app.events[3].RawLine {
		t.Fatal("source copy changed original DTO")
	}
	compactInspectorClick(t, tt, "复制结果日志 · 第 31 行", 980, 1000)
	if tt.Clipboard() != app.events[3].ResultRawLine {
		t.Fatal("paired result copy changed original DTO")
	}
	updated := app.events[3]
	updated.Tool = &bindings.Tool{Name: "exec", Input: input, Output: "live synthetic update", State: "failed", ResultLine: 31}
	app.mu.Lock()
	app.events[3] = updated
	app.refreshSelectedEventLocked([]bindings.Event{updated})
	app.mu.Unlock()
	tt.Frame()
	if app.inspectorTab != inspectorMessage || !tt.HasText(app.events[3].RawLine) || !tt.HasText("live synthetic update") {
		t.Fatal("same event update closed disclosure or lost evidence")
	}
	tt.Advance(time.Second)
	if tt.FramePending() {
		t.Fatal("reduced motion overview does not settle")
	}
}

func TestInspectorSummaryLongSelectionAndWindowIndependence(t *testing.T) {
	app := screenshotApp()
	text := strings.Repeat("Synthetic paragraph.\n", 80) + "PRIVATE_SYNTHETIC_TAIL"
	event := bindings.Event{ID: "synthetic-long", Type: "assistant", TurnID: "demo-turn", Text: text}
	app.events, app.selectedID, app.detail = []bindings.Event{event}, event.ID, &event
	app.inspectorTab = inspectorOverview
	app.session.Digest.TotalTools, app.session.Digest.VerifyRuns, app.session.Digest.VerifyPassed = 741, 4, 3
	tt := compactInspectorTester(app, 1440, 900, true)
	if !tt.HasText("741") || !tt.HasText("75%") || tt.HasText("PRIVATE_SYNTHETIC_TAIL") {
		t.Fatal("summary uses loaded window or exposes full selected text")
	}
	compactInspectorClick(t, tt, "消息详情", 1440, 900)
	if !tt.HasText("PRIVATE_SYNTHETIC_TAIL") {
		t.Fatal("explicit disclosure lost full text")
	}
}

func TestInspectorSummaryLoadingFailureAndRecovery(t *testing.T) {
	app := screenshotApp()
	app.eventDetailLoading = true
	app.session.Digest.Failures = []bindings.FailureDiagnostic{{EventID: "demo-test", Evidence: "synthetic failure", Resolved: true, ResolvedByEventID: "demo-reply", ResolvedLine: 36}}
	tt := compactInspectorTester(app, 980, 1100, true)
	if !tt.HasText("正在读取完整证据") || !tt.HasText("消息详情内容") || tt.HasText("会话总览") {
		t.Fatal("loading discarded summary or immediate snapshot")
	}
	compactInspectorClick(t, tt, "关联与诊断", 980, 1100)
	app.finishEventDetails(app.selected, app.selectedID, app.eventDetailTicket, bindings.Event{}, errors.New("synthetic read failure"))
	tt.Frame()
	if !tt.HasText("完整证据读取失败") || !tt.HasText("重试读取详情") || !tt.HasText("后来通过 · 第 36 行") {
		t.Fatal("failure discarded expanded snapshot or recovery link")
	}
	compactInspectorClick(t, tt, "后来通过 · 第 36 行", 980, 1100)
	if app.selectedID != "demo-reply" {
		t.Fatal("recovery link failed to select related event")
	}
	tt.Frame()
	if app.inspectorTab != inspectorMessage || !tt.HasText("正文") || tt.HasText("关联调用 / 结果") {
		t.Fatal("new message retained previous disclosure")
	}
}
