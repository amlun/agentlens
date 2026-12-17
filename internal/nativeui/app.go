package nativeui

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/amlun/agentlens/internal/attention"
	"github.com/amlun/agentlens/internal/audit"
	"github.com/amlun/agentlens/internal/bindings"
	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	viewMonitor = iota
	viewAnalytics
	viewSettings
)

const (
	inspectorOverview = iota
	inspectorMessage
	inspectorRisk
	// Keep semantic aliases for existing event/turn navigation call sites.
	inspectorEvent = inspectorMessage
	inspectorTurn  = inspectorOverview
)

const (
	analyticsOverview = iota
	analyticsFiles
	analyticsFindings
)

const (
	settingsAppearance = iota
	settingsRules
	settingsIndex
)

// App is the native Go workbench. It deliberately keeps the parser and index
// behind bindings.App so the native and former web workbench share behavior.
type App struct {
	mu                     sync.RWMutex
	watchMu                sync.Mutex
	closeOnce              sync.Once
	closeErr               error
	backend                *bindings.App
	window                 *mygo.Window
	pollStop               chan struct{}
	closed                 bool
	attention              *attention.Observer
	notificationPermission *notificationPermissionManager
	attentionCancel        context.CancelFunc
	attentionDone          chan struct{}
	attentionError         string
	pendingNotification    string

	view                    int
	query                   string
	listFilter              string
	listSource              string
	selected                string
	collapsedProjects       map[string]bool
	revealedProjects        map[string]bool
	autoOpened              bool
	sessions                []bindings.SessionSummary
	listNotes               []string
	session                 *bindings.SessionView
	events                  []bindings.Event
	selectedID              string
	detail                  *bindings.Event
	eventDetailTicket       uint64
	eventDetailLoading      bool
	eventDetailError        string
	inspectorTab            int
	timelineQuery           string
	timelineFilter          string
	focusedPath             string
	hasOlder                bool
	oldest                  uint64
	loadingOlder            bool
	showSessions            bool
	showInspector           bool
	focusMode               bool
	focusRestoreSessions    bool
	focusRestoreInspector   bool
	focusTimelineSearch     bool
	timelinePaused          bool
	timelineDetached        bool
	timelineSeenSequence    uint64
	timelineNewEvents       int
	timelineScroll          ui.ScrollState
	timelineScrollReady     bool
	timelineLastScrollY     float32
	timelineLastScrollMax   float32
	timelineResumeRequested bool
	timelinePointerID       string
	loadingLatest           bool
	latestQueued            []bindings.Event
	leftWidth               float32
	centerWidth             float32
	clusterExplore          bool
	expandedClusters        map[string]bool
	commandOpen             bool
	commandQuery            string
	settingsPage            int
	ruleQuery               string
	ruleEnabled             string
	ruleEditor              *ruleEditorState
	ruleBusy                bool
	ruleError               string
	analyticsPage           int
	analyticsLevel          string
	selectedHotspot         *store.HotspotFile
	report                  reportPreviewState
	reportTicket            uint64
	reportExportTicket      uint64

	analytics        *store.AnalyticsDashboard
	analyticsProject string
	analyticsDays    int
	update           *mygo.Update
	updateBusy       bool
	updateMessage    string
	updateError      string
	rules            []guardrails.Rule
	status           *store.Status
	theme            string

	loading           bool
	loadingList       bool
	listRefreshing    bool
	loadingSession    bool
	message           string
	errorText         string
	listTicket        uint64
	selectionTicket   uint64
	analyticsTicket   uint64
	settingsTicket    uint64
	analyticsLoading  bool
	analyticsError    string
	analyticsDirty    bool
	analyticsLoadedAt time.Time
	analyticsRevision uint64
	analyticsRequest  analyticsRequest
	indexBusy         bool
}

type ruleEditorState struct {
	Draft          guardrails.Rule
	Original       guardrails.Rule
	ThresholdInput string
	Creating       bool
	Open           bool
	ConfirmDiscard bool
}

