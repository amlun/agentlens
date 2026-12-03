package nativeui

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestCompactListEventSummary(t *testing.T) {
	cases := []struct {
		event bindings.Event
		want  string
	}{
		{bindings.Event{Type: "assistant", Text: "  合成\n\t简短  摘要  "}, "合成 简短 摘要"},
		{bindings.Event{Type: "assistant", Text: `{"body":"synthetic JSON secret"}`}, "结构化记录"},
		{bindings.Event{Type: "assistant", Text: "*** Begin Patch\n*** Add File: synthetic.go\n+synthetic patch secret\n*** End Patch"}, "补丁记录"},
		{bindings.Event{Type: "reasoning"}, "未记录摘要"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "apply_patch", Paths: []bindings.PathTouch{{Path: "/synthetic/deep/project/example.go", Direction: "write"}}, Input: "synthetic patch secret"}}, "写入文件 · example.go"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "shell", Input: `{"command":"go test ./synthetic","other":"JSON secret"}`, Output: "synthetic output secret", State: "failed"}}, "运行 · go test ./synthetic"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "shell", Input: "go test ./synthetic\necho synthetic second command secret"}}, "运行 · go test ./synthetic"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "apply_patch", Input: "*** Begin Patch\n+synthetic patch secret"}}, "补丁记录"},
		{bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "web.search", Input: "synthetic query", Output: `{"results":[]}`}}, "搜索 · synthetic query"},
	}
	for _, test := range cases {
		if got := monitorListEventSummary(test.event); got != test.want {
			t.Errorf("summary=%q want=%q", got, test.want)
		}
	}
	long := bindings.Event{Type: "assistant", Text: strings.Repeat("合成文字\n  ", 200)}
	if got := monitorListEventSummary(long); len([]rune(got)) > monitorListSummaryLimit || strings.ContainsAny(got, "\n\t") || !strings.HasSuffix(got, "…") {
		t.Fatalf("long message not compact: %q", got)
	}
}

func TestCompactListUsesChineseKindsWithoutToolNames(t *testing.T) {
	cases := []struct {
		name, kind string
		tool       *bindings.Tool
	}{
		{"exec", "命令", &bindings.Tool{Name: "exec"}},
		{"shell", "命令", &bindings.Tool{Name: "shell"}},
		{"wait", "工具调用", &bindings.Tool{Name: "wait"}},
		{"read_file", "读取文件", &bindings.Tool{Name: "read_file", Category: "explore", Paths: []bindings.PathTouch{{Direction: "read"}}}},
		{"file_change", "写入文件", &bindings.Tool{Name: "file_change", Category: "mutate", Paths: []bindings.PathTouch{{Direction: "write"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			event := bindings.Event{ID: "synthetic-kind", Type: "tool", Tool: tc.tool}
			app := &App{events: []bindings.Event{event}}
			tester := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				ui.Column(c).Fill().Children(func() { app.monitorSummaryEventRow(c, event, false) })
			}, 620, 100, ui.TesterOptions{})
			if got := monitorListEventKind(event); got != tc.kind {
				t.Fatalf("kind=%q want %q", got, tc.kind)
			}
			if tester.HasText(tc.name) {
				t.Fatalf("redundant tool name %q leaked into the list", tc.name)
			}
			if !tester.HasText(tc.kind) {
				t.Fatalf("missing Chinese kind %q", tc.kind)
			}
		})
	}
}

func TestCompactListRecordedTimeOnly(t *testing.T) {
	previousLocal := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = previousLocal })
	for _, test := range []struct{ value, want string }{
		{"2026-11-28T14:22:33Z", "2026-11-28 14:22:33"},
		{"2026-11-28T22:22:33.123+08:00", "2026-11-28 14:22:33"},
		{"2020-01-02T03:04:05-07:00", "2020-01-02 10:04:05"},
		{"", "—"}, {"not recorded", "—"},
	} {
		event := bindings.Event{Time: test.value, Line: 999, Sequence: 999}
		if got := monitorListEventTime(event); got != test.want {
			t.Errorf("recorded time %q = %q want %q", test.value, got, test.want)
		}
		date, clock := monitorListEventTimeParts(event)
		joined := date
		if clock != "" {
			joined += " " + clock
		}
		if joined != readableTime(test.value, time.Now()) || joined != monitorListStamp(test.value) || test.want == "—" && clock != "" {
			t.Errorf("list and message readable times differ for %q: %q / %q", test.value, date, clock)
		}
		tip := monitorListTimeTooltip(test.value, "事件")
		if test.want == "—" && !strings.Contains(tip, "未记录") || test.want != "—" && !strings.Contains(tip, test.value) {
			t.Errorf("timestamp tooltip lost provenance: %q", tip)
		}
	}
}

