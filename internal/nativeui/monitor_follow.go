package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"math"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// applyTimelinePush runs on the window's UI callback. Detached history only
// accepts updates to loaded records; new tail records wait for return-to-latest.
func (a *App) applyTimelinePush(push bindings.TimelinePush) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || (push.Path != "" && push.Path != a.selected) {
		return
	}
	if a.loadingLatest {
		a.latestQueued = mergeTimeline(a.latestQueued, push.Events, 360)
	}
	if push.Reset {
		a.timelineSeenSequence, a.timelineNewEvents = 0, 0
	}
	if a.timelinePaused && !push.Reset {
		seen := make(map[string]bool, len(a.events))
		lastSequence := a.timelineSeenSequence
		for _, event := range a.events {
			seen[event.ID] = true
			lastSequence = max(lastSequence, event.Sequence)
		}
		for _, event := range push.Events {
			if event.ID != "" && !seen[event.ID] && event.Sequence > lastSequence {
				a.timelineNewEvents++
				seen[event.ID] = true
			}
		}
	}
	for _, event := range push.Events {
		a.timelineSeenSequence = max(a.timelineSeenSequence, event.Sequence)
	}
	if push.Reset {
		a.setLatestTimelineLocked(push.Events, push.HasOlder)
	} else if a.timelineDetached {
		updates := make(map[string]bindings.Event, len(push.Events))
		for _, event := range push.Events {
			updates[event.ID] = event
		}
		for i, event := range a.events {
			if updated, ok := updates[event.ID]; ok {
				a.events[i] = updated
			}
		}
	} else {
		a.setLatestTimelineLocked(mergeTimeline(a.events, push.Events, 0), a.hasOlder)
	}
	if push.Session != nil {
		snapshot := *push.Session
		a.session = &snapshot
	}
	a.refreshSelectedEventLocked(push.Events)
	a.message = i18n.T("live_update_received")
}

// Keep the requested older end, detaching only when the tail is discarded.
func (a *App) prependTimelineLocked(page bindings.TimelinePage) {
	events := mergeTimeline(page.Events, a.events, 0)
	if len(events) > 360 {
		events = events[:360]
		a.timelineDetached = true
	}
	a.events, a.hasOlder = events, page.HasOlder
	a.oldest = 0
	if len(events) > 0 {
		a.oldest = events[0].Sequence
	}
}

// Trimming a live window creates accessible history even if the original page
// contained the whole session. Its cursor always names the retained boundary.
func (a *App) setLatestTimelineLocked(events []bindings.Event, hasOlder bool) {
	events = mergeTimeline(nil, events, 0)
	if len(events) > 360 {
		events = events[len(events)-360:]
		hasOlder = true
	}
	a.events, a.hasOlder, a.timelineDetached = events, hasOlder, false
	a.oldest = 0
	if len(events) > 0 {
		a.oldest = events[0].Sequence
		a.timelineSeenSequence = max(a.timelineSeenSequence, events[len(events)-1].Sequence)
	}
}

// TrackScroll exposes actual wheel/trackpad/scrollbar movement. Follow decisions
// happen before rendering; the timeline's end anchor reveals after layout. Never
// feed an unbounded offset into every build: tooltip anchors need real bounds.
func (a *App) prepareTimelineScroll() *ui.ScrollState {
	a.mu.Lock()
	defer a.mu.Unlock()
	filtered := strings.TrimSpace(a.timelineQuery) != "" || (a.timelineFilter != "" && a.timelineFilter != "all") || a.focusedPath != ""
	atEnd := a.timelineScroll.Y+2 >= a.timelineScroll.MaxY
	// A downward move while content has not shrunk is a scroll back to the
	// tail. Appended rows can increase the extent after the last view build;
	// a layout clamp after collapsing content must not resume on its own.
	scrolledDown := a.timelineScrollReady && a.timelineScroll.Y > a.timelineLastScrollY+.5 && a.timelineScroll.MaxY >= a.timelineLastScrollMax-.5
	if filtered || a.timelineDetached {
		a.timelinePaused = true
	} else if a.timelineScrollReady && a.timelineScroll.MaxY > 1 && !atEnd {
		a.timelinePaused = true
	} else if atEnd && scrolledDown && !a.loadingLatest {
		a.timelinePaused = false
	}
	a.timelineLastScrollY, a.timelineLastScrollMax = a.timelineScroll.Y, a.timelineScroll.MaxY
	if !a.timelinePaused {
		a.timelineNewEvents = 0
	}
	a.timelineScrollReady = true
	return &a.timelineScroll
}

