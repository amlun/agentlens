package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func (a *App) jumpToTurn(turnID string) {
	a.mu.RLock()
	events, session := append([]bindings.Event(nil), a.events...), a.session
	filter, query, focusedPath := a.timelineFilter, a.timelineQuery, a.focusedPath
	var firstEvent string
	if a.session != nil {
		for _, turn := range a.session.Turns {
			if turn.ID == turnID {
				firstEvent = turn.FirstEventID
				break
			}
		}
	}
	path := a.selected
	a.mu.RUnlock()
	// Prefer the first matching event. If this turn has no match, an explicit
	// jump still reveals its first event without clearing the user's filters.
	for _, event := range monitorFilteredEvents(events, session, filter, query, focusedPath) {
		if event.TurnID == turnID {
			a.selectTimelineEvent(event)
			return
		}
	}
	for _, event := range events {
		if event.TurnID == turnID {
			a.selectTimelineEvent(event)
			return
		}
	}
	if firstEvent != "" {
		a.jumpToPathEvent(path, firstEvent)
	}
}

func (a *App) jumpToEvent(eventID string) {
	a.mu.RLock()
	path := a.selected
	for _, event := range a.events {
		if event.ID == eventID {
			a.mu.RUnlock()
			a.selectTimelineEvent(event)
			return
		}
	}
	a.mu.RUnlock()
	a.jumpToPathEvent(path, eventID)
}

func (a *App) jumpToPathEvent(path, eventID string) {
	if path == "" || eventID == "" || a.window == nil {
		return
	}
	a.mu.Lock()
	a.loadingSession = true
	a.pauseTimelineFollowLocked()
	a.timelinePointerID = ""
	a.eventDetailTicket++
	a.eventDetailLoading, a.eventDetailError = false, ""
	a.errorText = ""
	a.inspectorTab = inspectorEvent
	a.selectionTicket++
	ticket := a.selectionTicket
	a.mu.Unlock()
	go func() {
		page, err := a.backend.GetTimelineAround(path, eventID, 120)
		var detail bindings.Event
		if err == nil {
			detail, err = a.backend.GetEvent(path, eventID)
		}
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ticket != a.selectionTicket || path != a.selected {
				return
			}
			a.loadingSession = false
			if err != nil {
				a.errorText = err.Error()
				return
			}
			a.events = append([]bindings.Event(nil), page.Events...)
			a.selectedID = eventID
			a.detail = &detail
			a.hasOlder, a.oldest = page.HasOlder, page.Oldest
			a.timelineDetached = page.HasNewer
		})
	}()
}

func (a *App) stepSelection(direction int) {
	a.mu.RLock()
	events, session := append([]bindings.Event(nil), a.events...), a.session
	selected, filter, query, focusedPath := a.selectedID, a.timelineFilter, a.timelineQuery, a.focusedPath
	a.mu.RUnlock()
	visible := monitorFilteredEvents(events, session, filter, query, focusedPath)
	if len(visible) == 0 {
		return
	}
	index := -1
	for i := range visible {
		if visible[i].ID == selected {
			index = i
			break
		}
	}
	if index < 0 {
		if direction < 0 {
			index = len(visible) - 1
		} else {
			index = 0
		}
	} else {
		index = max(0, min(len(visible)-1, index+direction))
	}
	a.selectTimelineEvent(visible[index])
}

func monitorFilteredEvents(events []bindings.Event, session *bindings.SessionView, filter, query, focusedPath string) []bindings.Event {
	var visible []bindings.Event
	var signals []bindings.Signal
	if session != nil {
		signals = session.Signals
	}
	for _, event := range events {
		if matchesEvent(event, filter, query, focusedPath, signals) {
			visible = append(visible, event)
		}
	}
	return visible
}

// jumpSelectionEdge navigates only the loaded, filtered page; complete evidence
// is fetched on demand. It does not claim an edge of the entire session.
func (a *App) jumpSelectionEdge(last bool) {
	a.mu.RLock()
	events, session := append([]bindings.Event(nil), a.events...), a.session
	filter, query, focusedPath := a.timelineFilter, a.timelineQuery, a.focusedPath
	a.mu.RUnlock()
	visible := monitorFilteredEvents(events, session, filter, query, focusedPath)
	if len(visible) == 0 {
		return
	}
	index := 0
	if last {
		index = len(visible) - 1
	}
	a.selectTimelineEvent(visible[index])
}

func (a *App) selectLoadedTimelineEvent(event bindings.Event) {
	a.mu.Lock()
	a.selectionTicket++
	a.loadingSession = false
	a.loadingLatest, a.latestQueued, a.timelineResumeRequested = false, nil, false
	a.timelinePointerID = ""
	a.selectedID = event.ID
	a.pauseTimelineFollowLocked()
	snapshot := event
	a.detail = &snapshot // Show the chosen record immediately, not stale detail.
	a.eventDetailTicket++
	a.eventDetailLoading, a.eventDetailError = false, ""
	a.inspectorTab = inspectorEvent
	if !a.focusMode {
		a.showInspector = true
	}
	a.mu.Unlock()
}

