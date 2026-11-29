package nativeui

import "github.com/egoist/mygo/ui"

type monitorSplitState struct {
	left, center                   float32
	width                          float32
	preferredLeft, preferredCenter float32
	sessions, inspector            bool
	initialized                    bool
}

func (a *App) renderMonitor(c *ui.Context) {
	width, _ := c.Size()
	a.mu.RLock()
	showSessions, showInspector := a.showSessions, a.showInspector
	preferredLeft, preferredCenter := a.leftWidth, a.centerWidth
	a.mu.RUnlock()
	root := ui.Box(c.Key("monitor-workbench")).Fill().MinWidth(0).Clip()
	state := ui.Local(root, "split-layout", func() monitorSplitState { return monitorSplitState{} })
	if !state.initialized || state.width != width || state.sessions != showSessions || state.inspector != showInspector || state.preferredLeft != preferredLeft || state.preferredCenter != preferredCenter {
		state.left, state.center = monitorPaneWidths(width, showSessions, showInspector, preferredLeft, preferredCenter)
		state.width, state.sessions, state.inspector = width, showSessions, showInspector
		state.preferredLeft, state.preferredCenter = preferredLeft, preferredCenter
		state.initialized = true
	} else {
		state.left, state.center = monitorPaneWidths(width, showSessions, showInspector, state.left, state.center)
	}
	// v0.10 Split has no MinLeft/MinRight setters. Clamp its persistent shown
	// sizes instead; its native splitter still supplies drag, keyboard access,
	// clipping and double-click reset. Viewport resizes never erase preferences.
	root.Children(func() {
		centerSplit := func() {
			room := width - state.left
			if showSessions {
				room--
			}
			split := ui.Split(c.Key("monitor-center-split"), &state.center, func() { a.renderTimeline(c) }, func() { a.renderInspector(c) }).Fill().MinWidth(0).SplitReset(max(float32(340), room-1-monitorDefaultInspectorWidth(width)))
			if split.Changed() {
				a.mu.Lock()
				a.centerWidth = state.center
				a.mu.Unlock()
				state.preferredCenter = state.center
			}
		}
		if showSessions {
			right := func() { a.renderTimeline(c) }
			if showInspector {
				right = centerSplit
			}
			split := ui.Split(c.Key("monitor-left-split"), &state.left, func() { a.renderSessionSidebar(c) }, right).Fill().MinWidth(0).SplitReset(272)
			if split.Changed() {
				a.mu.Lock()
				a.leftWidth = state.left
				a.mu.Unlock()
				state.preferredLeft = state.left
			}
			return
		}
		if showInspector {
			centerSplit()
			return
		}
		a.renderTimeline(c)
	})
}

func monitorPaneWidths(width float32, sessions, inspector bool, preferredLeft, preferredCenter float32) (left, center float32) {
	const minLeft, minCenter, minRight = float32(200), float32(340), float32(280)
	if preferredLeft <= 0 {
		preferredLeft = 272
	}
	if sessions {
		rightMinimum := minCenter + 1
		if inspector {
			rightMinimum += minRight + 1
		}
		left = min(max(preferredLeft, minLeft), max(minLeft, width-rightMinimum))
	}
	room := width - left
	if sessions {
		room--
	}
	if !inspector {
		return left, room
	}
	if preferredCenter <= 0 {
		preferredCenter = room - 1 - monitorDefaultInspectorWidth(width)
	}
	center = min(max(preferredCenter, minCenter), max(minCenter, room-1-minRight))
	return left, center
}

// A fresh workbench gives the timeline the spare width, while explicit user
// splitter sizes remain untouched. Narrow windows keep the inspector at 280.
func monitorDefaultInspectorWidth(width float32) float32 {
	return min(float32(344), max(float32(280), width*.24))
}
