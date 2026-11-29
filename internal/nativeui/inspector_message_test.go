package nativeui

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// All evidence is invented in memory. No backend, native window, logs or local
// session discovery are needed to exercise this tab or its copy/navigation.
func messageInspectorSyntheticApp() *App {
	event := bindings.Event{
		ID: "synthetic-command", TurnID: "synthetic-turn", Type: "tool", Time: "2026-11-28T12:34:56+08:00", Sequence: 4, Line: 4, Record: "synthetic_call",
		Tool:    &bindings.Tool{Name: "exec", Input: `{"cmd":"/bin/zsh -lc 'go test ./synthetic'"}`, Output: "synthetic output\n  whitespace kept\nSYNTHETIC_RESULT_TAIL", State: "failed", StateEvidence: "观察到的状态：观察到 exit_code=1", CallID: "synthetic-call", ResultLine: 5, Paths: []bindings.PathTouch{{Path: "synthetic/demo.go", Direction: "read"}}},
		RawLine: ` {"synthetic":"call source"} `, ResultRawLine: ` {"synthetic":"paired result source"} `,
		EvidenceRawLines: []bindings.RawEvidenceLine{{Line: 6, RawLine: ` {"synthetic":"associated evidence"} `, Truncated: true}},
	}
	paired := bindings.Event{ID: "synthetic-result", Type: "tool", TurnID: event.TurnID, Line: 5, Tool: &bindings.Tool{CallID: "synthetic-call", Output: event.Tool.Output}}
	recovery := bindings.Event{ID: "synthetic-recovery", Type: "tool", TurnID: event.TurnID, Line: 9, Tool: &bindings.Tool{Name: "exec", Input: event.Tool.Input, Output: "synthetic retry passed", State: "succeeded", ResultLine: 10}}
	session := &bindings.SessionView{
		Summary: bindings.SessionSummary{ID: "synthetic-session", Path: "/synthetic/session.jsonl"},
		Usage:   bindings.Usage{Input: 99999, Output: 88888, Basis: "synthetic"},
		Turns:   []bindings.Turn{{ID: event.TurnID, Model: "synthetic-model", Tools: 2, FirstEventID: event.ID}},
		Digest:  bindings.SessionDigest{TotalTools: 999, VerifyRuns: 100, VerifyPassed: 75, Failures: []bindings.FailureDiagnostic{{EventID: event.ID, Evidence: "synthetic failure evidence", Line: 4, Resolved: true, ResolvedByEventID: recovery.ID, ResolvedLine: 9}}},
		Signals: []bindings.Signal{{ID: "synthetic-signal", Message: "synthetic association, not a fact", Evidence: []string{event.ID}}},
	}
	return &App{theme: "light", session: session, selected: session.Summary.Path, selectedID: event.ID, detail: &event, events: []bindings.Event{event, paired, recovery}}
}

func messageInspectorTester(app *App, width, height int, prefs ui.Preferences) *ui.Tester {
	return ui.NewTesterWith(func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		ui.Column(c).Fill().Background(designPalette(c).Sidebar).Children(func() {
			ui.Scroll(c.Key("synthetic-message-reading-" + app.selectedID)).Label("检查器阅读区").Fill().MinWidth(0).Padding(12).Children(func() {
				app.renderMessageInspector(c, app.session, app.selectedID, app.detail)
			})
		})
	}, width, height, ui.TesterOptions{Preferences: prefs})
}

func messageInspectorClick(t *testing.T, tt *ui.Tester, label string, width, height int) {
	t.Helper()
	for attempt := 0; attempt < 60; attempt++ {
		if err := tt.Click(label); err == nil {
			// Clipboard confirmation is a real overlay; wait out its finite
			// lifetime before probing another control or scrolling beneath it.
			tt.Move(0, 0)
			tt.Advance(5 * time.Second)
			return
		}
		area, ok := tt.Find("检查器阅读区")
		if !ok || area.W <= 0 || area.H <= 0 {
			t.Fatal("missing shell-owned reading area")
		}
		dy := float32(180)
		if target, ok := tt.Find(label); ok && target.Y <= area.Y+1 {
			dy = -180
		}
		tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, dy)
		tt.Advance(50 * time.Millisecond)
	}
	target, _ := tt.Find(label)
	t.Fatalf("message inspector control unreachable: %q (%+v)", label, target)
}