// Normal navigation retains the complete-detail read. An in-memory/headless
// view can still exercise the same selection and native positioning behavior.
func (a *App) selectTimelineEvent(event bindings.Event) {
	a.mu.RLock()
	canReadDetail := a.backend != nil && a.window != nil
	a.mu.RUnlock()
	if canReadDetail {
		a.openEvent(event.ID)
	} else {
		a.selectLoadedTimelineEvent(event)
	}
}

func (a *App) openSessionAt(path, eventID string) {
	if path == "" {
		return
	}
	if eventID == "" {
		a.openSession(path)
		return
	}
	a.mu.Lock()
	a.selected = path
	a.session = nil
	a.events = nil
	a.detail = nil
	a.selectedID = eventID
	a.hasOlder = false
	a.oldest = 0
	a.loadingSession = true
	a.timelinePaused = true
	a.timelineDetached, a.timelineSeenSequence = true, 0
	a.timelineNewEvents = 0
	a.loadingOlder = false
	a.loadingLatest, a.latestQueued, a.timelineResumeRequested = false, nil, false
	a.timelinePointerID = ""
	a.eventDetailTicket++
	a.eventDetailLoading, a.eventDetailError = false, ""
	a.errorText = ""
	a.inspectorTab = inspectorEvent
	a.selectionTicket++
	ticket := a.selectionTicket
	a.mu.Unlock()
	a.loadWatchedSession(path, eventID, ticket)
}

// Serialize the complete read against watcher replacement, including evidence
// reads that use the watched session cache. Recheck queued selections first.
func (a *App) readWatchedSession(path, eventID string, ticket uint64) (bindings.TimelinePage, bindings.Event, error, bool) {
	a.watchMu.Lock()
	defer a.watchMu.Unlock()
	a.mu.RLock()
	current := !a.closed && a.selected == path && a.selectionTicket == ticket
	a.mu.RUnlock()
	if !current {
		return bindings.TimelinePage{}, bindings.Event{}, nil, false
	}
	page, err := a.backend.StartWatching(path)
	a.mu.Lock()
	if ticket == a.selectionTicket && path == a.selected {
		for _, event := range page.Events {
			a.timelineSeenSequence = max(a.timelineSeenSequence, event.Sequence)
		}
	}
	a.mu.Unlock()
	var detail bindings.Event
	if err == nil && eventID != "" {
		initial := page
		page, err = a.backend.GetTimelineAround(path, eventID, 120)
		page.Session, page.Watch = initial.Session, initial.Watch
		if err == nil {
			detail, err = a.backend.GetEvent(path, eventID)
		}
	}
	return page, detail, err, true
}

func (a *App) loadWatchedSession(path, eventID string, ticket uint64) {
	// Headless views can exercise navigation without starting a native window.
	if a.backend == nil || a.window == nil {
		return
	}
	go func() {
		page, detail, err, current := a.readWatchedSession(path, eventID, ticket)
		if !current {
			return
		}
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.closed || ticket != a.selectionTicket || path != a.selected {
				return
			}
			a.loadingSession = false
			if err != nil {
				a.errorText = err.Error()
				return
			}
			a.events = append([]bindings.Event(nil), page.Events...)
			a.hasOlder, a.oldest = page.HasOlder, page.Oldest
			a.timelineDetached = page.HasNewer
			for _, event := range page.Events {
				a.timelineSeenSequence = max(a.timelineSeenSequence, event.Sequence)
			}
			if page.Session != nil {
				snapshot := *page.Session
				a.session = &snapshot
			}
			if eventID != "" {
				a.detail = &detail
			}
		})
	}()
}

func eventTime(value string) time.Time { return parseTime(value) }

func categoryLabel(category string) string {
	switch category {
	case "explore":
		return i18n.T("explore")
	case "mutate":
		return i18n.T("changes")
	case "verify":
		return i18n.T("verification")
	case "git":
		return "Git"
	case "other":
		return i18n.T("other")
	default:
		return category
	}
}

func phaseSummary(phases bindings.PhaseCounts) string {
	parts := make([]string, 0, 5)
	for _, part := range []struct {
		label string
		count int
	}{{i18n.T("explore"), phases.Explore}, {i18n.T("changes"), phases.Mutate}, {i18n.T("verification"), phases.Verify}, {"Git", phases.Git}, {i18n.T("other"), phases.Other}} {
		if part.count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", part.label, part.count))
		}
	}
	return strings.Join(parts, " · ")
}

func metricChip(c *ui.Context, label, value string, color ui.Color) {
	t := c.Theme()
	ui.Row(c).Gap(5).Padding(5, 7).Background(t.Surface).Border(1, t.Border).Radius(t.Radius).Children(func() {
		ui.Text(c, label).TextColor(t.TextMuted).FontSize(9)
		ui.Text(c, value).Bold().TextColor(color).FontSize(9)
	})
}

func colorWhen(condition bool, yes, no ui.Color) ui.Color {
	if condition {
		return yes
	}
	return no
}

func emptyState(c *ui.Context, title, description string) {
	t := c.Theme()
	ui.Column(c).Padding(22, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "◌").FontSize(24).TextColor(t.Accent)
		ui.Text(c, title).Bold().FontSize(12)
		ui.Text(c, description).Wrap().TextColor(t.TextMuted).FontSize(10)
	})
}