type reportPreviewState struct {
	Open          bool
	Loading       bool
	Error         string
	Redact        bool
	JSON          bool
	Format        string
	Report        *audit.Report
	Scope         string
	Path          string
	Project       string
	Days          int
	ReturnView    int
	Exporting     bool
	ExportError   string
	ExportMessage string
}

func New() *App {
	a := &App{
		listFilter: "all", timelineFilter: "all", analyticsDays: 7, theme: loadThemePreference(),
		collapsedProjects: map[string]bool{}, revealedProjects: map[string]bool{},
		showSessions: true, showInspector: true, leftWidth: 272,
		inspectorTab: inspectorOverview, analyticsLevel: "all", ruleEnabled: "all",
		expandedClusters: map[string]bool{},
		report:           reportPreviewState{Redact: true},
	}
	a.notificationPermission = newNotificationPermissionManager(newSystemNotificationPermissionBackend(), a.notificationPermissionChanged)
	mygo.Theme.SetSource(mygo.ThemeSource(a.theme))
	a.backend = bindings.NewApp(func(name string, data any) {
		a.event(name, data)
	})
	return a
}

func (a *App) Close() error {
	a.closeOnce.Do(func() {
		a.mu.Lock()
		a.closed = true
		if a.pollStop != nil {
			close(a.pollStop)
		}
		a.mu.Unlock()
		if a.attentionCancel != nil {
			a.attentionCancel()
		}
		if a.attentionDone != nil {
			<-a.attentionDone
		}
		a.watchMu.Lock()
		defer a.watchMu.Unlock()
		if a.backend != nil {
			a.closeErr = a.backend.Close()
		}
	})
	return a.closeErr
}

func (a *App) event(name string, data any) {
	if name == "agentlens:index" {
		var push bindings.IndexPush
		switch value := data.(type) {
		case bindings.IndexPush:
			push = value
		case *bindings.IndexPush:
			if value == nil {
				return
			}
			push = *value
		default:
			return
		}
		a.mu.RLock()
		window := a.window
		closed := a.closed
		a.mu.RUnlock()
		if window == nil || closed {
			return
		}
		window.Update(func() {
			if !a.applyIndexPush(push) {
				return
			}
			a.mu.RLock()
			ticket := a.settingsTicket
			a.mu.RUnlock()
			go func() {
				status, err := a.backend.GetStoreStatus()
				window.Update(func() {
					a.mu.Lock()
					defer a.mu.Unlock()
					if !a.closed && !a.indexBusy && ticket == a.settingsTicket && err == nil {
						a.status = &status
						a.errorText = ""
					}
				})
				a.refreshSessions(true)
				a.refreshVisibleAnalytics()
			}()
		})
		return
	}
	if name != "agentlens:timeline" {
		return
	}
	a.mu.RLock()
	window, closed := a.window, a.closed
	a.mu.RUnlock()
	if window == nil || closed {
		return
	}
	var push bindings.TimelinePush
	switch value := data.(type) {
	case bindings.TimelinePush:
		push = value
	case *bindings.TimelinePush:
		if value == nil {
			return
		}
		push = *value
	default:
		return
	}
	window.Update(func() { a.applyTimelinePush(push) })
}

func (a *App) start(window *mygo.Window) {
	a.mu.Lock()
	a.window = window
	a.pollStop = make(chan struct{})
	stop := a.pollStop
	a.mu.Unlock()
	a.loadSessions()
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				a.refreshSessions(true)
			}
		}
	}()
}

func (a *App) loadSessions() {
	a.refreshSessions(false)
}

// Polling and index notifications share one in-flight scan. Keep an existing
// list visible without the scan indicator unless the user explicitly refreshes.
func (a *App) beginSessionRefresh(background bool) (uint64, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed || a.indexBusy {
		return 0, false
	}
	if a.listRefreshing {
		if !background {
			a.loadingList = true
		}
		return a.listTicket, false
	}
	a.listRefreshing = true
	a.loadingList = !background || len(a.sessions) == 0
	a.errorText = ""
	a.listTicket++
	return a.listTicket, true
}