func (a *App) pauseTimelineFollow() {
	a.mu.Lock()
	a.pauseTimelineFollowLocked()
	a.mu.Unlock()
}

func (a *App) pauseTimelineFollowLocked() {
	a.timelinePaused = true
	// Layout can have advanced the tail since prepareTimelineScroll last
	// ran. That movement preceded this pause; don't mistake it for a later
	// user scroll to the end.
	a.timelineLastScrollY, a.timelineLastScrollMax = a.timelineScroll.Y, a.timelineScroll.MaxY
}

func (a *App) resumeTimelineFollow() {
	a.mu.Lock()
	if a.loadingLatest {
		a.mu.Unlock()
		return
	}
	a.timelinePaused, a.timelineNewEvents = false, 0
	a.timelineQuery, a.timelineFilter, a.focusedPath = "", "all", ""
	a.timelineScroll.Y = math.MaxFloat32
	a.timelineResumeRequested = true
	path, ticket, backend, window := a.selected, a.selectionTicket, a.backend, a.window
	if backend == nil || window == nil || path == "" {
		a.mu.Unlock()
		return
	}
	// The loaded page might be around an old turn. Returning to its end is not
	// returning to the live tail. Read the latest page without restarting watch.
	a.loadingLatest, a.latestQueued = true, nil
	a.mu.Unlock()
	go func() {
		page, err := backend.GetTimeline(path, 0, 120)
		window.Update(func() { a.finishLatestTimeline(path, ticket, page, err) })
	}()
}

func (a *App) finishLatestTimeline(path string, ticket uint64, page bindings.TimelinePage, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || path != a.selected || ticket != a.selectionTicket {
		return
	}
	queued := a.latestQueued
	a.loadingLatest, a.latestQueued = false, nil
	// A newer explicit reading action wins over an in-flight return request.
	if a.timelinePaused {
		return
	}
	if err != nil {
		a.pauseTimelineFollowLocked()
		a.errorText = err.Error()
		return
	}
	a.setLatestTimelineLocked(mergeTimeline(page.Events, queued, 0), page.HasOlder)
	if page.Session != nil && len(queued) == 0 {
		snapshot := *page.Session
		a.session = &snapshot
	}
	a.errorText = ""
	a.timelineScroll.Y = math.MaxFloat32
	a.timelineResumeRequested = true
}

func (a *App) renderTimelineFollow(c *ui.Context) {
	a.mu.RLock()
	paused, count, loading := a.timelinePaused, a.timelineNewEvents, a.loadingLatest
	a.mu.RUnlock()
	p := designPalette(c)
	ui.Row(c.Key("timeline-follow-bar")).FillWidth().MinHeight(40).Padding(6, 12).Gap(6).AlignItems(ui.Center).Justify(ui.End).Children(func() {
		if paused || loading {
			title := i18n.T("jump_to_latest")
			if count > 0 {
				title = fmt.Sprintf(i18n.T("jump_to_latest_d_new_messages"), count)
			}
			if loading {
				title = i18n.T("loading")
			}
			ui.PrimaryButton(c.Key("resume-timeline-follow"), title).Label(i18n.T("jump_to_latest")).Height(28).Padding(4, 12).Radius(8).FontSize(12).Disabled(loading).Tooltip(i18n.T("clear_event_filters_jump_to_the")).OnClick(a.resumeTimelineFollow)
		} else {
			monitorQuietButton(c.Key("pause-timeline-follow"), i18n.T("pause_follow")).Height(28).FontSize(11).TextColor(p.Muted).OnClick(a.pauseTimelineFollow)
		}
	})
}
