package nativeui

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/model"
	"github.com/egoist/mygo/ui"
)

func TestMessagePresentationCanonicalTypes(t *testing.T) {
	cases := []struct {
		name  string
		event bindings.Event
		want  messagePresentation
	}{
		{"request", bindings.Event{Type: string(model.UserMessage)}, messagePresentation{"用户请求", "user", "request", "request"}},
		{"assistant", bindings.Event{Type: string(model.AssistantMessage)}, messagePresentation{"代理回复", "assistant", "assistant", "prose"}},
		{"reasoning", bindings.Event{Type: string(model.ReasoningSummary)}, messagePresentation{"推理摘要", "reasoning", "reasoning", "reasoning"}},
		{"system", bindings.Event{Type: string(model.SystemMessage)}, messagePresentation{"系统记录", "system", "unknown", "notice"}},
		{"warning", bindings.Event{Type: string(model.ParseWarning)}, messagePresentation{"解析警告", "warning", "warning", "warning"}},
		{"lifecycle", bindings.Event{Type: string(model.Lifecycle), Text: "task_complete"}, messagePresentation{"任务结束", "system", "unknown", "notice"}},
		{"failed lifecycle", bindings.Event{Type: string(model.Lifecycle), Text: "task_failed"}, messagePresentation{"任务失败", "system", "unknown", "notice"}},
		{"agent error", bindings.Event{Type: string(model.SystemMessage), Record: "error"}, messagePresentation{"Agent 错误", "warning", "warning", "notice"}},
		{"empty-tool", bindings.Event{Type: string(model.ToolEvent)}, messagePresentation{"工具记录", "terminal", "unknown", "notice"}},
		{"tool", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Name: "synthetic_tool"}}, messagePresentation{"工具调用", "terminal", "command", "code"}},
		{"result", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Output: "synthetic result"}}, messagePresentation{"工具结果", "terminal", "command", "code"}},
		{"web search", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Name: "web.search"}}, messagePresentation{"网页搜索", "search", "assistant", "code"}},
		{"command", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Name: "shell"}}, messagePresentation{"命令", "terminal", "command", "command"}},
		{"git", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Category: "git"}}, messagePresentation{"Git 操作", "git", "git", "command"}},
		{"verify", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Category: "verify", State: "unknown"}}, messagePresentation{"验证", "check", "verify", "command"}},
		{"read", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Category: "explore", Paths: []bindings.PathTouch{{Direction: string(model.PathRead)}}}}, messagePresentation{"读取文件", "search", "file-read", "file"}},
		{"write", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Category: "mutate", Paths: []bindings.PathTouch{{Direction: string(model.PathWrite)}}}}, messagePresentation{"写入文件", "file", "file-write", "file"}},
		{"delete", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Paths: []bindings.PathTouch{{Direction: string(model.PathDelete)}}}}, messagePresentation{"删除文件", "stop", "file-delete", "file"}},
		{"unknown-path", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Paths: []bindings.PathTouch{{Direction: string(model.PathUnknown)}}}}, messagePresentation{"文件操作", "file", "unknown", "file"}},
		{"authorization", bindings.Event{Type: string(model.ToolEvent), Tool: &bindings.Tool{Outcome: &bindings.ToolOutcome{Kind: string(model.OutcomeAuthorization)}}}, messagePresentation{"权限记录", "rules", "permission", "code"}},
		{"unknown", bindings.Event{Type: "unrecognized", Record: "response_item/reasoning", Tool: &bindings.Tool{State: "succeeded"}}, messagePresentation{"未知事件", "info", "unknown", "notice"}},
		// No permission/usage EventType exists. These record names cannot invent
		// events from fields the DTO/adapter did not project into the model.
		{"unprojected-usage", bindings.Event{Type: "token_count", Record: "event_msg/token_count"}, messagePresentation{"未知事件", "info", "unknown", "notice"}},
		{"unprojected-permission", bindings.Event{Type: "permission_request"}, messagePresentation{"未知事件", "info", "unknown", "notice"}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := monitorMessagePresentation(test.event); got != test.want {
				t.Fatalf("presentation=%+v want=%+v", got, test.want)
			}
			if designGlyphs[test.want.Glyph] == nil || monitorEventIcon(test.event) != designGlyphSource(test.want.Glyph) {
				t.Fatal("event icon did not delegate to the existing presentation glyph")
			}
		})
	}
}