func messageInspectorAssertSingleScroll(t *testing.T, tt *ui.Tester) {
	t.Helper()
	count := 0
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleScroll {
			count++
			if node.Name != "检查器阅读区" {
				t.Errorf("nested reading scroll: %q", node.Name)
			}
		}
	}
	if count != 1 {
		t.Fatalf("message inspector has %d scrolls, want one shell-owned reading area", count)
	}
}

func TestMessageInspectorImmediateEvidenceAndOriginalCopy(t *testing.T) {
	app := messageInspectorSyntheticApp()
	before := *app.detail
	beforeTool := *before.Tool
	tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
	for _, want := range []string{eventTitle(before), "失败", before.Time, "#L4 · 序号 4 · T1 · synthetic-model", "go test ./synthetic", "SYNTHETIC_RESULT_TAIL", "观察到 exit_code=1", "来源原始证据"} {
		if !tt.HasText(want) {
			t.Errorf("immediate message detail missing %q", want)
		}
	}
	for _, unwanted := range []string{"查看消息详情", "收起消息详情", "会话概览", "验证通过率", "Token 总量", "工具调用 · 999", "观察到的状态：", before.RawLine, before.ResultRawLine, "synthetic failure evidence"} {
		if tt.HasText(unwanted) {
			t.Errorf("message tab exposes redundant summary or secondary evidence: %q", unwanted)
		}
	}
	for _, item := range []struct{ label, original string }{{"复制命令", before.Tool.Input}, {"复制输出", before.Tool.Output}} {
		messageInspectorClick(t, tt, item.label, 340, 620)
		if tt.Clipboard() != item.original {
			t.Fatalf("%s changed DTO whitespace or normalized input: %q", item.label, tt.Clipboard())
		}
	}
	if !reflect.DeepEqual(before, *app.detail) || !reflect.DeepEqual(beforeTool, *app.detail.Tool) {
		t.Fatal("presentation or copy mutated full event DTO")
	}
	messageInspectorAssertSingleScroll(t, tt)
}

func TestMessageInspectorSourceResultAndRecoveryAssociations(t *testing.T) {
	app := messageInspectorSyntheticApp()
	event := *app.detail
	tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
	messageInspectorClick(t, tt, "来源原始证据", 340, 620)
	for _, want := range []string{event.RawLine, event.ResultRawLine, event.EvidenceRawLines[0].RawLine, "结果日志 · 第 5 行", "原文已截断", app.session.Summary.Path, event.Time} {
		if !tt.HasText(want) {
			t.Errorf("source disclosure lost %q", want)
		}
	}
	for _, item := range []struct{ label, original string }{
		{"复制来源日志 · 第 4 行", event.RawLine}, {"复制结果日志 · 第 5 行", event.ResultRawLine},
		{"复制关联证据 · 第 6 行", event.EvidenceRawLines[0].RawLine}, {"复制源日志路径", app.session.Summary.Path},
	} {
		messageInspectorClick(t, tt, item.label, 340, 620)
		if tt.Clipboard() != item.original {
			t.Fatalf("source copy %q is not original DTO: %q", item.label, tt.Clipboard())
		}
	}
	messageInspectorClick(t, tt, "关联与诊断", 340, 620)
	for _, want := range []string{"同一任务 · T1 · 2 次工具调用", "关联调用 / 结果 · 第 5 行", "调用 #L4 → 配对结果 #L5", event.Tool.CallID, "已恢复 · 后续有通过证据", "synthetic failure evidence", "推断 · synthetic association, not a fact"} {
		if !tt.HasText(want) {
			t.Errorf("association disclosure lost %q", want)
		}
	}
	messageInspectorAssertSingleScroll(t, tt)
	messageInspectorClick(t, tt, "聚焦路径 synthetic/demo.go", 340, 620)
	if app.focusedPath != "synthetic/demo.go" || app.timelineFilter != "all" {
		t.Fatal("path relation lost the original path or unexpectedly narrowed timeline")
	}
	messageInspectorClick(t, tt, "后来通过 · 第 9 行", 340, 620)
	if app.selectedID != "synthetic-recovery" || app.detail == nil || app.detail.ID != app.selectedID || !tt.HasText("synthetic retry passed") {
		t.Fatal("recovery navigation did not immediately reveal selected evidence")
	}
	if tt.HasText(event.RawLine) || tt.HasText("synthetic failure evidence") {
		t.Fatal("new message retained the old source or diagnostics disclosure")
	}
}

