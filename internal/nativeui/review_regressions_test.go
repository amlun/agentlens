package nativeui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo/ui"
)

func reviewEvents(first, last int) []bindings.Event {
	events := make([]bindings.Event, 0, last-first+1)
	for i := first; i <= last; i++ {
		events = append(events, bindings.Event{ID: fmt.Sprintf("synthetic-%d", i), Sequence: uint64(i), Type: "assistant"})
	}
	return events
}

func TestEvidenceReadPreservesSessionView(t *testing.T) {
	path := "../testdata/codex/basic.jsonl"
	a := &App{backend: bindings.NewApp(nil), selected: path, selectionTicket: 1}
	t.Cleanup(func() { _ = a.Close() })
	latest, err := a.backend.GetTimeline(path, 0, 120)
	if err != nil || len(latest.Events) == 0 {
		t.Fatalf("fixture timeline: %v", err)
	}
	id := latest.Events[0].ID
	page, detail, err, current := a.readWatchedSession(path, id, 1)
	if err != nil || !current {
		t.Fatalf("evidence read: current=%v err=%v", current, err)
	}
	if page.Session == nil || page.Session.Summary.ID == "" || page.Watch == 0 || detail.ID != id {
		t.Fatalf("evidence lost session metadata or detail: page=%+v detail=%+v", page, detail)
	}
}

func TestQueuedWatcherSkipsSupersededSelection(t *testing.T) {
	oldPath, newPath := "../testdata/codex/basic.jsonl", "../testdata/codex/runtime.jsonl"
	a := &App{backend: bindings.NewApp(nil), selected: oldPath, selectionTicket: 1}
	t.Cleanup(func() { _ = a.Close() })
	// Hold the replacement gate as an earlier slow read would do.
	a.watchMu.Lock()
	started, done := make(chan struct{}), make(chan bool, 1)
	go func() {
		close(started)
		_, _, _, current := a.readWatchedSession(oldPath, "", 1)
		done <- current
	}()
	<-started
	a.mu.Lock()
	a.selected, a.selectionTicket = newPath, 2
	a.mu.Unlock()
	select {
	case <-done:
		a.watchMu.Unlock()
		t.Fatal("watcher read bypassed the replacement gate")
	default:
	}
	a.watchMu.Unlock()
	page, _, err, current := a.readWatchedSession(newPath, "", 2)
	if err != nil || !current || page.Watch == 0 {
		t.Fatalf("new selection failed: current=%v err=%v", current, err)
	}
	select {
	case current := <-done:
		if current {
			t.Fatal("superseded selection restarted its watcher")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("queued watcher did not finish")
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, current := a.readWatchedSession(newPath, "", 2); current {
		t.Fatal("closed app restarted a watcher")
	}
}

func TestOlderPaginationRetainsEveryRequestedPage(t *testing.T) {
	a := &App{events: reviewEvents(601, 960), hasOlder: true, oldest: 601}
	for first := 481; first >= 1; first -= 120 {
		a.prependTimelineLocked(bindings.TimelinePage{Events: reviewEvents(first, first+119), HasOlder: first > 1, Oldest: uint64(first)})
		if len(a.events) != 360 || a.events[0].Sequence != uint64(first) || a.events[359].Sequence != uint64(first+359) || a.oldest != uint64(first) || a.hasOlder != (first > 1) || !a.timelineDetached {
			t.Fatalf("older page %d was skipped or has an invalid cursor: oldest=%d hasOlder=%v range=%d..%d", first, a.oldest, a.hasOlder, a.events[0].Sequence, a.events[len(a.events)-1].Sequence)
		}
	}
}

func TestLiveTrimKeepsDroppedHistoryAccessible(t *testing.T) {
	a := &App{selected: "synthetic.jsonl", events: reviewEvents(1, 360), oldest: 1}
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: reviewEvents(361, 480)})
	if len(a.events) != 360 || !a.hasOlder || a.oldest != 121 || a.events[0].Sequence != a.oldest {
		t.Fatalf("live trim lost history: len=%d oldest=%d hasOlder=%v", len(a.events), a.oldest, a.hasOlder)
	}
	a.prependTimelineLocked(bindings.TimelinePage{Events: reviewEvents(1, 120), Oldest: 1})
	if a.events[0].Sequence != 1 || a.oldest != 1 || a.hasOlder || !a.timelineDetached {
		t.Fatal("trimmed history could not be restored")
	}
}