func TestMessagePresentationMixedDirectionsAndPermissionEvidence(t *testing.T) {
	tool := &bindings.Tool{Name: "shell", Input: `{"command":"echo permission_request require_escalated"}`, Paths: []bindings.PathTouch{{Direction: "read"}, {Direction: "write"}}}
	event := bindings.Event{Type: string(model.ToolEvent), Tool: tool}
	if got := monitorMessagePresentation(event); got.Semantic != "file-write" {
		t.Fatalf("mixed read/write or command text incorrectly classified: %+v", got)
	}
	tool.Paths = append(tool.Paths, bindings.PathTouch{Direction: "delete"})
	if got := monitorMessagePresentation(event); got.Semantic != "file-delete" {
		t.Fatalf("mixed delete incorrectly classified: %+v", got)
	}
	tool.Paths, tool.Input = nil, `{"sandbox_permissions":"require_escalated"}`
	if got := monitorMessagePresentation(event); got.Semantic == "permission" {
		t.Fatal("presentation reparsed permissions instead of using adapter evidence")
	}
	tool.Outcome = &bindings.ToolOutcome{Kind: string(model.OutcomeAuthorization), State: string(model.Unknown)}
	if got := monitorMessagePresentation(event); got.Semantic != "permission" {
		t.Fatal("real authorization outcome was not distinguished")
	}
}

func TestMessagePresentationSummaryAndCodePreserveEvidence(t *testing.T) {
	text := "A natural paragraph.\n\nSecond paragraph with  two spaces.\n  code()"
	if got := monitorListCompactText(text, monitorListSummaryLimit); got != "A natural paragraph. Second paragraph with two spaces. code()" {
		t.Fatalf("list whitespace was not compacted: %q", got)
	}
	for _, text := range []string{strings.Repeat("中文。", 400), strings.Repeat("single line ", 100), strings.Repeat("line\n", 200)} {
		if got := monitorListCompactText(text, monitorListSummaryLimit); len([]rune(got)) > monitorListSummaryLimit || strings.Contains(got, "\n") || !strings.HasSuffix(got, "…") {
			t.Fatalf("unbounded compact preview: %q", got)
		}
	}
	plain := "+ a log line\n- another log line"
	if got := monitorPresentationCode(plain); got != plain {
		t.Fatal("inspector code whitespace changed")
	}
	rawJSON := `{"z":1,"a":{"b":2}}`
	if got := monitorPresentationCode(rawJSON); !strings.Contains(got, "\n  \"z\": 1,") {
		t.Fatal("inspector JSON formatting lost")
	}
}

func TestMessagePresentationOnlyRecordedDiffLinesAreColored(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"+ log\n- log", []string{"", ""}},
		{"@@ chat @@\n+ log\n- log", []string{"", "", ""}},
		{"--- a/file.go\n+++ b/file.go\n@@ -1 +1 @@\n-old\n+new\n context\nfinished\n+ not a patch", []string{"", "", "", "file-delete", "file-write", "", "", ""}},
		{"*** Begin Patch\n*** Update File: example.go\n@@\n-old\n+new\n*** End Patch\n+ log", []string{"", "", "", "file-delete", "file-write", "", ""}},
		{"*** Begin Patch\n*** Add File: example.go\n+new\n*** End Patch", []string{"", "", "file-write", ""}},
	}
	for _, test := range cases {
		if got := monitorPatchLineSemantics(test.text); !reflect.DeepEqual(got, test.want) {
			t.Fatalf("diff classification for %q = %q want %q", test.text, got, test.want)
		}
	}
}

