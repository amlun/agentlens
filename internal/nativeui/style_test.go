package nativeui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func TestWorkbenchThemeTokens(t *testing.T) {
	for _, tc := range []struct {
		dark       bool
		bg, accent string
	}{{false, "#EDF4F1", "#326C63"}, {true, "#0E1B18", "#A2D0BC"}} {
		theme := workbenchTheme(tc.dark, ui.Preferences{})
		if theme.Background != ui.Hex(tc.bg) || theme.Accent != ui.Hex(tc.accent) {
			t.Fatalf("theme does not match Optical Workbench tokens: %+v", theme)
		}
		if theme.FontSize != 14 || theme.Radius != 10 {
			t.Fatalf("unexpected native typography/shape: %+v", theme)
		}
	}
}

func TestWorkbenchHoverInkContrast(t *testing.T) {
	for _, dark := range []bool{false, true} {
		theme := workbenchTheme(dark, ui.Preferences{})
		if ratio := designColorContrast(theme.Text, theme.SurfaceHover); ratio < 4.5 {
			t.Errorf("dark=%v hover text contrast %.2f below 4.5", dark, ratio)
		}
	}
}

func TestWorkbenchUIFontIsBundledAndSelected(t *testing.T) {
	theme := workbenchTheme(false, ui.Preferences{})
	if theme.Font != workbenchUIFontFamily {
		t.Fatalf("theme font = %q, want %q", theme.Font, workbenchUIFontFamily)
	}
	for _, family := range ui.FontFamilies() {
		if family.Name == workbenchUIFontFamily && family.Registered {
			return
		}
	}
	t.Fatalf("bundled UI font %q was not registered", workbenchUIFontFamily)
}

func TestWorkbenchToolbarRespectsNativeControls(t *testing.T) {
	app := &App{showSessions: true, showInspector: true, leftWidth: 272, centerWidth: 620, listFilter: "all", timelineFilter: "all"}
	tester := ui.NewTester(app.viewContent, 980, 640)
	tester.SetTitleBar(ui.TitleBar{Left: 80, Right: 0, Bottom: 44})
	if brand, ok := tester.Find("AgentLens"); ok {
		t.Fatalf("title bar should no longer show the product name: %+v", brand)
	}
	if err := tester.Click("隐藏会话 ⌘B"); err != nil {
		t.Fatal(err)
	}
	if app.showSessions {
		t.Fatal("icon toolbar did not toggle session library")
	}
	if err := tester.Click("搜索会话与命令 ⌘K"); err != nil {
		t.Fatal(err)
	}
	if !app.commandOpen {
		t.Fatal("search icon did not open command palette")
	}
}

func TestWorkbenchToolbarCentersInExpandedTitleBarBand(t *testing.T) {
	for _, height := range []float32{0, 38, 44, 48, 52} {
		a := screenshotApp()
		tester := ui.NewTester(a.viewContent, 980, 640)
		tester.SetTitleBar(ui.TitleBar{Height: height, Left: 80, Bottom: height/2 + 6})
		wantHeight := max(float32(workbenchTitleBarHeight), height)
		pane, ok := tester.Find("会话导航")
		if !ok || absf(pane.Y-wantHeight-1) > .5 {
			t.Fatalf("session pane must start below the %.0f-point title bar and divider: %+v", wantHeight, pane)
		}
		for _, label := range []string{"隐藏会话 ⌘B", "监控", "统计与审计", "搜索会话与命令 ⌘K", "隐藏检查器 ⌘I"} {
			r, ok := tester.Find(label)
			if !ok || absf(r.Y+r.H/2-wantHeight/2) > .5 || r.Y < 5 || r.Y+r.H > wantHeight-5 {
				t.Fatalf("%s is not centered with clearance in the %.0f-point title bar: %+v", label, wantHeight, r)
			}
		}
		calmSnapshot(t, tester, fmt.Sprintf("toolbar-native-%.0f", height))
	}
}

