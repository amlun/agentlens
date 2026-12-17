package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"

	"github.com/amlun/agentlens/internal/bindings"
)

func (a *App) openEvent(id string) {
	if id == "" {
		return
	}
	a.mu.Lock()
	path, backend, window := a.selected, a.backend, a.window
	a.selectionTicket++
	a.loadingSession = false
	a.loadingLatest, a.latestQueued, a.timelineResumeRequested = false, nil, false
	a.timelinePointerID = ""
	a.selectedID, a.detail = id, nil
	for _, event := range a.events {
		if event.ID == id {
			snapshot := event
			a.detail = &snapshot
			break
		}
	}
	a.inspectorTab = inspectorEvent
	a.pauseTimelineFollowLocked()
	if !a.focusMode {
		a.showInspector = true
	}
	a.eventDetailTicket++
	ticket := a.eventDetailTicket
	a.eventDetailError = ""
	canRead := path != "" && backend != nil && window != nil && !a.closed
	a.eventDetailLoading = canRead
	a.mu.Unlock()
	if !canRead {
		return
	}
	go a.readEventDetails(path, id, ticket)
}

func (a *App) readEventDetails(path, id string, ticket uint64) {
	a.mu.RLock()
	backend, window := a.backend, a.window
	a.mu.RUnlock()
	if backend == nil || window == nil {
		return
	}
	detail, err := backend.GetEvent(path, id)
	window.Update(func() { a.finishEventDetails(path, id, ticket, detail, err) })
}

func (a *App) finishEventDetails(path, id string, ticket uint64, detail bindings.Event, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || path != a.selected || id != a.selectedID || ticket != a.eventDetailTicket {
		return
	}
	a.eventDetailLoading = false
	if err == nil && detail.ID != id {
		err = fmt.Errorf("%s", i18n.T("loaded_events_do_not_match_the"))
	}
	if err != nil {
		a.eventDetailError = err.Error()
		return
	}
	a.eventDetailError, a.detail = "", &detail
}

// A pointer explicitly asks to inspect a message. Reveal the right pane even
// from focus mode, without bringing back the left library. Keyboard navigation
// continues to use selectTimelineEvent and can keep a focused reading layout.
func (a *App) inspectTimelineEvent(event bindings.Event) {
	a.mu.Lock()
	a.focusMode, a.showInspector = false, true
	a.mu.Unlock()
	a.selectTimelineEvent(event)
	a.mu.Lock()
	a.timelinePointerID = event.ID
	a.mu.Unlock()
}

// Called under a.mu by the live merge. Updating evidence must not change the
// user's selected tab, reopen panes or resume scrolling. A newer record also
// invalidates a complete-detail response that began before that update.
func (a *App) refreshSelectedEventLocked(incoming []bindings.Event) {
	if a.detail == nil || a.selectedID == "" {
		return
	}
	changed := false
	for _, event := range incoming {
		changed = changed || event.ID == a.selectedID
	}
	if !changed {
		return
	}
	for _, event := range a.events {
		if event.ID != a.selectedID {
			continue
		}
		snapshot := event
		previous := a.detail
		if snapshot.RawLine == "" || snapshot.RawLineTruncated && !previous.RawLineTruncated {
			snapshot.RawLine, snapshot.RawLineTruncated = previous.RawLine, previous.RawLineTruncated
		}
		sameResult := snapshot.Tool != nil && previous.Tool != nil && snapshot.Tool.ResultLine == previous.Tool.ResultLine
		if sameResult && (snapshot.ResultRawLine == "" || snapshot.ResultRawLineTruncated && !previous.ResultRawLineTruncated) {
			snapshot.ResultRawLine, snapshot.ResultRawLineTruncated = previous.ResultRawLine, previous.ResultRawLineTruncated
		}
		if len(snapshot.EvidenceRawLines) == 0 {
			snapshot.EvidenceRawLines = previous.EvidenceRawLines
		}
		a.detail = &snapshot
		a.eventDetailTicket++
		a.eventDetailError = ""
		a.eventDetailLoading = a.selected != "" && a.backend != nil && a.window != nil && !a.closed
		if a.eventDetailLoading {
			go a.readEventDetails(a.selected, a.selectedID, a.eventDetailTicket)
		}
		return
	}
}
