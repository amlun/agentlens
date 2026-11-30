package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestCommandKeyboardSelectionStaysVisibleWithoutPinningScroll(t *testing.T) {
	a := &App{commandOpen: true, commandQuery: "Review session"}
	for i := range 30 {
		a.sessions = append(a.sessions, bindings.SessionSummary{
			ID: fmt.Sprintf("review-%d", i), Path: fmt.Sprintf("/demo/review-%d.jsonl", i),
			CWD: "/demo/project", Objective: fmt.Sprintf("Review session %02d", i),
		})
	}
	tt := ui.NewTester(a.commandPalette, 760, 620)
	tt.Move(759, 619)
	tt.Advance(time.Second)
	assertVisible := func(index int) {
		t.Helper()
		label := fmt.Sprintf("Review session %02d", index)
		item, ok := tt.AccessByRole(ui.RoleOption, label)
		viewport, vok := tt.Find("命令结果")
		if !ok || !vok || !item.Selected || item.Offscreen || item.Bounds.Y < viewport.Y-.5 || item.Bounds.Y+item.Bounds.H > viewport.Y+viewport.H+.5 {
			t.Fatalf("keyboard selection %q is not visible: item=%+v viewport=%+v", label, item, viewport)
		}
	}
	// Wrap in both directions, then traverse more than a screen of results.
	tt.Key(0, ui.KeyUp)
	assertVisible(29)
	tt.Key(0, ui.KeyDown)
	assertVisible(0)
	for i := 1; i <= 20; i++ {
		tt.Key(0, ui.KeyDown)
		assertVisible(i)
	}
	viewport, _ := tt.Find("命令结果")
	tt.Scroll(viewport.X+viewport.W/2, viewport.Y+viewport.H/2, 0, -10000)
	tt.Frame()
	tt.Advance(time.Second)
	if item, _ := tt.AccessByRole(ui.RoleOption, "Review session 20"); !item.Offscreen {
		t.Fatal("an unchanged keyboard selection pulled manual scrolling back")
	}
	tt.Type(" 00")
	assertVisible(0)
}

func TestPageShortcutWorksFromFocusedRuleSearch(t *testing.T) {
	a := screenshotApp()
	a.view, a.settingsPage = viewSettings, settingsRules
	tt := ui.NewTester(a.viewContent, 980, 640)
	if err := tt.Click("查找审查规则"); err != nil {
		t.Fatal(err)
	}
	tt.Type("配置")
	tt.Key(ui.Cmd, ui.Key1)
	if a.view != viewMonitor || a.ruleQuery != "配置" {
		t.Fatalf("page shortcut failed or changed search text: view=%d query=%q", a.view, a.ruleQuery)
	}
}

func TestPageShortcutCannotLeaveRuleEditor(t *testing.T) {
	a := screenshotApp()
	a.view, a.settingsPage = viewSettings, settingsRules
	a.newCustomRule()
	tt := ui.NewTester(a.viewContent, 980, 640)
	if err := tt.Click("编辑规则名称"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Synthetic unsaved rule")
	tt.Key(ui.Cmd, ui.Key1)
	if a.view != viewSettings || a.ruleEditor == nil || a.ruleEditor.Draft.Name != "Synthetic unsaved rule" {
		t.Fatal("global navigation escaped a modal or lost its draft")
	}
}

func TestSelectedSegmentHoverHasReadableRenderedInk(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%v", dark), func(t *testing.T) {
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(dark, c.Preferences()))
				ui.Column(c).Fill().Padding(12).Children(func() {
					monitorSegment(c, "ACTIVE", true).Width(150)
				})
			}, 200, 100)
			target, ok := tt.Access("ACTIVE")
			if !ok {
				t.Fatal("missing selected segment")
			}
			r := target.Bounds
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(time.Second)
			img := tt.Image()
			pixel := func(x, y int) ui.Color {
				r, g, b, a := img.At(x, y).RGBA()
				return ui.Color{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
			}
			background := pixel(int(r.X+r.W/2), int(r.Y+r.H-3))
			contrast := float64(0)
			for y := int(r.Y + 6); y < int(r.Y+r.H-6); y++ {
				for x := int(r.X + 10); x < int(r.X+r.W-10); x++ {
					contrast = max(contrast, designColorContrast(pixel(x, y), background))
				}
			}
			if contrast < 4.5 {
				t.Fatalf("rendered hover text contrast %.2f below 4.5", contrast)
			}
		})
	}
}

func TestReadingTextFollowsTextScale(t *testing.T) {
	a := screenshotApp()
	a.sessions[0].Objective = "Synthetic readable session"
	tt := ui.NewTester(a.viewContent, 980, 900)
	labels := []string{
		a.sessions[0].Objective,
		monitorListEventHeadline(a.events[0]),
		a.detail.Time,
		a.detail.Tool.Output,
	}
	before := make([]ui.Rect, len(labels))
	for i, label := range labels {
		var ok bool
		before[i], ok = tt.Find(label)
		if !ok {
			t.Fatalf("missing reading text %q", label)
		}
	}
	tt.SetPreferences(ui.Preferences{TextScale: 1.5})
	for i, label := range labels {
		after, ok := tt.Find(label)
		if !ok || after.H < before[i].H*1.4 {
			t.Errorf("reading text %q did not scale: before=%+v after=%+v", label, before[i], after)
		}
		if label == a.detail.Time && after.H < before[i].H*2 {
			t.Errorf("large-text timestamp must wrap in the narrow inspector: before=%+v after=%+v", before[i], after)
		}
	}
}

func TestWorkbenchExposesCurrentSelections(t *testing.T) {
	a := screenshotApp()
	tt := ui.NewTester(a.viewContent, 980, 900)
	assertSelected := func(role ui.Role, name string, selected bool) {
		t.Helper()
		info, ok := tt.AccessByRole(role, name)
		if !ok || info.Selected != selected {
			t.Fatalf("selection state for %q: exists=%v info=%+v", name, ok, info)
		}
	}
	assertSelected(ui.RoleTab, "监控", true)
	assertSelected(ui.RoleTab, "统计与审计", false)
	assertSelected(ui.RoleTab, "消息详情", true)
	assertSelected(ui.RoleTab, "总览", false)
	assertSelected(ui.RoleOption, "打开会话 "+a.sessions[0].ID, true)
	assertSelected(ui.RoleOption, "打开会话 "+a.sessions[1].ID, false)
	assertSelected(ui.RoleOption, "查看事件 demo-test", true)
	assertSelected(ui.RoleOption, "查看事件 demo-read", false)
	if err := tt.Click("查看事件 demo-read"); err != nil {
		t.Fatal(err)
	}
	assertSelected(ui.RoleOption, "查看事件 demo-read", true)
	assertSelected(ui.RoleOption, "查看事件 demo-test", false)
	if err := tt.Click("总览"); err != nil {
		t.Fatal(err)
	}
	assertSelected(ui.RoleTab, "总览", true)
	assertSelected(ui.RoleTab, "消息详情", false)
	if info, ok := tt.Access("全部 5"); !ok || !info.Checked {
		t.Fatalf("active event filter has no checked state: %+v", info)
	}
}