func TestWorkbenchNavigationUsesSelectionSurface(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := screenshotApp()
		var theme *ui.Theme
		tester := ui.NewTester(func(c *ui.Context) {
			theme = workbenchTheme(dark, c.Preferences())
			c.SetTheme(theme)
			a.header(c)
		}, 980, 100)
		tester.Move(979, 99)
		tester.Advance(time.Second)
		selected, ok := tester.Find("监控")
		if !ok {
			t.Fatal("missing active navigation tab")
		}
		pixel := func(r ui.Rect) ui.Color {
			rr, g, b, aa := tester.Image().At(int(r.X+r.W/2), int(r.Y+r.H-3)).RGBA()
			return ui.Color{R: uint8(rr >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(aa >> 8)}
		}
		if got := pixel(selected); got != theme.Selection {
			t.Fatalf("dark=%v active tab background = %+v, want %+v", dark, got, theme.Selection)
		}
		other, ok := tester.Find("统计与审计")
		if !ok {
			t.Fatal("missing inactive navigation tab")
		}
		tester.Move(other.X+other.W/2, other.Y+other.H-3)
		tester.Advance(time.Second)
		if pixel(selected) != theme.Selection || pixel(other) != theme.SurfaceHover {
			t.Fatalf("dark=%v navigation hover lost distinct selection", dark)
		}
		for _, surface := range []ui.Color{pixel(selected), pixel(other)} {
			if ratio := designColorContrast(theme.Text, surface); ratio < 4.5 {
				t.Errorf("dark=%v navigation text contrast %.2f below 4.5", dark, ratio)
			}
		}
	}
}

