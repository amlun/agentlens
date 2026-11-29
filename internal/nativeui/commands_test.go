package nativeui

import (
	"testing"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestAuditCommandPaletteNarrowSearchAndKeyboard(t *testing.T) {
	app := &App{commandOpen: true, showInspector: true}
	backgroundClicks := 0
	tester := ui.NewTester(func(c *ui.Context) {
		ui.Button(c, "后台操作").OnClick(func() { backgroundClicks++ })
		app.commandPalette(c)
	}, 760, 620)
	for _, label := range []string{"命令面板", "搜索命令", "Esc 关闭"} {
		assertNativeControlWithinWindow(t, tester, label, 760, 620)
	}
	if err := tester.Click("后台操作"); err == nil {
		t.Fatal("command modal did not isolate background")
	}
	if err := tester.Click("搜索命令"); err != nil {
		t.Fatal(err)
	}
	tester.Type("检查器")
	if !tester.HasText("切换检查器") || tester.HasText("打开统计与审计") {
		t.Fatal("command search did not filter visible items")
	}
	tester.Key(0, ui.KeyEnter)
	if app.commandOpen || app.showInspector {
		t.Fatal("Enter did not execute the selected command and close the palette")
	}
	if err := tester.Click("后台操作"); err != nil {
		t.Fatal(err)
	}
	if backgroundClicks != 1 {
		t.Fatal("background focus/input was not restored")
	}
}

func TestAuditCommandPaletteArrowSelectionAndEscape(t *testing.T) {
	app := &App{commandOpen: true, commandQuery: "切换", showSessions: true, showInspector: true}
	tester := ui.NewTester(app.commandPalette, 760, 620)
	tester.Key(0, ui.KeyDown)
	tester.Key(0, ui.KeyEnter)
	if app.commandOpen || app.showInspector || !app.showSessions {
		t.Fatal("arrow navigation did not choose the second matching command")
	}
	app.commandOpen = true
	app.commandQuery = "unknown-demo"
	tester.Frame()
	if !tester.HasText("没有匹配命令") {
		t.Fatal("missing empty command state")
	}
	tester.Key(0, ui.KeyEscape)
	if app.commandOpen || app.commandQuery != "" {
		t.Fatal("Escape did not clear command state")
	}
}

func TestAuditCommandItemsContainLocalNavigationGroups(t *testing.T) {
	app := &App{}
	session := &bindings.SessionView{
		Turns:   []bindings.Turn{{ID: "demo-turn", Objective: "虚构任务", Model: "demo-model", FirstEventID: "demo-event"}},
		Signals: []bindings.Signal{{ID: "demo-signal", Level: "p1", Rule: "demo-rule", Message: "虚构风险", Evidence: []string{"demo-event"}}},
	}
	items := app.commandItems(viewMonitor, "/tmp/demo.jsonl", []bindings.SessionSummary{{ID: "demo-session", Path: "/tmp/demo.jsonl", CWD: "/tmp/demo", Objective: "虚构会话"}}, session)
	groups := map[string]bool{}
	for _, item := range items {
		groups[item.group] = true
	}
	for _, group := range []string{"快捷操作", "外观与应用", "审查报告", "当前会话任务", "风险信号定位", "切换本地会话"} {
		if !groups[group] {
			t.Errorf("missing local command group %q", group)
		}
	}
	if len(commandMatches(items, "demo-model")) != 1 {
		t.Fatal("turn model was not searchable")
	}
}

func TestAuditCommandGlyphsUseEmbeddedCategoryFaces(t *testing.T) {
	app := &App{}
	items := app.commandItems(viewAnalytics, "/tmp/demo.jsonl", []bindings.SessionSummary{{ID: "demo-session", Path: "/tmp/demo.jsonl"}}, &bindings.SessionView{
		Turns:   []bindings.Turn{{ID: "demo-turn", FirstEventID: "demo-event"}},
		Signals: []bindings.Signal{{Message: "虚构线索", Evidence: []string{"demo-event"}}},
	})
	for _, item := range items {
		if designGlyphs[commandGlyph(item)] == nil {
			t.Errorf("command %q has no embedded category glyph %q", item.label, commandGlyph(item))
		}
	}
	for _, test := range []struct{ label, glyph string }{{"切换浅色外观", "sun"}, {"切换深色外观", "moon"}, {"跟随系统外观", "system"}} {
		if commandGlyph(commandItem{label: test.label}) != test.glyph {
			t.Errorf("appearance command %q lost its native glyph", test.label)
		}
	}
}
