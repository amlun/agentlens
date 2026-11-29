package nativeui

import (
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// A running session shows a spinning loader; finished, aborted and unknown
// sessions stay still, and Reduce Motion freezes the loader too.
func TestSessionRowStatusGlyphsAndMotion(t *testing.T) {
	cases := []struct {
		activity, label string
		animates        bool
	}{{"running", "进行中", true}, {"completed", "已结束", false}, {"aborted", "已中止", false}, {"", "状态未知", false}}
	for _, item := range cases {
		for _, reduce := range []bool{false, true} {
			session := bindings.SessionSummary{ID: "synthetic-" + item.activity, Path: "/synthetic/session.jsonl", Objective: "合成会话", Agent: "Codex", Activity: item.activity, UpdatedAt: "2026-11-28T10:54:00Z"}
			app := &App{}
			tt := ui.NewTesterWith(func(c *ui.Context) {
				app.applyWorkbenchTheme(c)
				ui.Column(c).Width(272).Padding(30, 8).Children(func() { app.sessionRow(c, session, false) })
			}, 640, 240, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: reduce}})
			tt.Advance(time.Second)
			if !tt.HasText(item.label) {
				t.Fatalf("%q: status label %q missing: %q", item.activity, item.label, tt.Texts())
			}
			if want := item.animates && !reduce; tt.FramePending() != want {
				t.Fatalf("%q reduce=%t: frame pending = %t, want %t", item.activity, reduce, tt.FramePending(), want)
			}
		}
	}
}
