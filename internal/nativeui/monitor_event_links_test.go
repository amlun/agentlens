package nativeui

import (
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestMonitorRecordedOutcomeMarkers(t *testing.T) {
	for _, tc := range []struct{ state, output, want, glyph string }{{"succeeded", "", "成功", "result-success"}, {"failed", "all good", "失败", "result-failure"}, {"pending", "partial output", "待结果", "pending"}, {"unknown", "success exit 0", "未知", "info"}, {"", "ERROR", "未知", "info"}} {
		event := bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "exec", State: tc.state, Output: tc.output}}
		mark := monitorEventOutcomeMark(event)
		if mark.Label != tc.want || mark.Glyph != tc.glyph {
			t.Fatalf("state %s marker %+v, want label %s and glyph %s", tc.state, mark, tc.want, tc.glyph)
		}
	}
	wrapped := bindings.Event{Type: "tool", Tool: &bindings.Tool{Name: "exec", State: "succeeded", Outcome: &bindings.ToolOutcome{Execution: &bindings.ToolOutcome{State: "unknown", Phase: "running"}}}}
	if mark := monitorEventOutcomeMark(wrapped); mark.State == "succeeded" || mark.Label != "命令待结果" {
		t.Fatal("wrapper completion implied command success")
	}
	wrapped.Tool.Outcome.Execution = &bindings.ToolOutcome{Complete: true, State: "pending"}
	if monitorEventOutcomeMark(wrapped).State == "succeeded" {
		t.Fatal("completed wrapper invented child execution success")
	}
	wrapped.Tool.Outcome.Kind, wrapped.Tool.Outcome.Execution = "authorization", nil
	if mark := monitorEventOutcomeMark(wrapped); mark.Label != "已批准" || mark.State == "succeeded" {
		t.Fatal("permission approval implied execution success")
	}
	wrapped.Tool.Name = ""
	if monitorEventOutcomeMark(wrapped).Label != "未配对" {
		t.Fatal("orphan result implied matched success")
	}
	if monitorEventOutcomeMark(bindings.Event{Type: "assistant", Tool: wrapped.Tool}).Label != "" {
		t.Fatal("message type guessed from tool payload")
	}
}

func TestCursorToolRequestsDoNotImplyRecordedResults(t *testing.T) {
	event := bindings.Event{Agent: "cursor", Type: "tool", Tool: &bindings.Tool{Name: "Shell", State: "unknown", StateEvidence: "Cursor transcript records the request only"}}
	mark := monitorEventOutcomeMark(event)
	if mark.Label != "结果未记录" || mark.State != "unknown" || monitorEventResultHint(event) == "" {
		t.Fatalf("Cursor's omitted result was presented as an outcome: mark=%+v hint=%q", mark, monitorEventResultHint(event))
	}
}

func TestMonitorRelationsUseRecordedPairAndTurn(t *testing.T) {
	event := bindings.Event{ID: "call", TurnID: "turn-a", Type: "tool", Tool: &bindings.Tool{CallID: "synthetic-pair", ResultLine: 14}}
	if hint := monitorEventRelationHint(event); !strings.Contains(hint, "synthetic-pair") || !strings.Contains(hint, "14") || !strings.Contains(hint, "turn-a") {
		t.Fatal("call/paired result/turn relation missing")
	}
	events := []bindings.Event{event, {ID: "reply", TurnID: "turn-a"}, {ID: "next-turn", TurnID: "turn-b"}}
	if !monitorEventConnected(events, event) || monitorEventConnected(events, events[1]) || monitorEventConnected(events, bindings.Event{}) {
		t.Fatal("connection crossed turn boundaries or invented a turn")
	}
	session := &bindings.SessionView{Digest: bindings.SessionDigest{Failures: []bindings.FailureDiagnostic{{EventID: "call", Resolved: true, ResolvedByEventID: "verified-retry"}}}}
	if monitorEventRecovery(session, "call") != "verified-retry" || monitorEventRecovery(session, "reply") != "" {
		t.Fatal("failure recovery guessed rather than following evidence IDs")
	}
}

func TestMonitorSummaryConnectionsRespectVisibleEndpoints(t *testing.T) {
	for _, tc := range []struct {
		turn          string
		visible, want bool
	}{{"turn-a", true, true}, {"turn-a", false, false}, {"", true, false}} {
		event := bindings.Event{ID: "synthetic-first", TurnID: tc.turn, Type: "assistant", Text: "合成摘要"}
		app := &App{events: []bindings.Event{event, {ID: "synthetic-last", TurnID: tc.turn}}}
		tt := ui.NewTester(func(c *ui.Context) { app.monitorSummaryEventRow(c, event, false, tc.visible) }, 600, 200)
		if tt.HasText("同任务关联") != tc.want {
			t.Fatal("connection did not follow visible, recorded turn endpoints")
		}
	}
}

func TestMonitorSummaryRecoveryLinkUsesRecordedTarget(t *testing.T) {
	failed := bindings.Event{ID: "synthetic-failed", Type: "tool", TurnID: "turn-a", Tool: &bindings.Tool{Name: "exec", Input: "go test ./demo", State: "failed"}}
	retry := bindings.Event{ID: "synthetic-retry", Type: "tool", TurnID: "turn-a", Tool: &bindings.Tool{Name: "exec", Input: "go test ./demo", State: "succeeded"}}
	app := &App{events: []bindings.Event{failed, retry}, session: &bindings.SessionView{Digest: bindings.SessionDigest{Failures: []bindings.FailureDiagnostic{{EventID: failed.ID, Resolved: true, ResolvedByEventID: retry.ID}}}}}
	tt := ui.NewTester(func(c *ui.Context) { app.monitorSummaryEventRow(c, failed, false) }, 600, 200)
	if _, ok := tt.Find("结果标记 " + failed.ID + " 失败"); !ok {
		t.Fatal("recovery rewrote the original failed result")
	}
	r, ok := tt.Find("查看恢复 " + failed.ID)
	if !ok || r.W <= 0 || r.H <= 0 {
		t.Fatal("recorded recovery link missing")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Advance(time.Second)
	if app.selectedID != retry.ID || app.detail == nil || app.detail.ID != retry.ID || app.events[0].Tool.State != "failed" {
		t.Fatal("recovery click guessed target or mutated original failure")
	}
}
