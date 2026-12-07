package nativeui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/egoist/mygo/ui"
)

// Entirely synthetic. The loaded events intentionally disagree with the full
// session's counts; neither production logs nor screenshot fixtures are read.
func inspectorOverviewFixture() *App {
	session := &bindings.SessionView{
		Summary: bindings.SessionSummary{ID: "overview-synthetic", Activity: "ended", Evidence: "task_complete", Freshness: "fresh"},
		Usage:   bindings.Usage{Input: 120, Output: 30, CachedInput: 100, CacheWrite: 6, Reasoning: 8, Basis: "synthetic_snapshot"},
		Turns: []bindings.Turn{
			{ID: "turn-old", FirstEventID: "first-old", Objective: "合成早期任务目标", Tools: 700, Status: "completed", Model: "synthetic-model", StartedAt: "2026-01-01T00:00:00Z", EndedAt: "2026-01-01T00:01:00Z"},
			{ID: "turn-new", FirstEventID: "first-new", Objective: "合成后续任务目标", Tools: 41, Status: "aborted", Failed: 4},
		},
		Digest: bindings.SessionDigest{
			Objective: "核对合成会话的验证与用量", TotalTools: 741, VerifyRuns: 8, VerifyPassed: 6,
			FilesRead: 19, FilesModified: 7, UnresolvedFailures: 4, ResolvedFailures: 11, MutatedAfterVerify: true,
			Phases:         bindings.PhaseCounts{Explore: 700, Mutate: 24, Verify: 8, Git: 3, Other: 6},
			FilesTruncated: true, FailuresTruncated: true,
			Files: []bindings.FileImpact{{Path: "synthetic/deep/path/config.go", Reads: 5, Writes: 2, Deletes: 1, LastEventID: "file-event", LastLine: 82}},
			Failures: []bindings.FailureDiagnostic{
				{EventID: "failed-event", Command: "synthetic test --check", Evidence: "synthetic failure\n  original indentation", Line: 81},
				{EventID: "recovered-event", ToolName: "synthetic-runner", Resolved: true, ResolvedByEventID: "recovery-event", Line: 83, ResolvedLine: 85},
			},
		},
		Risk: guardrails.Evaluation{Cost: guardrails.CostEstimate{TotalUSD: .0034, PricingNote: "合成参考费率，不代表实际账单"}},
	}
	return &App{
		theme: "light", session: session,
		events: []bindings.Event{
			{ID: "first-old", TurnID: "turn-old", Type: "user"},
			{ID: "first-new", TurnID: "turn-new", Type: "user"},
			{ID: "file-event", TurnID: "turn-new", Type: "tool"},
			{ID: "failed-event", TurnID: "turn-new", Type: "tool"},
			{ID: "recovered-event", TurnID: "turn-new", Type: "tool"},
			{ID: "recovery-event", TurnID: "turn-new", Type: "tool"},
		},
	}
}

func inspectorOverviewTester(app *App, width, height int, prefs ui.Preferences) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		ui.Column(c).Fill().Background(designPalette(c).Sidebar).Children(func() {
			ui.Scroll(c.Key("overview-test-scroll")).Label("总览测试阅读区").Fill().MinWidth(0).Padding(12).Children(func() {
				app.renderInspectorOverview(c, app.session)
			})
		})
	}, width, height, ui.TesterOptions{Preferences: prefs})
}

// Real input through the sole parent scroll; a label merely existing below the
// viewport is not sufficient evidence that a user can reach a disclosure.
func inspectorOverviewClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	for attempt := 0; attempt < 50; attempt++ {
		if err := tt.Click(label); err == nil {
			return
		}
		area, ok := tt.Find("总览测试阅读区")
		if !ok {
			t.Fatal("missing parent reading scroll")
		}
		dy := float32(100)
		if target, ok := tt.Find(label); ok && target.Y < area.Y+area.H/2 {
			dy = -100
		}
		tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, dy)
		tt.Advance(100 * time.Millisecond)
	}
	t.Fatalf("cannot reach %q: %q", label, tt.Texts())
}

func inspectorOverviewRequireText(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		if !tt.HasText(label) {
			t.Errorf("missing %q: %q", label, tt.Texts())
		}
	}
}