func (a *App) refreshSessions(background bool) {
	ticket, start := a.beginSessionRefresh(background)
	if !start {
		return
	}
	go func() {
		list, err := a.backend.ListSessions()
		a.window.Update(func() {
			a.mu.Lock()
			if ticket != a.listTicket {
				a.mu.Unlock()
				return
			}
			a.loadingList = false
			a.listRefreshing = false
			if a.closed {
				a.mu.Unlock()
				return
			}
			if err != nil {
				a.errorText = err.Error()
				a.mu.Unlock()
				return
			}
			a.sessions, a.listNotes = list.Sessions, list.Notes
			openPath := ""
			if !a.autoOpened && a.selected == "" && len(list.Sessions) > 0 {
				a.autoOpened = true
				openPath = list.Sessions[0].Path
			}
			a.mu.Unlock()
			if openPath != "" {
				a.openSession(openPath)
			}
		})
	}()
}

func (a *App) openSession(path string) {
	a.mu.Lock()
	a.selected = path
	a.session = nil
	a.events = nil
	a.detail = nil
	a.selectedID = ""
	a.inspectorTab = inspectorOverview
	a.eventDetailTicket++
	a.eventDetailLoading, a.eventDetailError = false, ""
	a.hasOlder = false
	a.oldest = 0
	a.loadingOlder = false
	a.timelinePaused = false
	a.timelineDetached, a.timelineSeenSequence = false, 0
	a.timelineNewEvents = 0
	a.timelineScroll = ui.ScrollState{}
	a.timelineScrollReady = false
	a.timelineResumeRequested, a.loadingLatest, a.latestQueued = false, false, nil
	a.timelinePointerID = ""
	a.timelineQuery, a.timelineFilter, a.focusedPath = "", "all", ""
	a.loadingSession = true
	a.errorText = ""
	a.selectionTicket++
	ticket := a.selectionTicket
	a.mu.Unlock()
	a.loadWatchedSession(path, "", ticket)
}

func (a *App) loadOlder() {
	a.mu.Lock()
	path, before, ticket := a.selected, a.oldest, a.selectionTicket
	if path == "" || before == 0 || !a.hasOlder || a.loadingOlder {
		a.mu.Unlock()
		return
	}
	a.loadingOlder = true
	a.pauseTimelineFollowLocked()
	a.mu.Unlock()
	go func() {
		page, err := a.backend.GetTimeline(path, before, 120)
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if ticket != a.selectionTicket || path != a.selected {
				return
			}
			a.loadingOlder = false
			if err != nil {
				a.errorText = err.Error()
				return
			}
			a.prependTimelineLocked(page)
		})
	}()
}

func (a *App) loadAnalytics() {
	a.queryAnalytics(true)
}

func (a *App) queryAnalytics(force bool) {
	request, start := a.beginAnalyticsLoad(force)
	if !start {
		return
	}
	go func() {
		dash, err := a.backend.GetAnalytics(request.project, request.days)
		a.window.Update(func() {
			a.finishAnalyticsLoad(request, dash, err)
		})
	}()
}

func (a *App) loadSettings() {
	a.mu.Lock()
	if a.closed || a.indexBusy {
		a.mu.Unlock()
		return
	}
	a.loading = true
	a.errorText = ""
	a.settingsTicket++
	ticket := a.settingsTicket
	a.mu.Unlock()
	go func() {
		rules, rulesErr := a.backend.ListGuardrailRules()
		status, statusErr := a.backend.GetStoreStatus()
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if a.closed || a.indexBusy || ticket != a.settingsTicket {
				return
			}
			a.loading = false
			if rulesErr != nil {
				a.errorText = rulesErr.Error()
				return
			}
			if statusErr != nil {
				a.errorText = statusErr.Error()
				return
			}
			a.rules, a.status = rules, &status
		})
	}()
}

func (a *App) setTheme(theme string) {
	if theme != "system" && theme != "light" && theme != "dark" {
		return
	}
	a.mu.Lock()
	a.theme = theme
	a.mu.Unlock()
	mygo.Theme.SetSource(mygo.ThemeSource(theme))
	if err := saveThemePreference(theme); err != nil {
		a.mu.Lock()
		a.errorText = err.Error()
		a.mu.Unlock()
	}
}