func TestMessageInspectorPairedResultNavigationAndLiveEvidence(t *testing.T) {
	app := messageInspectorSyntheticApp()
	tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
	messageInspectorClick(t, tt, "来源原始证据", 340, 620)
	original := app.detail.RawLine
	updated := *app.detail
	tool := *updated.Tool
	tool.Output = "SYNTHETIC_LIVE_OUTPUT\n  full new evidence"
	updated.Tool = &tool
	app.events[0] = updated
	app.mu.Lock()
	app.refreshSelectedEventLocked([]bindings.Event{updated})
	app.mu.Unlock()
	tt.Frame()
	if !tt.HasText(tool.Output) || !tt.HasText(original) || tt.HasText("查看消息详情") {
		t.Fatal("live full DTO update hid message content or collapsed source")
	}
	messageInspectorClick(t, tt, "复制输出", 340, 620)
	if tt.Clipboard() != tool.Output {
		t.Fatal("live update copy used stale output instead of current original DTO")
	}
	messageInspectorClick(t, tt, "关联与诊断", 340, 620)
	messageInspectorClick(t, tt, "关联调用 / 结果 · 第 5 行", 340, 620)
	if app.selectedID != "synthetic-result" || !tt.HasText("未配对") || !tt.HasText(app.events[1].Tool.Output) {
		t.Fatal("paired-result navigation failed to immediately display actual result DTO")
	}
	messageInspectorAssertSingleScroll(t, tt)
}

func TestMessageInspectorFullProseAndLongOutputUseParentScroll(t *testing.T) {
	for _, kind := range []string{"user", "assistant", "tool"} {
		t.Run(kind, func(t *testing.T) {
			app := messageInspectorSyntheticApp()
			text := strings.Repeat("Synthetic full paragraph, no real session data.\n", 90) + "SYNTHETIC_COMPLETE_TAIL"
			event := *app.detail
			event.Type, event.Text, event.Tool = kind, text, nil
			label := "复制正文"
			if kind == "tool" {
				tool := *app.detail.Tool
				tool.Output = text
				event.Text, event.Tool, label = "", &tool, "复制输出"
			}
			app.events[0], app.detail = event, &event
			tt := messageInspectorTester(app, 340, 420, ui.Preferences{ReduceMotion: true})
			if !tt.HasText("SYNTHETIC_COMPLETE_TAIL") || !tt.HasText(text) || tt.HasText("查看消息详情") {
				t.Fatal("new message tab clips or gates already loaded full content")
			}
			messageInspectorClick(t, tt, label, 340, 420)
			if tt.Clipboard() != text {
				t.Fatal("long message copy lost original content or tail")
			}
			body, ok := tt.Find(text)
			if !ok || body.H <= 0 {
				t.Fatalf("full message must have a visible reading surface: %+v", body)
			}
			headingLabel := "正文"
			if kind == "tool" {
				headingLabel = "输出"
			}
			heading, _ := tt.Find(headingLabel)
			area, _ := tt.Find("检查器阅读区")
			tt.Scroll(area.X+area.W/2, area.Y+area.H-30, 0, 180)
			tt.Advance(time.Second)
			moved, _ := tt.Find(headingLabel)
			if moved.Y >= heading.Y-80 {
				t.Fatalf("scroll inside content did not move the parent reading area: before=%+v after=%+v", heading, moved)
			}
			messageInspectorClick(t, tt, "来源原始证据", 340, 420)
			resultLine := event.Line
			if event.Tool != nil {
				resultLine = event.Tool.ResultLine
			}
			messageInspectorClick(t, tt, fmt.Sprintf("复制结果日志 · 第 %d 行", resultLine), 340, 420)
			if tt.Clipboard() != event.ResultRawLine {
				t.Fatal("source after long message is not reachable or verbatim")
			}
			messageInspectorAssertSingleScroll(t, tt)
		})
	}
}