func TestInspectorOverviewFullSessionFactsAndDisclosure(t *testing.T) {
	app := inspectorOverviewFixture()
	app.events = app.events[:1] // Loaded window is not a full-session denominator.
	before, _ := json.Marshal(app.session)
	tt := inspectorOverviewTester(app, 360, 800, ui.Preferences{ReduceMotion: true})
	inspectorOverviewRequireText(t, tt, "核对合成会话的验证与用量", "生命周期 · 已结束", "验证通过率", "75%", "6 / 8 次通过", "Token 总量", "150", "输入 + 输出", "任务 2", "工具 741", "读文件 19", "改文件 7", "变更后未验证", "未恢复失败 4 · 已恢复失败 11")
	for _, hidden := range []string{"synthetic_snapshot", "缓存 / 输入", "合成参考费率", "synthetic/deep/path/config.go", "synthetic test --check", "合成早期任务目标", "700 次", "工具成功率"} {
		if tt.HasText(hidden) {
			t.Errorf("default overview disclosed/invented %q", hidden)
		}
	}
	inspectorOverviewClick(t, tt, "用量与口径")
	inspectorOverviewRequireText(t, tt, "输入 120 · 输出 30", "输入 80% · 输出 20%", "缓存输入 100 · 已含在输入中，不重复计入 Token", "缓存 / 输入 83%", "缓存写入 6 · 推理 8 · 不额外叠加到 Token 总量", "估算费用 $0.0034 · 非账单", "合成参考费率，不代表实际账单")
	inspectorOverviewClick(t, tt, "执行分布")
	inspectorOverviewRequireText(t, tt, "700 次", "24 次", "8 次", "3 次", "6 次", "按命令与工具名分类，不代表执行结果")
	inspectorOverviewClick(t, tt, "文件影响")
	inspectorOverviewRequireText(t, tt, "synthetic/deep/path/config.go", "读 5 · 写 2 · 删 1", "文件明细已截断；读 / 改文件计数仍来自完整会话")
	inspectorOverviewClick(t, tt, "任务记录")
	inspectorOverviewRequireText(t, tt, "合成早期任务目标", "合成后续任务目标", "T2 · 已中止 · 41 工具", "开始 · "+monitorListTimestamp(app.session.Turns[0].StartedAt), "结束 · "+monitorListTimestamp(app.session.Turns[0].EndedAt))
	inspectorOverviewClick(t, tt, "未恢复失败 4 · 已恢复失败 11")
	inspectorOverviewRequireText(t, tt, "未恢复 · 未观察到后续通过", "已恢复 · 后续有通过证据", "失败明细已截断；未恢复 / 已恢复计数仍来自完整会话")
	after, _ := json.Marshal(app.session)
	if string(before) != string(after) {
		t.Fatal("render/disclosure modified complete session DTO")
	}
	tt.Advance(time.Second)
	if tt.FramePending() {
		t.Fatal("overview disclosures must settle to idle")
	}
}

func TestInspectorOverviewMissingAndRecordedZero(t *testing.T) {
	app := &App{session: &bindings.SessionView{Summary: bindings.SessionSummary{Freshness: "fresh"}}}
	tt := inspectorOverviewTester(app, 280, 700, ui.Preferences{ReduceMotion: true})
	inspectorOverviewRequireText(t, tt, "未记录初始用户请求", "生命周期 · 状态未知", "未验证", "用量未记录", "未记录文件变更", "未恢复失败 0 · 已恢复失败 0")
	for _, invented := range []string{"100%", "进行中", "$0.0000", "耗时", "安全", "工具成功率"} {
		if tt.HasText(invented) {
			t.Fatalf("missing session invented %q", invented)
		}
	}
	metrics := inspectorSummaryMetrics(app.session)
	if metrics[0].Value != "—" || metrics[1].Value != "—" {
		t.Fatalf("unknown values = %+v", metrics)
	}
	inspectorOverviewClick(t, tt, "用量与口径")
	inspectorOverviewRequireText(t, tt, "用量未记录 · Token 与估算费用均为 —")
	app.session.Usage.Basis = "synthetic_zero_snapshot"
	tt.Frame()
	if inspectorSummaryMetrics(app.session)[1].Value != "0" {
		t.Fatal("recorded zero usage must remain distinguishable from missing")
	}
	inspectorOverviewRequireText(t, tt, "输入 0 · 输出 0", "缓存 / 输入 — · 无输入分母", "估算费用 — · 非账单")
	if tt.HasText("NaN") || tt.HasText("Inf") || tt.HasText("缓存 / 输入 100%") {
		t.Fatal("zero denominator produced a cache ratio")
	}
	app.session.Risk.Cost.PricingNote = "synthetic_reference_rates"
	tt.Frame()
	inspectorOverviewRequireText(t, tt, "估算费用 $0.0000 · 非账单")
}