func TestDetachedHistoryUpdatesLoadedRecordsWithoutAppendingTail(t *testing.T) {
	a := &App{selected: "synthetic.jsonl", events: reviewEvents(1, 120), oldest: 1, timelineDetached: true, timelinePaused: true, timelineSeenSequence: 960}
	updated := a.events[0]
	updated.Text = "synthetic updated result"
	push := bindings.TimelinePush{Path: a.selected, Events: append([]bindings.Event{updated}, reviewEvents(961, 1440)...)}
	a.applyTimelinePush(push)
	a.applyTimelinePush(push)
	if len(a.events) != 120 || a.events[0].Text != updated.Text || a.events[119].Sequence != 120 || a.oldest != 1 || a.timelineNewEvents != 480 {
		t.Fatalf("tail replaced historical records or inflated unread count: len=%d oldest=%d unread=%d", len(a.events), a.oldest, a.timelineNewEvents)
	}
	a.timelinePaused, a.timelineNewEvents = false, 0
	a.finishLatestTimeline(a.selected, a.selectionTicket, bindings.TimelinePage{Events: reviewEvents(1321, 1440), HasOlder: true, Oldest: 1321}, nil)
	if a.timelineDetached || a.events[0].Sequence != 1321 {
		t.Fatal("return latest did not reattach to the tail")
	}
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: reviewEvents(1441, 1441)})
	if len(a.events) != 121 || a.events[120].Sequence != 1441 {
		t.Fatal("reattached timeline stopped receiving tail records")
	}
}

func TestReturnLatestTrimUpdatesHistoryCursor(t *testing.T) {
	a := &App{selected: "synthetic.jsonl", latestQueued: reviewEvents(121, 480), loadingLatest: true, timelineDetached: true}
	a.finishLatestTimeline(a.selected, 0, bindings.TimelinePage{Events: reviewEvents(1, 120), Oldest: 1}, nil)
	if len(a.events) != 360 || a.oldest != 121 || !a.hasOlder || a.timelineDetached {
		t.Fatal("queued live events lost history availability when returning latest")
	}
}

func TestDetachedTimelineResetReattachesAndRestartsUnreadCursor(t *testing.T) {
	a := &App{selected: "synthetic.jsonl", events: reviewEvents(1, 120), timelinePaused: true, timelineDetached: true, timelineSeenSequence: 960, timelineNewEvents: 20}
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Reset: true, Events: reviewEvents(1, 5)})
	a.applyTimelinePush(bindings.TimelinePush{Path: a.selected, Events: reviewEvents(6, 6)})
	if a.timelineDetached || len(a.events) != 6 || a.timelineNewEvents != 1 {
		t.Fatal("reset retained a detached window or stale unread cursor")
	}
}

func TestOverviewEvidenceCardsOpenMonitor(t *testing.T) {
	for _, tc := range []struct{ label, filter string }{{"验证闭环率", "command"}, {"未恢复失败", "issue"}} {
		t.Run(tc.label, func(t *testing.T) {
			a := &App{view: viewAnalytics, analyticsDays: 7, analytics: &store.AnalyticsDashboard{TotalSessions: 1, MutatingSessions: 1, VerifiedSessions: 1, VerifiedSessionPath: "synthetic.jsonl", UnresolvedFailures: 1, UnresolvedSessionPath: "synthetic.jsonl"}}
			tt := ui.NewTester(a.viewContent, 1440, 900)
			tt.Advance(time.Second)
			if err := tt.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			if a.view != viewMonitor || a.selected != "synthetic.jsonl" || a.timelineFilter != tc.filter {
				t.Fatalf("card did not reveal monitor evidence: view=%d path=%s filter=%s", a.view, a.selected, a.timelineFilter)
			}
		})
	}
}

func TestHotspotEvidenceDismissesOverlayAndRestoresCommands(t *testing.T) {
	hotspot := &store.HotspotFile{Path: "synthetic.go", LatestSessionPath: "synthetic.jsonl", LatestEventID: "synthetic-1", LatestLine: 1}
	a := &App{view: viewAnalytics, analyticsPage: analyticsFiles, selectedHotspot: hotspot, analytics: &store.AnalyticsDashboard{TotalSessions: 1, Hotspots: []store.HotspotFile{*hotspot}}}
	tt := ui.NewTester(a.viewContent, 1440, 900)
	tt.Advance(time.Second)
	if err := tt.Click("查看最新触碰 · 第 1 行 →"); err != nil {
		t.Fatal(err)
	}
	if a.view != viewMonitor || a.selectedHotspot != nil || a.selectedID != hotspot.LatestEventID {
		t.Fatal("hotspot evidence retained its blocking overlay")
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.commandOpen {
		t.Fatal("hotspot evidence left the monitor command palette disabled")
	}
}
