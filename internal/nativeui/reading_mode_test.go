package nativeui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCalmToolbarKeepsPaneSwitchesAtTheirEdges(t *testing.T) {
	for _, width := range []float32{980, 1440} {
		app := screenshotApp()
		tt := ui.NewTester(app.viewContent, int(width), 800)
		tt.SetTitleBar(ui.TitleBar{Left: 80, Bottom: 44})
		left, lok := tt.Find("隐藏会话 ⌘B")
		right, rok := tt.Find("隐藏检查器 ⌘I")
		_, brandShown := tt.Find("AgentLens")
		brand := ui.Rect{X: width / 2}
		bok := !brandShown
		search, sok := tt.Find("搜索会话与命令 ⌘K")
		if !lok || !rok || !bok || !sok || left.X < 80 || left.X+left.W > brand.X || right.X <= search.X || right.X < width-60 || right.X+right.W > width {
			t.Fatalf("switches are not at the expected sides at %.0f: left=%+v right=%+v brand=%+v search=%+v", width, left, right, brand, search)
		}
		for _, label := range []string{"隐藏会话 ⌘B", "显示会话 ⌘B", "隐藏检查器 ⌘I", "显示检查器 ⌘I"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		if !app.showSessions || !app.showInspector {
			t.Fatal("pane cannot be restored from its original side")
		}
	}
}

func TestCalmFocusRestoresEveryPreviousPaneCombination(t *testing.T) {
	for _, left := range []bool{false, true} {
		for _, right := range []bool{false, true} {
			app := screenshotApp()
			app.showSessions, app.showInspector = left, right
			tt := ui.NewTester(app.viewContent, 980, 800)
			tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
			if !app.focusMode || app.showSessions || app.showInspector {
				t.Fatal("focus did not hide both panes")
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
			if app.focusMode || app.showSessions != left || app.showInspector != right {
				t.Fatalf("focus failed to restore %v/%v", left, right)
			}
			tt.Advance(time.Second)
			if tt.FramePending() {
				t.Fatal("focus left a decorative frame running")
			}
		}
	}
}

func TestCalmManualPaneChoiceEndsFocusWithoutOpeningOtherPane(t *testing.T) {
	app := screenshotApp()
	app.toggleFocusMode()
	app.toggleSessionsPane()
	if app.focusMode || !app.showSessions || app.showInspector {
		t.Fatal("explicit left choice should only open the left pane")
	}
	app.toggleFocusMode()
	app.toggleFocusMode()
	if !app.showSessions || app.showInspector {
		t.Fatal("subsequent focus restores the user's latest pane choice")
	}
}

func TestCalmReadingShortcutsStayOutOfModals(t *testing.T) {
	for _, mode := range []string{"command", "report", "rule"} {
		app := screenshotApp()
		switch mode {
		case "command":
			app.commandOpen = true
		case "report":
			app.report.Open, app.report.Loading = true, true
		case "rule":
			app.ruleEditor = &ruleEditorState{Open: true}
		}
		tt := ui.NewTester(app.viewContent, 980, 800)
		tt.Key(ui.Cmd, ui.KeyF)
		tt.Key(ui.Cmd|ui.Shift, ui.KeyF)
		if app.focusMode || app.focusTimelineSearch || !app.showSessions || !app.showInspector {
			t.Fatalf("%s modal leaked reading shortcuts", mode)
		}
	}
}

func TestCalmCommandFSearchesTheTimelineNotTheLibrary(t *testing.T) {
	app := screenshotApp()
	tt := ui.NewTester(app.viewContent, 980, 800)
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("configuration")
	if app.timelineQuery != "configuration" || app.query != "" || app.focusTimelineSearch {
		t.Fatalf("CmdF did not focus the event search: timeline=%q library=%q pending=%v", app.timelineQuery, app.query, app.focusTimelineSearch)
	}
	tt.Key(0, ui.KeyJ)
	if app.selectedID != "demo-test" {
		t.Fatal("typing into event search navigated the timeline")
	}
}
