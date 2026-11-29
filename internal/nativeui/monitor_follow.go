package nativeui

import (
	"fmt"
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
	a.message = "已收到实时更新"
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

// TrackScroll exposes actual wheel/trackpad/scrollbar movement. Set the end only
// while following, before layout, so fresh content follows in the same frame.
// No timer, synthetic animation, or repeated ScrollIntoView steals the viewport.
func (a *App) prepareTimelineScroll() *ui.ScrollState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if strings.TrimSpace(a.timelineQuery) != "" || (a.timelineFilter != "" && a.timelineFilter != "all") || a.focusedPath != "" {
		a.timelinePaused = true
	}
	if a.timelineScrollReady && a.timelineScroll.MaxY > 1 && a.timelineScroll.Y+2 < a.timelineScroll.MaxY {
		a.timelinePaused = true
	}
	if !a.timelinePaused {
		a.timelineScroll.Y = math.MaxFloat32
		a.timelineNewEvents = 0
	}
	a.timelineScrollReady = true
	return &a.timelineScroll
}

func (a *App) pauseTimelineFollow() {
	a.mu.Lock()
	a.timelinePaused = true
	a.mu.Unlock()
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
		a.timelinePaused = true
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
	ui.Row(c.Key("timeline-follow-bar")).FillWidth().Padding(5, 12).Gap(6).AlignItems(ui.Center).Children(func() {
		label := "跟随最新"
		if loading {
			label = "正在返回最新…"
		} else if paused {
			label = "跟随已暂停"
		}
		ui.Text(c, label).FontSize(11).TextColor(p.Muted).Tooltip("新日志持续接收。向上阅读、筛选或选择事件时暂停自动滚动。")
		ui.Spacer(c)
		if loading {
			ui.Text(c, "读取中…").FontSize(11).TextColor(p.Muted)
		} else if paused {
			title := "返回最新"
			if count > 0 {
				title = fmt.Sprintf("返回最新 · %d 条新事件", count)
			}
			monitorQuietButton(c.Key("resume-timeline-follow"), title).Label("返回最新").FontSize(11).Tooltip("清除事件筛选，回到末尾并恢复自动跟随。").OnClick(a.resumeTimelineFollow)
		} else {
			monitorQuietButton(c.Key("pause-timeline-follow"), "暂停跟随").FontSize(11).OnClick(func() { a.mu.Lock(); a.timelinePaused = true; a.mu.Unlock() })
		}
	})
}