// screenshotApp uses only constructed examples. It never initializes bindings,
// opens a user's index, reads session logs, or contacts an external service.
func screenshotApp() *App {
	now := time.Date(2026, 11, 28, 10, 54, 0, 0, time.UTC)
	summary := bindings.SessionSummary{ID: "demo-001", Agent: "Codex", Path: "/demo/logs/session-001.jsonl", CWD: "/demo/projects/atlas", Version: "示例", Objective: "为项目添加配置校验并补充测试", Activity: "completed", Size: 148 * 1024, UpdatedAt: now.Add(-12 * time.Minute).Format(time.RFC3339), EstimatedCostUSD: .042, IndexStatus: "ready"}
	zero := int64(0)
	events := []bindings.Event{
		{ID: "demo-request", TurnID: "demo-turn", Type: "user", Text: "为配置加载增加输入校验，保持已有行为，并补充单元测试。", Sequence: 1, Line: 12},
		{ID: "demo-read", TurnID: "demo-turn", Type: "tool", Sequence: 2, Line: 18, Tool: &bindings.Tool{Name: "read_file", Category: "explore", Input: "internal/config/load.go", State: "succeeded", Output: "读取配置加载实现与现有错误处理。", Paths: []bindings.PathTouch{{Path: "internal/config/load.go", Direction: "read"}}}},
		{ID: "demo-edit", TurnID: "demo-turn", Type: "tool", Sequence: 3, Line: 24, Tool: &bindings.Tool{Name: "apply_patch", Category: "mutate", Input: "在 LoadConfig 中增加空字段校验，补充 table-driven tests。", State: "succeeded", Output: "Updated 2 files", Paths: []bindings.PathTouch{{Path: "internal/config/load.go", Direction: "write"}, {Path: "internal/config/load_test.go", Direction: "write"}}}},
		{ID: "demo-test", TurnID: "demo-turn", Type: "tool", Sequence: 4, Line: 30, Time: "2026-11-28T10:42:00Z", Tool: &bindings.Tool{Name: "exec", Category: "verify", CallID: "demo-call-004", Input: "go test ./internal/config/...", State: "succeeded", StateEvidence: "观察到进程退出码 0", Output: "ok  example.test/atlas/internal/config  0.018s", ResultLine: 31, Outcome: &bindings.ToolOutcome{Kind: "command", State: "succeeded", Complete: true, ExitCode: &zero}}, RawLine: `{"type":"tool_call","call_id":"demo-call-004","command":"go test ./internal/config/..."}`, ResultRawLine: `{"type":"command_result","call_id":"demo-call-004","exit_code":0}`},
		{ID: "demo-reply", TurnID: "demo-turn", Type: "assistant", Sequence: 5, Line: 36, Text: "配置校验与测试已补充。已观察到配置包测试通过；未运行其他包的验证。"},
	}
	for index := range events {
		events[index].Time = now.Add(time.Duration(index-4) * time.Minute).Format(time.RFC3339)
	}
	files := []bindings.FileImpact{{Path: "internal/config/load.go", Reads: 1, Writes: 1, LastEventID: "demo-edit", LastLine: 24}, {Path: "internal/config/load_test.go", Writes: 1, LastEventID: "demo-edit", LastLine: 24}}
	session := &bindings.SessionView{Summary: summary, Usage: bindings.Usage{Input: 12800, CachedInput: 8400, Output: 2100, Basis: "日志记录"}, Coverage: bindings.Coverage{Records: 36}, Current: "demo-turn", Turns: []bindings.Turn{{ID: "demo-turn", Model: "示例模型", Status: "completed", Objective: summary.Objective, Tools: 3, Paths: 2, FirstEventID: "demo-request", Phases: bindings.PhaseCounts{Explore: 1, Mutate: 1, Verify: 1}}}, Digest: bindings.SessionDigest{Objective: summary.Objective, TotalTools: 3, FilesModified: 2, FilesRead: 1, VerifyRuns: 1, VerifyPassed: 1, Phases: bindings.PhaseCounts{Explore: 1, Mutate: 1, Verify: 1}, Files: files}, Risk: guardrails.Evaluation{RiskLevel: "none", Cost: guardrails.CostEstimate{TotalUSD: .042, CacheHitRatio: .66, PricingNote: "仅为合成示例，不代表实际账单"}}}
	app := &App{timelinePaused: true, theme: "light", listFilter: "all", timelineFilter: "all", selected: summary.Path, session: session, events: events, selectedID: "demo-test", detail: &events[3], inspectorTab: inspectorEvent, showSessions: true, showInspector: true, leftWidth: 272, analyticsDays: 7, analyticsLevel: "all", ruleEnabled: "all", collapsedProjects: map[string]bool{}, revealedProjects: map[string]bool{}, expandedClusters: map[string]bool{}}
	objectives := []string{summary.Objective, "修复解析器的边界条件", "整理 CLI 帮助与用法", "为索引增量更新增加测试", "检查重复操作的提示依据", "优化日志读取的内存占用"}
	for i, objective := range objectives {
		item := summary
		item.ID, item.Path, item.Objective = fmt.Sprintf("demo-%03d", i+1), fmt.Sprintf("/demo/logs/session-%03d.jsonl", i+1), objective
		item.UpdatedAt = now.Add(-time.Duration(12+i*90) * time.Minute).Format(time.RFC3339)
		if i >= 3 {
			item.CWD = "/demo/projects/harbor"
		}
		if i == 4 {
			item.RiskLevel, item.FindingCount = "p1", 2
		}
		app.sessions = append(app.sessions, item)
	}
	app.analytics = &store.AnalyticsDashboard{TotalSessions: 24, ReadySessions: 23, PartialSessions: 1, MutatingSessions: 18, VerifiedSessions: 15, VerificationRate: .833, TotalInputTokens: 240800, TotalCachedTokens: 164000, TotalOutputTokens: 38600, CacheHitRatio: .681, EstimatedCostUSD: 1.24, CacheSavedUSD: .37, P1Sessions: 2, UnresolvedFailures: 1, Projects: []store.ProjectOption{{Project: "atlas", CWD: "/demo/projects/atlas", Sessions: 16}, {Project: "harbor", CWD: "/demo/projects/harbor", Sessions: 8}}, Daily: []store.DailyBucket{{Date: "2026-11-22", Sessions: 2, CostUSD: .09}, {Date: "2026-11-23", Sessions: 4, CostUSD: .17, Findings: 1}, {Date: "2026-11-24", Sessions: 3, CostUSD: .14}, {Date: "2026-11-25", Sessions: 5, CostUSD: .28, Findings: 2}, {Date: "2026-11-26", Sessions: 2, CostUSD: .11}, {Date: "2026-11-27", Sessions: 3, CostUSD: .19}, {Date: "2026-11-28", Sessions: 5, CostUSD: .26}}, Hotspots: []store.HotspotFile{{Path: "internal/config/load.go", Project: "atlas", TotalWrites: 8, TotalReads: 15, SessionsTouched: 5}, {Path: "internal/config/load_test.go", Project: "atlas", TotalWrites: 6, TotalReads: 9, SessionsTouched: 4}}, Findings: []store.AuditFindingRow{{Severity: "p1", Title: "连续重复调用", Message: "同一输入的多次调用需回查上下文。", Project: "harbor", Count: 2}}}
	app.rules = []guardrails.Rule{{ID: "demo-sensitive", Name: "敏感路径触碰", Description: "触碰配置与凭据路径时提供可回查提示。", Category: "security", Severity: "p0", Enabled: true, BuiltIn: true}, {ID: "demo-command", Name: "高影响命令", Description: "对可能造成较大影响的命令保留审查依据。", Category: "security", Severity: "p0", Enabled: true, BuiltIn: true}, {ID: "demo-repeat", Name: "连续重复操作", Description: "重复调用达到阈值时提示核对执行过程。", Category: "quality", Severity: "p1", Enabled: true, BuiltIn: true, Threshold: 3, ThresholdUnit: "次数"}, {ID: "demo-verify", Name: "变更后缺少验证", Description: "变更记录之后未观察到验证通过时给出提示。", Category: "quality", Severity: "p1", Enabled: true, BuiltIn: true}, {ID: "demo-budget", Name: "会话费用预算", Description: "估算费用超过预算时提示关注。不是账单。", Category: "cost", Severity: "p2", Enabled: true, BuiltIn: true, Threshold: 2, ThresholdUnit: "USD"}}
	app.status = &store.Status{DBPath: "/demo/AgentLens/index.db", IndexedSessions: 24, TotalFindings: 3, FileSize: 2 * 1024 * 1024}
	return app
}