func (a *App) saveRule(rule guardrails.Rule) {
	a.mu.Lock()
	if a.ruleBusy {
		a.mu.Unlock()
		return
	}
	a.ruleBusy = true
	a.ruleError = ""
	a.mu.Unlock()
	go func() {
		rules, err := a.backend.SaveGuardrailRule(rule)
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.ruleBusy = false
			if err != nil {
				a.errorText = err.Error()
				a.ruleError = err.Error()
				return
			}
			a.rules = rules
			a.errorText = ""
			a.ruleError = "规则已保存到本机；历史统计会随索引更新。"
		})
	}()
}

func (a *App) deleteRule(id string) {
	go func() {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: a.window, Type: mygo.MessageQuestion, Title: i18n.T("delete_custom_rule"),
			Message: i18n.T("delete_this_review_rule"), Buttons: []string{i18n.T("cancel"), i18n.T("delete_3")},
			CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || result.Button != 1 {
			return
		}
		rules, err := a.backend.DeleteGuardrailRule(id)
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if err != nil {
				a.errorText = err.Error()
				return
			}
			a.rules = rules
			a.errorText = ""
		})
	}()
}

func (a *App) resetRules() {
	go func() {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: a.window, Type: mygo.MessageQuestion, Title: i18n.T("restore_default_rules"),
			Message: i18n.T("restore_built_in_rules_and_remove"), Buttons: []string{i18n.T("cancel"), i18n.T("restore_defaults")},
			CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || result.Button != 1 {
			return
		}
		rules, err := a.backend.ResetGuardrailRules()
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			if err != nil {
				a.errorText = err.Error()
				return
			}
			a.rules = rules
			a.errorText = ""
		})
	}()
}

func (a *App) rebuildIndex() {
	ticket, start := a.beginIndexMaintenance()
	if !start {
		return
	}
	go func() {
		status, err := a.backend.RebuildIndex()
		a.window.Update(func() {
			if a.finishIndexMaintenance(ticket, status, err) {
				a.refreshSessions(true)
				a.refreshVisibleAnalytics()
			}
		})
	}()
}

func (a *App) clearIndex() {
	go func() {
		result, err := mygo.Dialog.Message(mygo.MessageOptions{
			Parent: a.window, Type: mygo.MessageWarning, Title: i18n.T("clear_local_index"),
			Message: i18n.T("clear_derived_index_source_session_logs"),
			Buttons: []string{i18n.T("cancel"), i18n.T("clear_index")}, CancelButton: 0, DestructiveButtons: []int{1},
		})
		if err != nil || result.Button != 1 {
			return
		}
		ticket, start := a.beginIndexMaintenance()
		if !start {
			return
		}
		status, err := a.backend.ClearIndex()
		a.window.Update(func() {
			if a.finishIndexMaintenance(ticket, status, err) {
				a.refreshVisibleAnalytics()
			}
		})
	}()
}

func (a *App) checkForUpdate() {
	a.mu.Lock()
	if a.updateBusy {
		a.mu.Unlock()
		return
	}
	a.updateBusy = true
	a.updateError = ""
	a.updateMessage = "正在检查更新…"
	a.mu.Unlock()
	go func() {
		update, err := mygo.Updater.Check(context.Background())
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.updateBusy = false
			if err != nil {
				a.updateError = err.Error()
				a.updateMessage = ""
				return
			}
			a.update = update
			if update == nil {
				a.updateMessage = "当前已是最新版本"
			} else {
				a.updateMessage = "发现新版本 " + update.Version
			}
		})
	}()
}

func (a *App) installUpdate() {
	a.mu.Lock()
	if a.update == nil || a.updateBusy {
		a.mu.Unlock()
		return
	}
	update := a.update
	a.updateBusy = true
	a.updateError = ""
	a.updateMessage = "正在下载并验证更新…"
	a.mu.Unlock()
	go func() {
		err := update.Install(context.Background(), nil)
		a.window.Update(func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.updateBusy = false
			if err != nil {
				a.updateError = err.Error()
				a.updateMessage = ""
				return
			}
			a.updateMessage = "更新已准备就绪，正在重启…"
			go mygo.App.Relaunch()
		})
	}()
}