func TestInspectorOverviewVerificationStates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		digest bindings.SessionDigest
		want   string
	}{
		{"no-changes", bindings.SessionDigest{}, "未记录文件变更"},
		{"no-runs", bindings.SessionDigest{FilesModified: 1}, "改动未验证 · 未记录验证调用"},
		{"no-passes", bindings.SessionDigest{FilesModified: 1, VerifyRuns: 2}, "改动未见通过验证"},
		{"later-mutation", bindings.SessionDigest{FilesModified: 1, VerifyRuns: 2, VerifyPassed: 1, MutatedAfterVerify: true}, "变更后未验证 · 通过验证后仍有改动"},
		{"past-pass", bindings.SessionDigest{FilesModified: 1, VerifyRuns: 2, VerifyPassed: 1}, "未见验证通过后新增变更"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := &App{session: &bindings.SessionView{Digest: tc.digest}}
			tt := inspectorOverviewTester(app, 340, 700, ui.Preferences{ReduceMotion: true})
			inspectorOverviewRequireText(t, tt, tc.want)
			if tt.HasText("任务完成") || tt.HasText("全部成功") || tt.HasText("安全") {
				t.Fatal("verification state was turned into a task/safety claim")
			}
		})
	}
	for _, status := range []string{"partial", "failed"} {
		app := &App{session: &bindings.SessionView{Summary: bindings.SessionSummary{IndexStatus: status}}}
		tt := inspectorOverviewTester(app, 340, 700, ui.Preferences{})
		inspectorOverviewRequireText(t, tt, "部分解析 · 统计仅覆盖已识别的会话证据")
	}
}

func TestInspectorOverviewVerbatimObjectiveAndFailureCopy(t *testing.T) {
	app := inspectorOverviewFixture()
	objective := "  synthetic original\n\n" + strings.Repeat("合成目标。", 45) + "\n  SYNTHETIC_OBJECTIVE_TAIL  "
	app.session.Digest.Objective = objective
	before, _ := json.Marshal(app.session)
	tt := inspectorOverviewTester(app, 280, 520, ui.Preferences{ReduceMotion: true})
	if tt.HasText("SYNTHETIC_OBJECTIVE_TAIL") {
		t.Fatal("long objective should initially be compact")
	}
	inspectorOverviewClick(t, tt, "复制任务目标")
	if tt.Clipboard() != objective {
		t.Fatal("task goal copy normalized or clipped DTO text")
	}
	inspectorOverviewClick(t, tt, "展开任务目标")
	inspectorOverviewRequireText(t, tt, "SYNTHETIC_OBJECTIVE_TAIL")
	inspectorOverviewClick(t, tt, "收起任务目标")
	inspectorOverviewClick(t, tt, "未恢复失败 4 · 已恢复失败 11")
	inspectorOverviewClick(t, tt, "复制失败证据")
	if tt.Clipboard() != app.session.Digest.Failures[0].Evidence {
		t.Fatal("failure evidence copy modified original whitespace")
	}
	inspectorOverviewClick(t, tt, "复制失败命令")
	if tt.Clipboard() != app.session.Digest.Failures[0].Command {
		t.Fatal("failure command copy changed DTO command")
	}
	after, _ := json.Marshal(app.session)
	if string(before) != string(after) {
		t.Fatal("original DTO changed during copying")
	}
}

func TestInspectorOverviewEvidenceAndTurnJumps(t *testing.T) {
	for _, tc := range []struct {
		section, label, want string
	}{
		{"文件影响", "定位文件证据 · synthetic/deep/path/config.go", "file-event"},
		{"任务记录", "定位任务 T1", "first-old"},
		{"未恢复失败 4 · 已恢复失败 11", "定位失败证据 · 第 81 行", "failed-event"},
		{"未恢复失败 4 · 已恢复失败 11", "定位恢复证据 · 第 85 行", "recovery-event"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			app := inspectorOverviewFixture()
			tt := inspectorOverviewTester(app, 280, 560, ui.Preferences{ReduceMotion: true})
			inspectorOverviewClick(t, tt, tc.section)
			inspectorOverviewClick(t, tt, tc.label)
			if app.selectedID != tc.want || app.detail == nil || app.detail.ID != tc.want || !app.timelinePaused {
				t.Fatalf("wrong evidence jump: selected=%q detail=%+v paused=%t", app.selectedID, app.detail, app.timelinePaused)
			}
		})
	}
}