// All fields below are invented. No discovery, real logs or source files are
// read; provenance and paired results are nevertheless exercised end to end.
func messagePresentationFixture() *App {
	app := monitorFixture()
	app.events = []bindings.Event{
		{ID: "request", Type: "user", Text: "请检查合成示例的消息展示。\n保留原始证据，避免把推断当成结果。"},
		{ID: "assistant", Type: "assistant", Text: "已检查消息展示。\n\n正文按自然段阅读，操作和结果分别保留，详情可追溯原文。"},
		{ID: "reasoning", Type: "reasoning", Text: "先核对已记录的摘要，再检查窄窗口中的消息点击。"},
		{ID: "command", Type: "tool", Projection: "request", Record: "response_item/function_call", Tool: &bindings.Tool{Name: "shell", Input: "printf 'synthetic  example\\n'\n  echo done", Output: "synthetic example\ndone", State: "unknown", ResultLine: 6}},
		{ID: "read", Type: "tool", Projection: "runtime", Tool: &bindings.Tool{Name: "read", Category: "explore", Paths: []bindings.PathTouch{{Path: "internal/synthetic/example.go", Direction: "read"}}, Output: "package synthetic", State: "succeeded"}},
		{ID: "write", Type: "tool", Tool: &bindings.Tool{Name: "apply_patch", Category: "mutate", Paths: []bindings.PathTouch{{Path: "internal/synthetic/example.go", Direction: "write"}}, Input: "*** Begin Patch\n*** Update File: internal/synthetic/example.go\n@@\n-oldValue := 1\n+newValue := 2\n*** End Patch", State: "pending"}},
		{ID: "delete", Type: "tool", Tool: &bindings.Tool{Name: "file_change", Paths: []bindings.PathTouch{{Path: "internal/synthetic/unused.go", Direction: "delete"}}, State: "unknown"}},
		{ID: "git", Type: "tool", Tool: &bindings.Tool{Name: "shell", Category: "git", Input: "git diff -- internal/synthetic/example.go", State: "unknown"}},
		{ID: "verify", Type: "tool", Tool: &bindings.Tool{Name: "shell", Category: "verify", Input: "go test ./internal/synthetic", Output: "FAIL: synthetic verification example", State: "failed", StateEvidence: "exit_code=1"}},
		{ID: "permission", Type: "tool", Tool: &bindings.Tool{Name: "shell", Input: `{"command":"synthetic operation"}`, State: "unknown", Outcome: &bindings.ToolOutcome{Kind: "authorization", State: "unknown", EvidenceKind: "approval"}}},
		{ID: "system", Type: "system", Text: "合成系统记录：只读接入本地日志。"},
		{ID: "warning", Type: "parse_warning", Text: "合成解析警告：记录结构未知，保留来源以供核查。"},
		{ID: "unknown", Type: "synthetic_unknown", Text: "未识别的合成事件。"},
	}
	for index := range app.events {
		event := &app.events[index]
		event.TurnID, event.Line, event.Sequence = "turn-1", uint64(index+1), uint64(index+1)
		event.RawLine = fmt.Sprintf(`{"synthetic":true,"record":%d}`, index+1)
	}
	app.events[3].ResultRawLine = `{"synthetic":true,"paired":"command"}`
	app.events[3].EvidenceRawLines = []bindings.RawEvidenceLine{{Line: 90, RawLine: `{"synthetic":true,"evidence":"linked"}`}}
	app.session.Turns = []bindings.Turn{{ID: "turn-1", Objective: app.events[0].Text, Status: "unknown"}}
	app.session.Digest = bindings.SessionDigest{Objective: "核对合成消息展示", FilesRead: 1, FilesModified: 2, VerifyRuns: 1, Phases: bindings.PhaseCounts{Explore: 1, Mutate: 2, Git: 1, Verify: 1}}
	app.timelinePaused = true // A visual fixture starts at the top, not the live tail.
	app.session.Usage = bindings.Usage{Input: 1200, Output: 340, CachedInput: 400}
	app.session.Risk.Findings, app.session.Risk.FindingCount, app.session.Risk.RiskLevel = nil, 0, "none"
	return app
}