// cursorWebsiteScreenshotApp keeps public screenshots synthetic while showing
// Cursor's actual evidence boundary: tool requests without recorded results.
func cursorWebsiteScreenshotApp() *App {
	app := screenshotApp()
	app.session.Summary.Agent = "Cursor"
	app.session.Summary.CWD = ""
	app.session.Summary.Version = ""
	app.session.Summary.EstimatedCostUSD = 0
	app.session.Usage = bindings.Usage{}
	app.session.Turns[0].Model = ""
	app.session.Digest.VerifyPassed = 0
	for i := range app.sessions {
		switch i {
		case 0:
			app.sessions[i].Agent = "Cursor"
			app.sessions[i].CWD = ""
		case 1:
			app.sessions[i].Agent = "Claude Code"
		case 2:
			app.sessions[i].Agent = "Codex"
		}
	}
	for i := range app.events {
		event := &app.events[i]
		event.Agent = "cursor"
		event.ResultRawLine = ""
		if event.Tool == nil {
			continue
		}
		event.Tool.State = "unknown"
		event.Tool.StateEvidence = "Cursor transcript records the request only"
		event.Tool.Output = ""
		event.Tool.Outcome = nil
		event.Tool.ResultLine = 0
	}
	return app
}

// AGENTLENS_SCREENSHOT_DIR opts into exporting the exact native views used by
// the website. Ordinary tests never write repository assets.
func TestExportNativeScreenshots(t *testing.T) {
	dir := os.Getenv("AGENTLENS_SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set AGENTLENS_SCREENSHOT_DIR to export synthetic native screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, page := range []struct {
		name string
		view int
	}{{"monitor", viewMonitor}, {"analytics", viewAnalytics}, {"settings", viewSettings}} {
		for _, theme := range []string{"light", "dark"} {
			app := screenshotApp()
			if page.view == viewMonitor {
				app = cursorWebsiteScreenshotApp()
			}
			app.view, app.theme, app.settingsPage = page.view, theme, settingsRules
			if page.view == viewMonitor {
				app.inspectorTab = inspectorOverview
				// Show every lifecycle state the sidebar can render.
				app.sessions[1].Activity, app.sessions[5].Activity = "running", "aborted"
			}
			tester := ui.NewTester(app.viewContent, 1440, 900)
			tester.Advance(time.Second)
			path := filepath.Join(dir, page.name+"-"+theme+".png")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, tester.Image())
			closeErr := file.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
		}
	}
}

func TestWorkbenchReportPreservesPageAndIsolatesShortcuts(t *testing.T) {
	app := screenshotApp()
	app.view = viewAnalytics
	app.report = reportPreviewState{Open: true, Loading: true, Scope: "project", ReturnView: viewAnalytics}
	tester := ui.NewTester(app.viewContent, 1440, 900)
	if !tester.HasText("每日活动") {
		t.Fatal("report overlay replaced the underlying analytics page")
	}
	tester.Key(ui.Cmd, ui.Key1)
	if app.view != viewAnalytics {
		t.Fatal("a modal report allowed a background page navigation shortcut")
	}
	tester.Key(0, ui.KeyEscape)
	if app.report.Open || !tester.HasText("每日活动") {
		t.Fatal("closing the report did not restore its underlying page")
	}
}

func TestWorkbenchCommandShortcutWhileSearchHasFocus(t *testing.T) {
	app := screenshotApp()
	app.commandOpen = true
	tester := ui.NewTester(app.viewContent, 1440, 900)
	tester.Type("配置")
	tester.Key(ui.Cmd, ui.KeyK)
	if app.commandOpen {
		t.Fatal("Cmd+K did not close the command palette while search had focus")
	}
}
