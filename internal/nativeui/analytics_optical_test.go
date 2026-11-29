package nativeui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func TestAuditOpticalSupportedWindowLayouts(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(fmt.Sprintf("%d/%s", width, theme), func(t *testing.T) {
				app := &App{theme: theme, analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
				tester := ui.NewTester(func(c *ui.Context) { app.applyWorkbenchTheme(c); app.renderAnalytics(c) }, width, 850)
				tester.Advance(500 * time.Millisecond)
				for _, label := range []string{"统计与审计", "概览与趋势", "文件热点", "规则命中", "预览审查报告", "验证闭环率", "估算成本", "每日活动"} {
					assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
				}
				if tester.FramePending() {
					t.Fatal("analytics must stop scheduling frames when its entry has settled")
				}
				if err := tester.Click("查看趋势数据表"); err != nil {
					t.Fatal(err)
				}
				tester.Advance(500 * time.Millisecond)
				for _, label := range []string{"日期", "会话", "估算 USD", "P0"} {
					assertNativeControlWithinWindow(t, tester, label, float32(width), 850)
				}
				if err := tester.Click("文件热点"); err != nil {
					t.Fatal(err)
				}
				tester.Advance(500 * time.Millisecond)
				assertNativeControlWithinWindow(t, tester, "main.go", float32(width), 850)
				if tester.FramePending() {
					t.Fatal("module transitions must be finite")
				}
			})
		}
	}
}

func TestAuditOpticalNumericTransitionIsFinite(t *testing.T) {
	for _, preference := range []struct {
		name   string
		prefs  ui.Preferences
		motion bool
	}{{"normal", ui.Preferences{}, true}, {"reduce-motion", ui.Preferences{ReduceMotion: true}, false}, {"high-contrast", ui.Preferences{HighContrast: true}, false}} {
		t.Run(preference.name, func(t *testing.T) {
			value := "$0.12"
			tester := ui.NewTesterWith(func(c *ui.Context) {
				c.SetTheme(workbenchTheme(false, c.Preferences()))
				analyticsCard(c, "估算成本", value, "参考费率，不是账单", designPalette(c).Blue, nil)
			}, 320, 170, ui.TesterOptions{Preferences: preference.prefs})
			value = "$0.34"
			tester.Frame()
			if tester.FramePending() != preference.motion {
				t.Fatalf("numeric transition preference mismatch: pending=%v", tester.FramePending())
			}
			tester.Advance(500 * time.Millisecond)
			if !tester.HasText("$0.34") || tester.FramePending() {
				t.Fatal("numeric changes must reach current data and stop requesting frames")
			}
		})
	}
}

func TestAuditOpticalChartAppearanceAndHoverSettle(t *testing.T) {
	for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true}} {
		app := &App{analyticsDays: 7, analyticsLevel: "all", analytics: sanitizedAnalyticsDashboard()}
		tester := ui.NewTesterWith(app.renderAnalytics, 980, 850, ui.TesterOptions{Preferences: prefs})
		tester.Advance(500 * time.Millisecond)
		if tester.FramePending() {
			t.Fatal("chart entry must stop after 280ms")
		}
		label := "2026-11-25 · 会话 3 · 估算成本 $0.05 · P0 命中 1"
		if err := tester.Click(label); err != nil {
			t.Fatal(err)
		}
		tester.Advance(500 * time.Millisecond)
		if !tester.HasText("2026-11-25 · 会话 3 · 成本 $0.05 · P0 命中 1") || tester.FramePending() {
			t.Fatal("hover/click chart focus must show evidence and then remain idle")
		}
	}
}

func TestAuditOpticalEmptyAnalyticsKeepsActionsCompact(t *testing.T) {
	app := &App{analytics: &store.AnalyticsDashboard{}, analyticsDays: 7}
	tester := ui.NewTester(app.renderAnalytics, 980, 750)
	for _, label := range []string{"当前范围内暂无会话", "查看全部项目和时间", "前往索引维护 →"} {
		assertNativeControlWithinWindow(t, tester, label, 980, 750)
	}
	if tester.HasText("验证闭环率") || tester.HasText("安全认证") {
		t.Fatal("empty artwork must not invent data or safety guarantees")
	}
}

func TestAuditOpticalDialogEntranceIsFiniteAndAccessible(t *testing.T) {
	for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true}} {
		app := &App{commandOpen: true}
		tester := ui.NewTesterWith(app.commandPalette, 760, 620, ui.TesterOptions{Preferences: prefs})
		tester.Advance(350 * time.Millisecond)
		if tester.FramePending() {
			t.Fatal("native dialog entry must not keep scheduling animation frames")
		}
		assertNativeControlWithinWindow(t, tester, "搜索命令", 760, 620)
		tester.Key(0, ui.KeyEscape)
		tester.Advance(350 * time.Millisecond)
		if app.commandOpen || tester.FramePending() {
			t.Fatal("Escape must restore the idle workbench")
		}
	}
}

func TestAuditOpticalAppearanceUsesNativeThemeGlyphs(t *testing.T) {
	app := sanitizedSettingsApp()
	app.settingsPage = settingsAppearance
	tester := ui.NewTester(app.renderSettings, 980, 850)
	for _, label := range []string{"浅色", "深色", "跟随系统", "界面外观", "应用更新", "本地数据边界"} {
		assertNativeControlWithinWindow(t, tester, label, 980, 850)
	}
	if strings.ContainsAny(strings.Join(tester.Texts(), ""), "☀◐◉") {
		t.Fatal("theme controls must use vector icons rather than decorative Unicode")
	}
}