// Render the new row directly: the parent owns the timeline integration.
func TestMessagePresentationNativeFormsAtCenterWidths(t *testing.T) {
	for _, width := range []int{340, 620} {
		for _, dark := range []bool{false, true} {
			app := messagePresentationFixture()
			before := fmt.Sprintf("%#v", app.events)
			tester := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				ui.Column(c).Fill().Children(func() {
					for _, event := range app.events {
						app.monitorSummaryEventRow(c, event, false)
					}
				})
			}, width, 1000, ui.TesterOptions{Dark: dark})
			for _, event := range app.events {
				monitorAssertRect(t, tester, "查看事件 "+event.ID, float32(width))
				if !tester.HasText(monitorListEventHeadline(event)) {
					t.Errorf("missing compact summary for %s", event.ID)
				}
			}
			for _, text := range []string{app.events[3].Tool.Input, app.events[3].Tool.Output, "读 ←", "写 →", "删 −", "-oldValue := 1", "+newValue := 2", "FAIL: synthetic verification example", "exit_code=1", "调用记录", "执行记录", "结果 #L6", "展开正文", "收起正文", "展开摘要", "收起摘要"} {
				if tester.HasText(text) {
					t.Errorf("list leaked evidence or controls %q", text)
				}
			}
			if before != fmt.Sprintf("%#v", app.events) {
				t.Fatal("rendering mutated evidence")
			}
			tester.Advance(time.Second)
			if tester.FramePending() {
				t.Fatal("compact presentation did not settle")
			}
		}
	}
}

func TestMessagePresentationSummarySelectionRetainsFullEvidence(t *testing.T) {
	for _, index := range []int{1, 2, 3, 5, 8} {
		app := messagePresentationFixture()
		event := app.events[index]
		if index == 1 {
			event.Text = "First recorded paragraph.\n\n" + strings.Repeat("Full synthetic evidence. ", 80)
			app.events[index] = event
		}
		original := fmt.Sprintf("%#v", event)
		tester := ui.NewTester(func(c *ui.Context) { app.monitorSummaryEventRow(c, event, false) }, 340, 400)
		if tester.HasText("展开正文") || tester.HasText("收起摘要") {
			t.Fatal("list retained expansion")
		}
		monitorReadingClick(t, tester, "查看事件 "+event.ID)
		if app.selectedID != event.ID || app.detail == nil || !reflect.DeepEqual(*app.detail, event) || original != fmt.Sprintf("%#v", app.events[index]) {
			t.Fatal("summary selection did not retain the full DTO")
		}
	}
}

func TestMessagePresentationSelectionRetainsPairedSource(t *testing.T) {
	app := messagePresentationFixture()
	event := app.events[3]
	original := *event.Tool
	tester := ui.NewTester(func(c *ui.Context) { app.monitorSummaryEventRow(c, event, false) }, 620, 500)
	monitorReadingClick(t, tester, "查看事件 "+event.ID)
	if app.selectedID != event.ID || !reflect.DeepEqual(*app.events[3].Tool, original) {
		t.Fatal("selection changed paired input")
	}
	tester = ui.NewTester(app.renderInspector, 360, 900)
	if app.inspectorTab != inspectorMessage {
		t.Fatal("message selection did not switch to message tab")
	}
	monitorReadingClick(t, tester, "来源原始证据")
	for _, text := range []string{event.RawLine, event.ResultRawLine, event.EvidenceRawLines[0].RawLine, "结果日志 · 第 6 行"} {
		if !tester.HasText(text) {
			t.Errorf("selection lost source %q", text)
		}
	}
}