func (a *App) setView(next int) {
	a.mu.Lock()
	changed := a.view != next
	a.view = next
	a.mu.Unlock()
	if !changed {
		return
	}
	switch next {
	case viewAnalytics:
		a.queryAnalytics(false)
	case viewSettings:
		a.loadSettings()
	}
}

func (a *App) viewContent(c *ui.Context) {
	a.applyWorkbenchTheme(c)
	a.mu.RLock()
	view, commandOpen := a.view, a.commandOpen
	blockingOverlay := a.report.Open || (a.ruleEditor != nil && a.ruleEditor.Open) || a.selectedHotspot != nil
	a.mu.RUnlock()
	if !blockingOverlay && !commandOpen && c.Shortcut(ui.Cmd, ui.KeyK) {
		a.mu.Lock()
		a.commandOpen = true
		a.commandQuery = ""
		commandOpen = a.commandOpen
		a.mu.Unlock()
	}
	if !blockingOverlay && !commandOpen && view == viewMonitor {
		if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) {
			a.toggleFocusMode()
		} else if c.Shortcut(ui.Cmd, ui.KeyF) {
			a.mu.Lock()
			a.focusTimelineSearch = a.session != nil
			a.mu.Unlock()
		}
	}
	if !blockingOverlay && !commandOpen {
		switch {
		case c.Shortcut(ui.Cmd, ui.Key1):
			a.setView(viewMonitor)
		case c.Shortcut(ui.Cmd, ui.Key2):
			a.setView(viewAnalytics)
		case c.Shortcut(ui.Cmd, ui.Key3):
			a.setView(viewSettings)
		}
	}
	if !blockingOverlay && !commandOpen && !c.FocusTakesText() {
		switch {
		case view == viewMonitor && c.Shortcut(ui.Cmd, ui.KeyB):
			a.toggleSessionsPane()
		case view == viewMonitor && c.Shortcut(ui.Cmd, ui.KeyI):
			a.toggleInspectorPane()
		case view == viewMonitor && c.Shortcut(ui.Cmd, ui.KeyUp):
			a.jumpSelectionEdge(false)
		case view == viewMonitor && c.Shortcut(ui.Cmd, ui.KeyDown):
			a.jumpSelectionEdge(true)
		case !commandOpen && view == viewMonitor && (c.Shortcut(0, ui.KeyJ) || c.Shortcut(0, ui.KeyDown)):
			a.stepSelection(1)
		case !commandOpen && view == viewMonitor && (c.Shortcut(0, ui.KeyK) || c.Shortcut(0, ui.KeyUp)):
			a.stepSelection(-1)
		}
	}
	t := c.Theme()
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		a.header(c)
		ui.Divider(c)
		a.mu.RLock()
		reportOpen := a.report.Open
		a.mu.RUnlock()
		switch view {
		case viewAnalytics:
			a.renderAnalytics(c)
		case viewSettings:
			a.renderSettings(c)
		default:
			a.renderMonitor(c)
		}
		if reportOpen {
			a.reportPreview(c)
		}
		a.commandPalette(c)
	})
}