func TestCompactListTimestampUsesSystemLocalTimezone(t *testing.T) {
	for _, test := range []struct{ zone, value, want string }{
		{"Asia/Shanghai", "2026-11-28T14:22:33Z", "2026-11-28 22:22:33"},
		{"Asia/Shanghai", "2026-11-28T22:22:33.123+08:00", "2026-11-28 22:22:33"},
		{"Asia/Shanghai", "2026-11-28T20:22:33Z", "2026-11-29 04:22:33"},
		{"America/New_York", "2026-11-28T14:22:33Z", "2026-11-28 09:22:33"},
		{"America/New_York", "2026-07-28T14:22:33Z", "2026-07-28 10:22:33"},
		{"America/New_York", "2026-11-28T02:22:33Z", "2026-11-27 21:22:33"},
		{"America/New_York", "2026-11-28T22:22:33+08:00", "2026-11-28 09:22:33"},
	} {
		t.Run(test.zone+"/"+test.value, func(t *testing.T) {
			location, err := time.LoadLocation(test.zone)
			if err != nil {
				t.Fatal(err)
			}
			previousLocal := time.Local
			time.Local = location
			t.Cleanup(func() { time.Local = previousLocal })
			event := bindings.Event{Time: test.value}
			if got := monitorListEventTime(event); got != test.want {
				t.Fatalf("message time = %q, want %q", got, test.want)
			}
			if got := monitorListTimestamp(test.value); got != test.want {
				t.Fatalf("full local time = %q, want %q", got, test.want)
			}
			date, clock := monitorListEventTimeParts(event)
			if strings.TrimSpace(date+" "+clock) != monitorListStamp(test.value) {
				t.Fatalf("message and session times differ: %q / %q", date, clock)
			}
			if !strings.Contains(monitorListTimeTooltip(event.Time, "事件"), test.value) {
				t.Fatal("local display lost the original timestamp in its tooltip")
			}
		})
	}
}

func TestCompactListOutcomeColorsAndSystemPreferences(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}} {
			t.Run(fmt.Sprintf("dark=%t/reduced=%t/contrast=%t", dark, prefs.ReduceMotion, prefs.HighContrast), func(t *testing.T) {
				app := messagePresentationFixture()
				colors := map[string]ui.Color{}
				var backgrounds []ui.Color
				tester := ui.NewTesterWith(func(c *ui.Context) {
					app.applyWorkbenchTheme(c)
					p, theme := designPalette(c), c.Theme()
					backgrounds = []ui.Color{p.Canvas, p.Sidebar, p.Card, p.Tint, theme.SurfaceHover}
					for _, state := range []string{"succeeded", "failed", "pending", "unknown", "permission"} {
						colors[state] = monitorOutcomeMarkColor(c, monitorOutcomeMark{State: state})
					}
					ui.Box(c).Fill()
				}, 340, 100, ui.TesterOptions{Dark: dark, Preferences: prefs})
				for state, ink := range colors {
					for _, background := range backgrounds {
						if contrast := designColorContrast(ink.Over(background), background); contrast < 4.5 {
							t.Errorf("%s outcome contrast %.2f is below AA on %+v", state, contrast, background)
						}
					}
				}
				states := []string{"succeeded", "failed", "pending", "unknown"}
				for index, state := range states {
					for _, other := range states[index+1:] {
						if colors[state] == colors[other] {
							t.Errorf("%s and %s outcomes lost distinct inks", state, other)
						}
					}
				}
				if colors["permission"] == colors["succeeded"] {
					t.Fatal("permission approval reused execution-success ink")
				}
				tester.Advance(time.Second)
				if tester.FramePending() {
					t.Fatal("color presentation started perpetual feedback")
				}
			})
		}
	}
}

