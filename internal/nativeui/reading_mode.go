package nativeui

// Focus is a reversible presentation choice, not a change to the agent or log.
func (a *App) toggleFocusMode() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.focusMode {
		a.showSessions, a.showInspector = a.focusRestoreSessions, a.focusRestoreInspector
		a.focusMode = false
		return
	}
	a.focusRestoreSessions, a.focusRestoreInspector = a.showSessions, a.showInspector
	a.showSessions, a.showInspector, a.focusMode = false, false, true
}

func (a *App) toggleSessionsPane() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.focusMode = false
	a.showSessions = !a.showSessions
}

func (a *App) toggleInspectorPane() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.focusMode = false
	a.showInspector = !a.showInspector
}