func TestMessageInspectorLoadingFailureRetryAndFreshDetail(t *testing.T) {
	app := messageInspectorSyntheticApp()
	app.detail = &bindings.Event{ID: "stale-other-event", Text: "STALE_SYNTHETIC_BODY"}
	app.eventDetailLoading = true
	tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
	if !tt.HasText("正在读取完整证据") || !tt.HasText(app.events[0].Tool.Output) || tt.HasText("STALE_SYNTHETIC_BODY") {
		t.Fatal("loading did not immediately use matching timeline snapshot")
	}
	app.detail = &app.events[0]
	app.finishEventDetails(app.selected, app.selectedID, app.eventDetailTicket, bindings.Event{}, errors.New("synthetic read failure"))
	tt.Frame()
	if !tt.HasText("完整证据读取失败：synthetic read failure") || !tt.HasText("重试读取详情") || !tt.HasText(app.events[0].Tool.Output) {
		t.Fatal("read failure discarded the immediate loaded snapshot")
	}
	oldTicket := app.eventDetailTicket
	messageInspectorClick(t, tt, "重试读取详情", 340, 620)
	if app.eventDetailTicket <= oldTicket || app.eventDetailError != "" || app.detail == nil || !tt.HasText(app.events[0].Tool.Output) {
		t.Fatal("retry did not retain original loaded content and renew detail ticket")
	}
	fresh := *app.detail
	freshTool := *fresh.Tool
	freshTool.Output = "SYNTHETIC_FRESH_COMPLETE_DETAIL\n  verbatim"
	fresh.Tool = &freshTool
	app.finishEventDetails(app.selected, app.selectedID, app.eventDetailTicket, fresh, nil)
	tt.Frame()
	if !tt.HasText(freshTool.Output) || tt.HasText("正在读取完整证据") || tt.HasText("完整证据读取失败") {
		t.Fatal("asynchronous full DTO did not immediately replace snapshot")
	}
}

func TestMessageInspectorRealToolOutcomeStates(t *testing.T) {
	for _, tc := range []struct {
		name string
		tool bindings.Tool
		want string
	}{
		{"pending", bindings.Tool{Name: "exec", State: "pending"}, "待结果"},
		{"running", bindings.Tool{Name: "exec", State: "running"}, "待结果"},
		{"unknown", bindings.Tool{Name: "exec", State: "unknown"}, "未知"},
		{"unpaired", bindings.Tool{State: "succeeded"}, "未配对"},
		{"authorization", bindings.Tool{Name: "exec", State: "succeeded", Outcome: &bindings.ToolOutcome{Kind: "authorization"}}, "已批准"},
		{"wrapper-running", bindings.Tool{Name: "exec", State: "succeeded", Outcome: &bindings.ToolOutcome{Execution: &bindings.ToolOutcome{State: "pending", Phase: "running"}}}, "命令待结果"},
		{"wrapper-failed", bindings.Tool{Name: "exec", State: "succeeded", Outcome: &bindings.ToolOutcome{Execution: &bindings.ToolOutcome{State: "failed", Complete: true}}}, "命令失败"},
		{"succeeded", bindings.Tool{Name: "exec", State: "succeeded"}, "成功"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := messageInspectorSyntheticApp()
			event := *app.detail
			event.Tool = &tc.tool
			app.events[0], app.detail = event, &event
			tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
			if !tt.HasText(tc.want) || tc.want != "成功" && tt.HasText("成功") {
				t.Fatalf("real tool outcome misrepresented: want %q", tc.want)
			}
		})
	}
}