func TestCompactListMissingTimeRailAndClick(t *testing.T) {
	for _, width := range []int{360, 820} {
		for _, dark := range []bool{false, true} {
			for _, value := range []string{"", "not recorded"} {
				t.Run(fmt.Sprintf("%d/dark=%t/time=%q", width, dark, value), func(t *testing.T) {
					app := messagePresentationFixture()
					event := bindings.Event{ID: "synthetic-undated", Type: "assistant", Time: value, Line: 999, Sequence: 999, Text: "合成无时间摘要"}
					app.events = []bindings.Event{event}
					tester := ui.NewTesterWith(func(c *ui.Context) {
						app.applyWorkbenchTheme(c)
						ui.Column(c).Fill().Children(func() { app.monitorSummaryEventRow(c, event, false) })
					}, width, 100, ui.TesterOptions{Dark: dark})
					row := monitorAssertRect(t, tester, "查看事件 "+event.ID, float32(width))
					stamp := monitorAssertRect(t, tester, "—", float32(width))
					if stamp.W <= 0 || stamp.X+stamp.W < row.X+row.W-14 || stamp.Y > row.Y+row.H/2 || tester.HasText("00:00:00") || tester.HasText("999") {
						t.Fatalf("missing time must keep its real dash in the same clock rail: row=%+v time=%+v", row, stamp)
					}
					tester.ClickAt(stamp.X+stamp.W/2, stamp.Y+stamp.H/2)
					if app.selectedID != event.ID || app.detail == nil || !reflect.DeepEqual(*app.detail, event) {
						t.Fatal("missing-time region swallowed selection or invented evidence")
					}
				})
			}
		}
	}
}

func compactListFixtureView(app *App) func(*ui.Context) {
	return func(c *ui.Context) {
		app.applyWorkbenchTheme(c)
		ui.Row(c).Fill().MinWidth(0).Children(func() {
			ui.Column(c).Width(260).Shrink(0).Children(func() {
				for _, session := range app.sessions {
					app.sessionRow(c, session, session.Path == app.selected)
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				for _, event := range app.events {
					app.monitorSummaryEventRow(c, event, event.ID == app.selectedID)
				}
			})
		})
	}
}

func TestCompactListNativeWidthsThemesAndPassiveClick(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, dark := range []bool{false, true} {
			for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}} {
				for _, region := range []string{"summary", "time", "date", "clock", "icon", "blank"} {
					t.Run(fmt.Sprintf("%d/dark=%t/reduced=%t/contrast=%t/%s", width, dark, prefs.ReduceMotion, prefs.HighContrast, region), func(t *testing.T) {
						app := messagePresentationFixture()
						event := app.events[1]
						event.Time = "2026-11-28T14:22:33Z"
						event.Text = "合成简短摘要。\n\n" + strings.Repeat("合成长文正文不能全文泄漏。", 100)
						app.events = []bindings.Event{event}
						app.sessions[0].IndexStatus = "failed"
						before, _ := json.Marshal(app.events)
						tester := ui.NewTesterWith(compactListFixtureView(app), width, 500, ui.TesterOptions{Dark: dark, Preferences: prefs})
						row := monitorAssertRect(t, tester, "查看事件 "+event.ID, float32(width))
						for _, text := range []string{event.Text, "失败", "未评估", "展开正文", "收起正文", "进行中 · 日志状态"} {
							if tester.HasText(text) {
								t.Fatalf("list leaked label/body %q", text)
							}
						}
						for _, text := range tester.Texts() {
							if strings.Contains(text, "写入") || strings.Contains(text, "#L") {
								t.Fatalf("non-summary list text %q", text)
							}
						}
						tester.Advance(time.Second)
						if tester.FramePending() {
							t.Fatal("list animation did not settle")
						}
						x, y := row.X+row.W-3, row.Y+row.H-2
						date, clock := monitorListEventTimeParts(event)
						label := map[string]string{"summary": monitorListEventHeadline(event), "time": monitorListEventTime(event), "date": date, "clock": clock, "icon": "事件图标"}[region]
						if label != "" {
							r := monitorAssertRect(t, tester, label, float32(width))
							x, y = r.X+r.W/2, r.Y+r.H/2
						}
						tester.ClickAt(x, y)
						if app.selectedID != event.ID || app.inspectorTab != inspectorEvent || !app.timelinePaused || !app.showInspector || app.detail == nil || !reflect.DeepEqual(*app.detail, event) {
							t.Fatalf("%s swallowed selection or lost full DTO", region)
						}
						after, _ := json.Marshal(app.events)
						if string(before) != string(after) {
							t.Fatal("list mutated original evidence")
						}
						tester.Advance(time.Second)
						if tester.FramePending() {
							t.Fatal("selection feedback did not settle")
						}
					})
				}
			}
		}
	}
}

