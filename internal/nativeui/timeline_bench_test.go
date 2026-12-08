package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// Synthetic fixtures measure the bounded desktop window separately from parser
// and index work. The production timeline retains at most 360 loaded events.
func BenchmarkTimelineLoadedWindow(b *testing.B) {
	for _, count := range []int{120, 360} {
		b.Run(fmt.Sprintf("steady-%d", count), func(b *testing.B) {
			app := benchmarkTimelineFixture(count)
			tt := ui.NewTesterWith(app.renderTimeline, 620, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			tt.Advance(time.Second)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				tt.Frame()
			}
		})
	}
	b.Run("wheel-360", func(b *testing.B) {
		app := benchmarkTimelineFixture(360)
		tt := ui.NewTesterWith(app.renderTimeline, 620, 640, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		tt.Advance(time.Second)
		area, _ := tt.Find("时间线阅读区")
		b.ReportAllocs()
		b.ResetTimer()
		for i := range b.N {
			dy := float32(-30)
			if i%2 == 0 {
				dy = 30
			}
			tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, dy)
		}
	})
}

func BenchmarkTimelineLivePush(b *testing.B) {
	for _, detached := range []bool{false, true} {
		b.Run(fmt.Sprintf("detached-%t", detached), func(b *testing.B) {
			app := benchmarkTimelineFixture(360)
			app.timelineDetached, app.timelinePaused = detached, detached
			app.timelineSeenSequence = 360
			push := bindings.TimelinePush{Path: app.selected, Events: []bindings.Event{{ID: "synthetic-live", TurnID: "turn-2", Sequence: 361, Line: 361, Type: "assistant"}}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				push.Events[0].ID = fmt.Sprintf("synthetic-live-%d", i)
				push.Events[0].Sequence, push.Events[0].Line = uint64(361+i), uint64(361+i)
				push.Events[0].Text = fmt.Sprintf("合成增量结果 %d", i)
				app.applyTimelinePush(push)
			}
		})
	}
}

func benchmarkTimelineFixture(count int) *App {
	app := monitorFixture()
	app.events = make([]bindings.Event, count)
	for i := range app.events {
		app.events[i] = bindings.Event{ID: fmt.Sprintf("benchmark-%d", i), TurnID: "turn-2", Sequence: uint64(i + 1), Line: uint64(i + 1), Type: "assistant", Text: fmt.Sprintf("合成性能消息 %d，保留原始证据用于核对。", i)}
	}
	return app
}
