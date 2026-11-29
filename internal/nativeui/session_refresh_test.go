package nativeui

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func tiedProjectSessions() []bindings.SessionSummary {
	sessions := make([]bindings.SessionSummary, 0, 6)
	for i := range 6 {
		sessions = append(sessions, bindings.SessionSummary{
			ID: fmt.Sprintf("synthetic-%d", i), Path: fmt.Sprintf("/synthetic/%d/session.jsonl", i),
			CWD: fmt.Sprintf("/synthetic/project-%d", i), Objective: "Synthetic task",
			Activity: "running", UpdatedAt: "2026-11-29T10:00:00Z",
		})
	}
	return sessions
}

func TestSessionProjectOrderStableForEqualUpdateTimes(t *testing.T) {
	sessions := tiedProjectSessions()
	for range 100 {
		groups := groupSessions(sessions)
		for i, group := range groups {
			if group.Key != sessions[i].CWD {
				t.Fatalf("equal timestamps reordered projects: index=%d got=%s want=%s", i, group.Key, sessions[i].CWD)
			}
		}
	}
	// Actual timestamp changes must still bring the active project to the top.
	sessions[5].UpdatedAt = "2026-11-29T10:00:01Z"
	if groups := groupSessions(sessions); groups[0].Key != sessions[5].CWD {
		t.Fatal("new activity no longer updates project order")
	}
}

func TestSessionSidebarRepeatedFramesKeepProjectPositions(t *testing.T) {
	a := &App{sessions: tiedProjectSessions(), listFilter: "all"}
	tt := ui.NewTester(a.renderSessionSidebar, 272, 900)
	tt.Advance(time.Second)
	positions := make(map[string]ui.Rect)
	for _, session := range a.sessions {
		label := projectLabel(session.CWD)
		rect, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing project %s", label)
		}
		positions[label] = rect
	}
	for range 30 {
		tt.Advance(20 * time.Millisecond)
		for label, before := range positions {
			if after, ok := tt.Find(label); !ok || before != after {
				t.Fatalf("running glyph repaint moved project %s: before=%+v after=%+v", label, before, after)
			}
		}
	}
}

func TestSessionRefreshCoalescesAndKeepsBackgroundScanQuiet(t *testing.T) {
	a := &App{sessions: tiedProjectSessions()}
	ticket, ok := a.beginSessionRefresh(true)
	if !ok || a.loadingList {
		t.Fatal("background refresh displayed scan progress")
	}
	if _, ok := a.beginSessionRefresh(true); ok {
		t.Fatal("overlapping background refresh started a duplicate scan")
	}
	if _, ok := a.beginSessionRefresh(false); ok || !a.loadingList || a.listTicket != ticket {
		t.Fatal("manual refresh should reveal the pending scan without starting another")
	}

	initial := &App{}
	if _, ok := initial.beginSessionRefresh(true); !ok || !initial.loadingList {
		t.Fatal("initial empty list did not show scan progress")
	}
	closed := &App{closed: true}
	if _, ok := closed.beginSessionRefresh(false); ok {
		t.Fatal("closed app started a scan")
	}
}

func TestBackgroundSessionScanDoesNotFlashSidebar(t *testing.T) {
	sessions := tiedProjectSessions()[:1]
	sessions[0].Activity = "completed"
	a := &App{sessions: sessions, listFilter: "all"}
	tt := ui.NewTester(a.renderSessionSidebar, 272, 800)
	tt.Advance(time.Second)
	before := append([]byte(nil), tt.Image().Pix...)
	if _, ok := a.beginSessionRefresh(true); !ok {
		t.Fatal("background scan was not started")
	}
	tt.Frame()
	if tt.HasText("扫描中…") || !bytes.Equal(before, tt.Image().Pix) {
		t.Fatal("background scan changed the existing sidebar before receiving data")
	}
}