func TestCompactListOutcomeRailAndPassiveRegions(t *testing.T) {
	states := []struct{ state, label string }{
		{"succeeded", "成功"}, {"failed", "失败"}, {"pending", "待结果"}, {"unknown", "未知"}, {"permission", "已批准"},
	}
	for _, width := range []int{980, 1440} {
		// Reserve realistic session and inspector rails. This deliberately tests
		// the message area at 360/820 DIPs, not just a full-window list.
		centerWidth := width - 260 - 360
		for _, dark := range []bool{false, true} {
			for _, prefs := range []ui.Preferences{{}, {ReduceMotion: true}, {HighContrast: true, ReduceTransparency: true}} {
				for _, state := range states {
					for _, region := range []string{"summary", "time", "date", "clock", "icon", "mark", "mark-icon", "blank"} {
						t.Run(fmt.Sprintf("%d/dark=%t/reduced=%t/contrast=%t/%s/%s", width, dark, prefs.ReduceMotion, prefs.HighContrast, state.state, region), func(t *testing.T) {
							app := messagePresentationFixture()
							event := bindings.Event{ID: "synthetic-outcome", TurnID: "synthetic-turn", Type: "tool", Time: "2026-11-28T22:22:33.123+08:00", Tool: &bindings.Tool{Name: "shell", Input: "go test ./synthetic", Output: "synthetic private output", State: state.state}}
							if state.state == "permission" {
								event.Tool.State = "succeeded"
								event.Tool.Outcome = &bindings.ToolOutcome{Kind: "authorization", State: "succeeded"}
							}
							app.events = []bindings.Event{event}
							before, _ := json.Marshal(app.events)
							tester := ui.NewTesterWith(func(c *ui.Context) {
								app.applyWorkbenchTheme(c)
								ui.Column(c).Fill().Children(func() { app.monitorSummaryEventRow(c, event, app.selectedID == event.ID) })
							}, centerWidth, 150, ui.TesterOptions{Dark: dark, Preferences: prefs})
							row := monitorAssertRect(t, tester, "查看事件 "+event.ID, float32(centerWidth))
							summary := monitorAssertRect(t, tester, monitorListEventHeadline(event), float32(centerWidth))
							mark := monitorAssertRect(t, tester, "结果标记 "+event.ID+" "+state.label, float32(centerWidth))
							stamp := monitorAssertRect(t, tester, monitorListEventTime(event), float32(centerWidth))
							date, clock := monitorListEventTimeParts(event)
							dateRect := monitorAssertRect(t, tester, date, float32(centerWidth))
							clockRect := monitorAssertRect(t, tester, clock, float32(centerWidth))
							if row.H > 60 || summary.W < 40 || summary.X+summary.W > stamp.X-4 || mark.Y < summary.Y+summary.H || mark.X+mark.W < row.X+row.W-14 || mark.X+mark.W > row.X+row.W+.5 || mark.H < 18 {
								t.Fatalf("summary, adjacent outcome and clock rail must stay compact and separate: row=%+v summary=%+v mark=%+v time=%+v", row, summary, mark, stamp)
							}
							if stamp.X+stamp.W < row.X+row.W-14 || stamp.Y > summary.Y+summary.H || dateRect.X+dateRect.W > clockRect.X+.5 || absf(dateRect.Y+dateRect.H/2-clockRect.Y-clockRect.H/2) > 2 {
								t.Fatalf("recorded date and clock must share the fixed right edge: row=%+v rail=%+v date=%+v clock=%+v", row, stamp, dateRect, clockRect)
							}
							if tester.HasText(event.Tool.Output) {
								t.Fatal("outcome leaked output evidence")
							}
							tester.Advance(time.Second)
							if tester.FramePending() {
								t.Fatal("passive outcome rail scheduled unbounded animation")
							}
							x, y := (mark.X+mark.W+stamp.X)/2, row.Y+row.H/2
							label := map[string]string{"summary": monitorListEventHeadline(event), "time": monitorListEventTime(event), "date": date, "clock": clock, "icon": "事件图标", "mark": "结果标记 " + event.ID + " " + state.label, "mark-icon": "结果图标 " + event.ID}[region]
							if label != "" {
								r := monitorAssertRect(t, tester, label, float32(centerWidth))
								x, y = r.X+r.W/2, r.Y+r.H/2
							}
							tester.ClickAt(x, y)
							if app.selectedID != event.ID || app.inspectorTab != inspectorEvent || !app.timelinePaused || !app.showInspector || app.detail == nil || !reflect.DeepEqual(*app.detail, event) {
								t.Fatalf("%s intercepted row selection or changed the event DTO", region)
							}
							after, _ := json.Marshal(app.events)
							if string(before) != string(after) {
								t.Fatal("outcome row changed original evidence")
							}
							tester.Advance(time.Second)
							if tester.FramePending() {
								t.Fatal("outcome selection feedback did not settle")
							}
						})
					}
				}
			}
		}
	}
}

