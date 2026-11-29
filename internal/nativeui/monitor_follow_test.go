package nativeui

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func followFixture() *App {
	a := screenshotApp()
	a.selectedID, a.detail = "", nil
	a.timelinePaused = false
	a.events = nil
	for i := 0; i < 40; i++ {
		a.events = append(a.events, bindings.Event{ID: fmt.Sprintf("follow-%d", i), TurnID: "demo-turn", Sequence: uint64(i + 1), Line: uint64(i + 1), Type: "assistant", Text: fmt.Sprintf("第 %d 条合成日志\n已处理这一步，继续执行下一步。", i+1)})
	}
	return a
}

func TestTimelineFollowAppendsAtEndAndManualScrollPauses(t *testing.T) {
	for _, preference := range []ui.Preferences{{}, {ReduceMotion: true, HighContrast: true}} {
		a := followFixture()
		tt := ui.NewTester(a.viewContent, 980, 800)
		tt.SetPreferences(preference)
		tt.Advance(time.Second)
		if a.timelineScroll.MaxY < 100 || math.Abs(float64(a.timelineScroll.Y-a.timelineScroll.MaxY)) > 2 {
			t.Fatalf("initial log did not follow end: %+v", a.timelineScroll)
		}
		a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: []bindings.Event{{ID: "follow-live", TurnID: "demo-turn", Sequence: 41, Line: 41, Type: "assistant", Text: "实时追加的合成日志"}}})
		tt.Frame()
		tt.Advance(time.Second)
		if a.timelinePaused || math.Abs(float64(a.timelineScroll.Y-a.timelineScroll.MaxY)) > 2 {
			t.Fatalf("append did not follow the new end: %+v", a.timelineScroll)
		}
		area, ok := tt.Find("时间线阅读区")
		if !ok {
			t.Fatal("missing tracked reading container")
		}
		tt.Scroll(area.X+area.W/2, area.Y+area.H/2, 0, -220)
		tt.Advance(time.Second)
		if !a.timelinePaused || a.timelineScroll.Y >= a.timelineScroll.MaxY-2 {
			t.Fatalf("manual upward scroll did not pause: %+v", a.timelineScroll)
		}
		y := a.timelineScroll.Y
		a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: []bindings.Event{{ID: "follow-next", TurnID: "demo-turn", Sequence: 42, Line: 42, Type: "assistant", Text: "暂停阅读期间收到的新事件"}}})
		tt.Frame()
		tt.Advance(time.Second)
		if math.Abs(float64(a.timelineScroll.Y-y)) > 2 || a.timelineNewEvents != 1 {
			t.Fatalf("paused append stole viewport or lost unread count: y=%.0f now=%.0f unread=%d", y, a.timelineScroll.Y, a.timelineNewEvents)
		}
		if err := tt.Click("返回最新"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if a.timelinePaused || a.timelineNewEvents != 0 || math.Abs(float64(a.timelineScroll.Y-a.timelineScroll.MaxY)) > 2 {
			t.Fatal("return to latest did not resume following")
		}
		if tt.FramePending() {
			t.Fatal("idle log follow keeps requesting frames")
		}
	}
}

func TestTimelineFollowFiltersPauseAndResumeClearsThem(t *testing.T) {
	a := followFixture()
	a.timelineFilter, a.timelineQuery, a.focusedPath = "command", "go test", "internal/config/load.go"
	a.prepareTimelineScroll()
	if !a.timelinePaused {
		t.Fatal("filtered view did not suspend follow")
	}
	a.resumeTimelineFollow()
	if a.timelinePaused || a.timelineQuery != "" || a.timelineFilter != "all" || a.focusedPath != "" || !a.timelineResumeRequested {
		t.Fatal("return latest did not restore an unfiltered tail")
	}
}

func TestTimelinePushUnreadCountsIgnoreRepeatedEvidenceAndOtherSessions(t *testing.T) {
	a := followFixture()
	a.timelinePaused = true
	e := bindings.Event{ID: "new-tail", Sequence: 41, Line: 41, Type: "assistant", Text: "合成更新"}
	a.applyTimelinePush(bindings.TimelinePush{Path: "/demo/other.jsonl", Events: []bindings.Event{e}})
	if len(a.events) != 40 || a.timelineNewEvents != 0 {
		t.Fatal("another session changed active viewport")
	}
	push := bindings.TimelinePush{Path: a.selected, Events: []bindings.Event{e, e}}
	a.applyTimelinePush(push)
	a.applyTimelinePush(push)
	if a.timelineNewEvents != 1 || len(a.events) != 41 {
		t.Fatalf("duplicate update inflated unread count: %d / %d", a.timelineNewEvents, len(a.events))
	}
	a.closed = true
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Reset: true})
	if len(a.events) != 41 {
		t.Fatal("closed app accepted a delayed timeline callback")
	}
}

func TestTimelineReturnLatestReadsTailAndKeepsConcurrentPushes(t *testing.T) {
	a := followFixture()
	a.loadingLatest = true
	page := bindings.TimelinePage{Events: []bindings.Event{{ID: "latest-page", Sequence: 100, Line: 100, Type: "assistant", Text: "分页读取的真正最新记录"}}, HasOlder: true, Oldest: 100}
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: []bindings.Event{{ID: "during-read", Sequence: 101, Line: 101, Type: "assistant", Text: "返回最新期间追加"}}})
	a.finishLatestTimeline(a.selected, a.selectionTicket, page, nil)
	if len(a.events) != 2 || a.events[0].ID != "latest-page" || a.events[1].ID != "during-read" || a.loadingLatest || len(a.latestQueued) != 0 || !a.timelineResumeRequested || !a.hasOlder || a.oldest != 100 {
		t.Fatalf("tail read dropped concurrent evidence or retained old history: %+v", a.events)
	}
}

func TestTimelineLateTailReadDoesNotOverrideSessionOrReadingChoice(t *testing.T) {
	a := followFixture()
	page := bindings.TimelinePage{Events: []bindings.Event{{ID: "late-tail", Sequence: 200}}}
	a.finishLatestTimeline("/demo/not-selected.jsonl", a.selectionTicket, page, nil)
	a.finishLatestTimeline(a.selected, a.selectionTicket+1, page, nil)
	if len(a.events) != 40 {
		t.Fatal("old session or old request replaced the current timeline")
	}
	a.loadingLatest = true
	a.selectLoadedTimelineEvent(a.events[0])
	a.finishLatestTimeline(a.selected, a.selectionTicket, page, nil)
	if !a.timelinePaused || a.loadingLatest || a.selectedID != "follow-0" || len(a.events) != 40 {
		t.Fatal("in-flight return overrode a newer manual reading action")
	}
}

func TestTimelineTailReadErrorPreservesEvidenceAndCanRetry(t *testing.T) {
	a := followFixture()
	a.loadingLatest = true
	a.finishLatestTimeline(a.selected, a.selectionTicket, bindings.TimelinePage{}, fmt.Errorf("合成读取错误"))
	if len(a.events) != 40 || !a.timelinePaused || a.loadingLatest || a.errorText != "合成读取错误" {
		t.Fatal("failed return discarded evidence or hid the error")
	}
}