func TestMessageInspectorEmptyStatesAndTruncation(t *testing.T) {
	app := messageInspectorSyntheticApp()
	for _, tc := range []struct {
		name string
		set  func()
		want string
	}{
		{"no-session", func() { app.session = nil }, "选择会话，再选择消息查看详情"},
		{"no-selection", func() { app.session = &bindings.SessionView{}; app.selectedID = "" }, "选择一条消息查看详情"},
		{"missing", func() { app.selectedID = "synthetic-missing"; app.detail = nil; app.events = nil }, "未找到选中消息"},
		{"empty-body", func() { app.detail = &bindings.Event{ID: app.selectedID, Type: "assistant"} }, "此消息没有正文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.set()
			tt := messageInspectorTester(app, 340, 420, ui.Preferences{ReduceMotion: true})
			if !tt.HasText(tc.want) || tt.HasText("查看消息详情") {
				t.Fatalf("unclear empty state %q", tc.want)
			}
		})
	}
	for _, flag := range []string{"body", "source", "result"} {
		t.Run("truncated-"+flag, func(t *testing.T) {
			app := messageInspectorSyntheticApp()
			switch flag {
			case "body":
				app.detail.Truncated = true
			case "source":
				app.detail.RawLineTruncated = true
			case "result":
				app.detail.ResultRawLineTruncated = true
			}
			tt := messageInspectorTester(app, 340, 620, ui.Preferences{ReduceMotion: true})
			if !tt.HasText("已截断展示") || !tt.HasText("复制保留已载入原文") {
				t.Fatal("DTO truncation marker was silently dropped")
			}
		})
	}
}

func TestMessageInspectorPalettePreferencesAndFiniteMotion(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, mode := range []struct {
			name  string
			prefs ui.Preferences
		}{
			{"normal", ui.Preferences{}}, {"reduced-motion", ui.Preferences{ReduceMotion: true}},
			{"high-contrast", ui.Preferences{HighContrast: true}}, {"reduced-transparency", ui.Preferences{ReduceTransparency: true}},
		} {
			prefs := mode.prefs
			t.Run(theme+"/"+mode.name, func(t *testing.T) {
				app := messageInspectorSyntheticApp()
				app.theme = theme
				var palette opticalPalette
				tt := ui.NewTesterWith(func(c *ui.Context) {
					app.applyWorkbenchTheme(c)
					palette = designPalette(c)
					actual := c.Preferences()
					if c.Theme().Dark != (theme == "dark") || actual.ReduceMotion != prefs.ReduceMotion || actual.HighContrast != prefs.HighContrast || actual.ReduceTransparency != prefs.ReduceTransparency {
						t.Error("message inspector bypassed theme or OS preferences")
					}
					if prefs.HighContrast && palette.Sidebar != c.Theme().Background {
						t.Error("high contrast did not retain system canvas as sidebar")
					}
					ui.Column(c).Fill().Background(palette.Sidebar).Children(func() {
						ui.Scroll(c).Label("检查器阅读区").Fill().Padding(12).Children(func() {
							app.renderMessageInspector(c, app.session, app.selectedID, app.detail)
						})
					})
				}, 340, 620, ui.TesterOptions{Preferences: prefs})
				for _, background := range []ui.Color{palette.Canvas, palette.Sidebar} {
					if ratio := designColorContrast(palette.Text, background); ratio < 4.5 {
						t.Errorf("body contrast %.2f is below AA", ratio)
					}
					if ratio := designColorContrast(palette.Muted, background); ratio < 4.5 {
						t.Errorf("secondary contrast %.2f is below AA", ratio)
					}
				}
				tt.Advance(time.Second)
				if tt.FramePending() {
					t.Fatal("quiet message content schedules continuous decorative frames")
				}
				messageInspectorClick(t, tt, "来源原始证据", 340, 620)
				messageInspectorAssertSingleScroll(t, tt)
				tt.Move(0, 0)
				tt.Advance(time.Second)
				if tt.FramePending() {
					t.Fatal("source entry or control feedback does not settle")
				}
			})
		}
	}
}