func (a *App) header(c *ui.Context) {
	t := c.Theme()
	a.mu.RLock()
	activeView, showSessions, showInspector, focused := a.view, a.showSessions, a.showInspector, a.focusMode
	a.mu.RUnlock()
	bar := c.TitleBar()
	// Leave breathing room around the controls, while respecting a taller
	// native title bar and keeping its window buttons unobstructed.
	height := max(float32(workbenchTitleBarHeight), bar.Height, bar.Bottom)
	ui.Row(c.Key("workbench-titlebar")).Height(height).Padding(0, max(float32(10), bar.Right+8), 0, max(float32(10), bar.Left+8)).Gap(8).AlignItems(ui.Center).Background(t.Background).DragWindow().Children(func() {
		ui.Row(c).Width(188).Gap(9).AlignItems(ui.Center).Children(func() {
			if activeView == viewMonitor {
				toolbarIconButton(c, "toggle-sessions", "left", map[bool]string{true: i18n.T("hide_sessions_b"), false: i18n.T("show_sessions_b")}[showSessions], showSessions, a.toggleSessionsPane)
			}
		})
		ui.Spacer(c)
		ui.Row(c).Role(ui.RoleTabList).Label(i18n.T("main_navigation")).Gap(2).Padding(3).Background(designPalette(c).Sidebar).Radius(10).Children(func() {
			for index, label := range []string{i18n.T("monitor"), i18n.T("stats"), i18n.T("settings")} {
				color := t.TextMuted
				button := ui.Button(c.Key(fmt.Sprintf("view-%d", index)), "").Role(ui.RoleTab).AccessSelected(index == activeView).Label(map[int]string{0: i18n.T("monitor"), 1: i18n.T("stats_audit"), 2: i18n.T("settings")}[index]).Height(29).Padding(4, 13).Radius(8).Background(ui.Transparent).Border(0, ui.Transparent).OnClick(func() { a.setView(index) })
				if index == activeView {
					button.Background(t.Selection)
					color = t.Text
				} else if button.Hovered() {
					button.Background(t.SurfaceHover)
					color = t.Text
				}
				designFeedback(c, button).Children(func() { ui.Text(c, label).FontSize(12).TextColor(color) })
			}
		})
		ui.Spacer(c)
		ui.Row(c).Width(188).Justify(ui.End).Gap(5).Children(func() {
			toolbarIconButton(c, "open-command-palette", "search", i18n.T("search_sessions_and_commands_k"), false, func() { a.mu.Lock(); a.commandOpen, a.commandQuery = true, ""; a.mu.Unlock() })
			if activeView == viewMonitor {
				toolbarIconButton(c, "focus-reading", "overview", map[bool]string{true: i18n.T("exit_focus_f"), false: i18n.T("focus_reading_f")}[focused], focused, a.toggleFocusMode)
				toolbarIconButton(c, "toggle-inspector", "right", map[bool]string{true: i18n.T("hide_inspector_i"), false: i18n.T("show_inspector_i")}[showInspector], showInspector, a.toggleInspectorPane)
			}
		})
	})
}

func metric(c *ui.Context, name, value string) {
	t := c.Theme()
	ui.Row(c).Gap(8).Children(func() {
		ui.Text(c, name).TextColor(t.TextMuted).Width(90)
		ui.Text(c, value).SingleLine()
	})
}

func metricCard(c *ui.Context, name, value string, color ui.Color) {
	t := c.Theme()
	designPanel(c, ui.Column(c).Grow(1).MinWidth(140).Padding(18).Gap(9)).Children(func() {
		ui.Text(c, name).TextColor(t.TextMuted).FontSize(11)
		ui.Text(c, value).FontSize(26).Bold().TextColor(color).ContentTransition(ui.ContentTransition{Numeric: true})
	})
}

func matchesSession(session bindings.SessionSummary, query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return true
	}
	for _, value := range []string{session.ID, session.Objective, session.CWD, session.Path, session.Activity} {
		if strings.Contains(strings.ToLower(value), q) {
			return true
		}
	}
	return false
}

func matchesSessionFilter(session bindings.SessionSummary, filter string, now time.Time) bool {
	switch filter {
	case "recent":
		updated, err := time.Parse(time.RFC3339, session.UpdatedAt)
		return err == nil && updated.After(now.Add(-7*24*time.Hour))
	case "risk":
		return session.RiskLevel == "p0" || session.RiskLevel == "p1"
	default:
		return true
	}
}