func TestCompactListLongSummaryRecoveryAndConnections(t *testing.T) {
	for _, width := range []int{340, 620} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/dark=%t", width, dark), func(t *testing.T) {
				app := messagePresentationFixture()
				failed := bindings.Event{ID: "synthetic-failed", Type: "tool", TurnID: "synthetic-turn", Time: "2026-11-28T14:22:33Z", Tool: &bindings.Tool{Name: "apply_patch", Paths: []bindings.PathTouch{{Path: "/synthetic/private/" + strings.Repeat("example", 20) + ".go", Direction: "write"}}, Input: "synthetic private patch", State: "failed"}}
				retry := bindings.Event{ID: "synthetic-retry", Type: "tool", TurnID: failed.TurnID, Tool: &bindings.Tool{Name: "exec", Input: "go test ./synthetic", State: "succeeded"}}
				app.events = []bindings.Event{failed, retry, {ID: "synthetic-unrelated", Type: "assistant", TurnID: "next-turn", Text: "合成下一任务"}}
				app.session.Digest.Failures = []bindings.FailureDiagnostic{{EventID: failed.ID, Resolved: true, ResolvedByEventID: retry.ID}}
				before, _ := json.Marshal(app.events)
				tester := ui.NewTesterWith(func(c *ui.Context) {
					app.applyWorkbenchTheme(c)
					ui.Column(c).Fill().Children(func() { app.monitorSummaryEventRow(c, failed, app.selectedID == failed.ID) })
				}, width, 160, ui.TesterOptions{Dark: dark})
				row := monitorAssertRect(t, tester, "查看事件 "+failed.ID, float32(width))
				summary := monitorAssertRect(t, tester, monitorListEventHeadline(failed), float32(width))
				mark := monitorAssertRect(t, tester, "结果标记 "+failed.ID+" 失败", float32(width))
				recovery := monitorAssertRect(t, tester, "查看恢复 "+failed.ID, float32(width))
				stamp := monitorAssertRect(t, tester, monitorListEventTime(failed), float32(width))
				line := monitorAssertRect(t, tester, "同任务关联", float32(width))
				if row.H > 60 || summary.W < 40 || summary.X+summary.W > stamp.X-4 || recovery.X+recovery.W > mark.X+.5 || recovery.Y < summary.Y+summary.H || mark.X+mark.W > row.X+row.W+.5 || line.W > 2 || line.H < 6 {
					t.Fatalf("long summary must shrink without hiding recovery/time or thickening the turn line: row=%+v summary=%+v mark=%+v recovery=%+v time=%+v line=%+v", row, summary, mark, recovery, stamp, line)
				}
				for _, secret := range []string{"/synthetic/private/", failed.Tool.Input} {
					if tester.HasText(secret) {
						t.Fatalf("summary leaked full evidence %q", secret)
					}
				}
				// The thin association is passive too; only the real recovery
				// control is allowed to choose a different recorded event.
				tester.ClickAt(line.X+line.W/2, line.Y+line.H/2)
				if app.selectedID != failed.ID {
					t.Fatal("turn line swallowed row selection")
				}
				tester.ClickAt(recovery.X+recovery.W/2, recovery.Y+recovery.H/2)
				if app.selectedID != retry.ID || app.detail == nil || !reflect.DeepEqual(*app.detail, retry) {
					t.Fatal("recovery did not follow the recorded target")
				}
				after, _ := json.Marshal(app.events)
				if string(before) != string(after) || app.events[0].Tool.State != "failed" {
					t.Fatal("recovery rewrote the original failed event")
				}
				tester.Advance(time.Second)
				if tester.FramePending() {
					t.Fatal("recovery feedback did not settle")
				}
			})
		}
	}
	for _, tc := range []struct {
		turn          string
		visible, want bool
	}{{"synthetic-turn", true, true}, {"synthetic-turn", false, false}, {"", true, false}} {
		event := bindings.Event{ID: "synthetic-link", Type: "assistant", TurnID: tc.turn, Text: "合成关联摘要"}
		app := &App{events: []bindings.Event{event, {ID: "synthetic-end", TurnID: tc.turn}}}
		tester := ui.NewTester(func(c *ui.Context) { app.monitorSummaryEventRow(c, event, false, tc.visible) }, 340, 150)
		if tester.HasText("同任务关联") != tc.want {
			t.Fatal("association crossed hidden or unrecorded turn endpoints")
		}
	}
}

