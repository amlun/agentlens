package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestInspectorTabsRouteAndPointerShowsMessage(t *testing.T) {
	if inspectorOverview != 0 || inspectorMessage != 1 || inspectorRisk != 2 {
		t.Fatal("inspector tabs not ordered overview/message/hints")
	}
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(fmt.Sprintf("%d/%s", width, theme), func(t *testing.T) {
				app := screenshotApp()
				app.theme = theme
				app.inspectorTab = inspectorOverview
				tt := ui.NewTesterWith(app.viewContent, width, 900, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
				tt.Advance(time.Second)
				for _, label := range []string{"总览", "消息详情", "提示", "会话总览", "工作目录", "验证通过率", "Token 总量"} {
					if !tt.HasText(label) {
						t.Fatalf("overview missing %q", label)
					}
				}
				if tt.HasText("消息详情内容") || tt.HasText("查看消息详情") || tt.HasText("复制命令") {
					t.Fatal("overview repeated selected message detail")
				}
				event := app.events[3]
				r, ok := tt.Find("查看事件 " + event.ID)
				if !ok || r.W <= 0 || r.H <= 0 {
					t.Fatal("visible message row missing")
				}
				tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
				tt.Advance(time.Second)
				if app.inspectorTab != inspectorMessage || app.selectedID != event.ID || !tt.HasText("消息详情内容") || !tt.HasText(event.Tool.Output) || tt.HasText("会话总览") || tt.HasText("查看消息详情") {
					t.Fatal("pointer did not directly open dedicated message detail")
				}
				compactInspectorClick(t, tt, "复制命令", width, 900)
				if tt.Clipboard() != event.Tool.Input {
					t.Fatal("immediate message detail changed original command")
				}
				tt.Advance(4 * time.Second)
				compactInspectorClick(t, tt, "总览", width, 900)
				if app.selectedID != event.ID || app.inspectorTab != inspectorOverview || !tt.HasText("会话总览") || tt.HasText("消息详情内容") {
					t.Fatal("overview tab did not retain selection independently")
				}
				compactInspectorClick(t, tt, "提示", width, 900)
				if app.inspectorTab != inspectorRisk || !tt.HasText("日志解析覆盖") || tt.HasText("会话总览") || tt.HasText("消息详情内容") {
					t.Fatal("hint tab lost existing content or mixed tab responsibilities")
				}
				compactInspectorClick(t, tt, "消息详情", width, 900)
				if app.inspectorTab != inspectorMessage || !tt.HasText(event.Tool.Output) {
					t.Fatal("returning to message tab lost immediate snapshot")
				}
				tt.Advance(time.Second)
				if tt.FramePending() {
					t.Fatal("tab transitions did not settle")
				}
			})
		}
	}
}

func TestTimelineHeaderDoesNotRepeatOverviewDetails(t *testing.T) {
	app := screenshotApp()
	app.session.Digest.Objective = "SYNTHETIC_OVERVIEW_ONLY_OBJECTIVE"
	app.session.Summary.Objective = app.session.Digest.Objective
	app.session.Turns[0].Objective = app.session.Digest.Objective
	app.session.Digest.UnresolvedFailures = 57
	app.session.Digest.VerifyPassed, app.session.Digest.VerifyRuns = 3, 8
	tt := ui.NewTester(app.renderTimeline, 980, 700)
	for _, removed := range []string{app.session.Summary.CWD, app.session.Digest.Objective, "写 2 · 读 1", "验证通过 3/8", "未恢复失败 57", "阶段与用量"} {
		if tt.HasText(removed) {
			t.Fatalf("timeline repeated overview-only content %q", removed)
		}
	}
	for _, kept := range []string{"atlas", "审查报告", "搜索事件", "时间线阅读区"} {
		if !tt.HasText(kept) {
			t.Fatalf("timeline lost primary control %q", kept)
		}
	}
}

func TestInspectorOverviewPhaseControlsStayReachable(t *testing.T) {
	app := screenshotApp()
	app.inspectorTab = inspectorOverview
	tt := ui.NewTester(app.viewContent, 980, 900)
	compactInspectorClick(t, tt, "执行分布", 980, 900)
	for _, test := range []struct{ label, filter string }{{"变更 1", "file"}, {"验证 1", "command"}, {"其他 0", "all"}} {
		compactInspectorClick(t, tt, test.label, 980, 900)
		if app.timelineFilter != test.filter || !app.timelinePaused || app.inspectorTab != inspectorOverview {
			t.Fatalf("moved phase control %s lost filtering or changed tab", test.label)
		}
	}
}