func matchesTimelineEvent(event bindings.Event, filter, query string) bool {
	if query != "" {
		needle := strings.ToLower(strings.TrimSpace(query))
		var toolName, input, output string
		if event.Tool != nil {
			toolName, input, output = event.Tool.Name, event.Tool.Input, event.Tool.Output
		}
		joined := strings.ToLower(strings.Join([]string{event.ID, event.Type, event.Text, toolName, input, output}, "\n"))
		if needle != "" && !strings.Contains(joined, needle) {
			return false
		}
	}
	switch filter {
	case "tools":
		return event.Tool != nil
	case "failed":
		return event.Record == "error" || (event.Type == "lifecycle" && event.Text == "task_failed") || event.Tool != nil && (strings.Contains(strings.ToLower(event.Tool.State), "fail") || (event.Tool.Outcome != nil && strings.Contains(strings.ToLower(event.Tool.Outcome.State), "fail")))
	case "messages":
		kind := strings.ToLower(event.Type)
		return strings.Contains(kind, "message") || strings.Contains(kind, "user") || strings.Contains(kind, "assistant")
	default:
		return true
	}
}

func mergeTimeline(older, newer []bindings.Event, limit int) []bindings.Event {
	byID := make(map[string]bindings.Event, len(older)+len(newer))
	for _, event := range append(append([]bindings.Event(nil), older...), newer...) {
		key := event.ID
		if key == "" {
			key = fmt.Sprintf("%d:%d", event.Sequence, event.Line)
		}
		byID[key] = event
	}
	out := make([]bindings.Event, 0, len(byID))
	for _, event := range byID {
		out = append(out, event)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func clip(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len([]rune(value)) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit-1]) + "…"
}

type themePreference struct {
	Theme string `json:"theme"`
}

func themePreferencePath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(config, "AgentLens", "preferences.json"), nil
}

func loadThemePreference() string {
	path, err := themePreferencePath()
	if err != nil {
		return "system"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "system"
	}
	var prefs themePreference
	if json.Unmarshal(data, &prefs) != nil || (prefs.Theme != "system" && prefs.Theme != "light" && prefs.Theme != "dark") {
		return "system"
	}
	return prefs.Theme
}

func saveThemePreference(theme string) error {
	path, err := themePreferencePath()
	if err != nil {
		return err
	}
	data, err := json.Marshal(themePreference{Theme: theme})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Run starts the MyGo native application and returns when its event loop ends.
func Run(appVersion string) error {
	// Follow the system languages. PreferredLanguages is the user's own
	// list, unlike Locale, which is already narrowed to SetLanguages and
	// would hide languages that have no catalog.
	mygo.App.SetLanguages(append([]string{"en"}, i18n.Available()...)...)
	i18n.UsePreferred(mygo.App.PreferredLanguages())
	mygo.App.OnLocaleChanged(func(string) { i18n.UsePreferred(mygo.App.PreferredLanguages()) })
	state := New()
	mygo.App.SetName("AgentLens")
	if appVersion != "" && appVersion != "0.0.0" {
		mygo.App.SetVersion(appVersion)
	}
	lifecycle := &windowLifecycle{}
	mygo.App.OnBeforeQuit(lifecycle.beforeQuit)
	mygo.App.OnQuitCanceled(lifecycle.quitCanceled)
	mygo.App.OnNotificationClick(state.notificationClick)
	mygo.App.OnActivate(lifecycle.activate)
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:                "AgentLens",
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TitleBarHeight:       workbenchTitleBarHeight,
			TrafficLightPosition: &mygo.Point{X: 13, Y: 18},
			Width:                1440,
			Height:               900,
			MinWidth:             980,
			MinHeight:            640,
			StateKey:             "workbench",
			BackgroundColor:      "light-dark(#f7f9fb, #141b23)",
			Content:              ui.View(state.viewContent),
		})
		lifecycle.hide, lifecycle.show = window.Hide, window.Show
		window.OnClose(lifecycle.close)
		state.prepareNotificationPermission()
		state.startAttention()
		state.startNotificationPermission()
		state.start(window)
		if state.pendingNotification != "" {
			state.notificationClick(state.pendingNotification)
		}
		window.Show()
	})
	mygo.App.OnWindowAllClosed(keepRunningWithoutWindows)
	mygo.App.OnQuit(func() {
		_ = state.Close()
	})
	return mygo.App.Run()
}