func TestInspectorOverviewShowsSelectedTurnReviewAndJumpsToEvidence(t *testing.T) {
	for _, width := range []int{240, 280, 360} {
		t.Run(fmt.Sprintf("width-%d", width), func(t *testing.T) {
			app := inspectorOverviewFixture()
			app.session.Current = "turn-new"
			app.session.Turns[0].Review = bindings.TurnReview{
				Status: "verified", Summary: "早期任务有验证证据",
				Checks: []bindings.TurnReviewCheck{{ID: "verification", Status: "verified", Title: "验证", Detail: "早期任务验证通过"}},
			}
			app.session.Turns[1].Review = bindings.TurnReview{
				MessageCount: 3, Status: "missing_evidence", Summary: "任务修改后缺少验证结果",
				Checks: []bindings.TurnReviewCheck{{
					ID: "verification", Status: "missing_evidence", Title: "验证", Detail: "修改后没有明确成功的验证", EvidenceCount: 4,
					Evidence: []bindings.TurnReviewEvidence{{EventID: "file-event", Line: 82}},
				}},
			}
			tt := inspectorOverviewTester(app, width, 760, ui.Preferences{ReduceMotion: true})
			inspectorOverviewRequireText(t, tt, "当前任务审查", "T2 · 3 条消息", "缺少证据", "任务修改后缺少验证结果", "修改后没有明确成功的验证", "另有 3 条相关证据")
			if tt.HasText("早期任务有验证证据") {
				t.Fatal("overview showed a different Turn's review")
			}
			inspectorOverviewClick(t, tt, "查看证据 · 第 82 行")
			if app.selectedID != "file-event" || app.detail == nil || app.detail.ID != "file-event" {
				t.Fatalf("review evidence did not navigate to its source: selected=%q detail=%+v", app.selectedID, app.detail)
			}

			previous := inspectorOverviewFixture()
			previous.session.Current = "turn-new"
			previous.session.Turns[0].Review = bindings.TurnReview{Status: "verified", Summary: "选中旧任务的审查结果"}
			previous.session.Turns[1].Review = bindings.TurnReview{Status: "failed", Summary: "最新任务的审查结果"}
			previous.selectedID = "first-old"
			previous.detail = &previous.events[0]
			previousTester := inspectorOverviewTester(previous, width, 760, ui.Preferences{ReduceMotion: true})
			inspectorOverviewRequireText(t, previousTester, "T1", "已验证", "选中旧任务的审查结果")
			if previousTester.HasText("最新任务的审查结果") {
				t.Fatal("selected historical Turn showed the latest Turn's review")
			}
		})
	}
}

func TestInspectorOverviewThemesWidthsPreferencesAndFiniteFrames(t *testing.T) {
	for _, width := range []int{240, 280, 360, 460} {
		for _, theme := range []string{"light", "dark"} {
			for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}} {
				t.Run(fmt.Sprintf("%d/%s/reduce=%t/contrast=%t", width, theme, prefs.ReduceMotion, prefs.HighContrast), func(t *testing.T) {
					app := inspectorOverviewFixture()
					app.theme = theme
					tt := inspectorOverviewTester(app, width, 1040, prefs)
					for _, label := range []string{"任务目标", "验证通过率", "Token 总量", "75%", "150", "工具 741", "变更后未验证 · 通过验证后仍有改动", "用量与口径", "执行分布", "文件影响", "任务记录"} {
						r, ok := tt.Find(label)
						if !ok || r.W <= 0 || r.X < -.5 || r.X+r.W > float32(width)+.5 {
							t.Fatalf("%q overflows width %d: %+v", label, width, r)
						}
					}
					tt.Advance(time.Second)
					if tt.FramePending() {
						t.Fatal("idle overview kept requesting frames")
					}
					inspectorOverviewClick(t, tt, "用量与口径")
					inspectorOverviewClick(t, tt, "文件影响")
					for _, label := range []string{"输入 120 · 输出 30", "缓存输入 100 · 已含在输入中，不重复计入 Token", "估算费用 $0.0034 · 非账单", "定位文件证据 · synthetic/deep/path/config.go"} {
						r, ok := tt.Find(label)
						if !ok || r.W <= 0 || r.X < -.5 || r.X+r.W > float32(width)+.5 {
							t.Fatalf("disclosed %q overflows width %d: %+v", label, width, r)
						}
					}
					app.session.Usage.Output = 31
					tt.Frame()
					inspectorOverviewRequireText(t, tt, "151", "输入 120 · 输出 31")
					tt.Advance(time.Second)
					if tt.FramePending() {
						t.Fatal("updated/disclosed overview failed to become idle")
					}
				})
			}
		}
	}
}

func TestInspectorOverviewDisclosureScopedToSession(t *testing.T) {
	app := inspectorOverviewFixture()
	tt := inspectorOverviewTester(app, 340, 720, ui.Preferences{ReduceMotion: true})
	inspectorOverviewClick(t, tt, "用量与口径")
	inspectorOverviewRequireText(t, tt, "synthetic_snapshot")
	app.session.Summary.ID = "another-synthetic-session"
	tt.Frame()
	if tt.HasText("synthetic_snapshot") {
		t.Fatal("a new session inherited the previous session's disclosure")
	}
	app.session = nil
	tt.Frame()
	inspectorOverviewRequireText(t, tt, "选择会话查看总览")
}