func TestCompactListEvidenceDoesNotLeak(t *testing.T) {
	app := messagePresentationFixture()
	app.events = []bindings.Event{
		{ID: "synthetic-json", Type: "assistant", Text: `{"body":"synthetic-json-secret"}`},
		{ID: "synthetic-patch", Type: "tool", Tool: &bindings.Tool{Name: "apply_patch", Input: "*** Begin Patch\n+synthetic-patch-secret\n*** End Patch", Output: "synthetic-output-secret", StateEvidence: "synthetic-state-secret", State: "failed"}},
	}
	tester := ui.NewTester(compactListFixtureView(app), 980, 500)
	joined := strings.Join(tester.Texts(), "\n")
	for _, secret := range []string{"synthetic-json-secret", "synthetic-patch-secret", "synthetic-output-secret", "synthetic-state-secret", "*** Begin Patch", "输出", "输入", "展开正文"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("list leaked evidence %q", secret)
		}
	}
	if !tester.HasText("—") {
		t.Fatal("missing time guessed instead of dash")
	}
}

func TestExportCompactListPreviews(t *testing.T) {
	if os.Getenv("AGENTLENS_COMPACT_PREVIEWS") != "1" {
		t.Skip("opt-in synthetic native previews")
	}
	dir := filepath.Join("..", "..", ".work", "previews", "right-v2-message-list")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{980, 1440} {
		for _, dark := range []bool{false, true} {
			app := messagePresentationFixture()
			for index := range app.events {
				app.events[index].Time = fmt.Sprintf("2026-11-28T14:22:%02dZ", index)
			}
			app.selectedID = "write"
			tester := ui.NewTesterWith(compactListFixtureView(app), width, 820, ui.TesterOptions{Dark: dark})
			tester.Advance(time.Second)
			file, err := os.Create(filepath.Join(dir, fmt.Sprintf("compact-%d-dark-%t.png", width, dark)))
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

func absf(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}
