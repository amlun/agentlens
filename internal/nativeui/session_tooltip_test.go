package nativeui

import (
	"strings"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func TestSessionTooltipCompactNativeLayout(t *testing.T) {
	for _, width := range []int{980, 1440} {
		for _, dark := range []bool{false, true} {
			session := bindings.SessionSummary{ID: "synthetic-session", Path: "/synthetic/private/session.jsonl", CWD: "/synthetic/private/project", Objective: strings.Repeat("合成任务摘要。", 40), Agent: "Codex", Activity: "completed", UpdatedAt: "2026-11-28T10:54:00Z", IndexStatus: "failed", IndexError: "SYNTHETIC_INDEX_DETAIL", Evidence: "SYNTHETIC_LONG_STATUS_EVIDENCE", FindingCount: 42, EstimatedCostUSD: 100.5, Size: 2_400_000}
			app := &App{}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				ui.Column(c).Width(272).Padding(30, 8).Children(func() { app.sessionRow(c, session, false) })
			}, width, 640, ui.TesterOptions{Dark: dark})
			r, ok := tt.Find("打开会话 " + session.ID)
			if !ok {
				t.Fatal("session row missing")
			}
			tt.Move(r.X+r.W/2, r.Y+r.H/2)
			tt.Advance(time.Second)
			tip, ok := tt.Find("会话简览")
			if !ok || tip.W > 280 || tip.H > 220 || tip.X < 0 || tip.X+tip.W > float32(width) {
				t.Fatalf("tooltip escaped compact native bounds: %+v / %t", tip, ok)
			}
			for _, hidden := range []string{session.Path, session.CWD, session.IndexError, session.Evidence, session.Objective} {
				if tt.HasText(hidden) {
					t.Fatalf("tooltip disclosed unnecessary detail %q", hidden)
				}
			}
			for _, shown := range []string{"已结束", "Codex", "最近写入", "日志大小", "估算费用", "解析"} {
				if !tt.HasText(shown) {
					t.Fatalf("tooltip missing concise metadata %q", shown)
				}
			}
			if !tt.HasText(monitorListTimestamp(session.UpdatedAt)) {
				t.Fatal("session tooltip lost the complete local timestamp")
			}
			tt.Move(float32(width-5), 600)
			tt.Advance(time.Second)
			if tt.HasText("会话简览") || tt.FramePending() {
				t.Fatal("tooltip remained visible or animated after pointer exit")
			}
		}
	}
}
