package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

type commandItem struct {
	label string
	hint  string
	query string
	group string
	run   func()
}

func (a *App) commandItems(view int, selected string, sessions []bindings.SessionSummary, session *bindings.SessionView) []commandItem {
	items := []commandItem{
		{label: i18n.T("session_monitor"), hint: "⌘1", query: i18n.T("monitor_sessions"), group: i18n.T("quick_actions"), run: func() { a.setView(viewMonitor) }},
		{label: i18n.T("stats_audit"), hint: "⌘2", query: i18n.T("stats_report"), group: i18n.T("quick_actions"), run: func() { a.setView(viewAnalytics) }},
		{label: i18n.T("settings"), hint: "⌘3", query: i18n.T("rules_index_theme_updates"), group: i18n.T("quick_actions"), run: func() { a.setView(viewSettings) }},
		{label: i18n.T("refresh_session"), query: i18n.T("local_scan_refresh"), group: i18n.T("quick_actions"), run: a.loadSessions},
		{label: i18n.T("toggle_session_list"), hint: "⌘B", query: i18n.T("show_hide_left_pane"), group: i18n.T("quick_actions"), run: a.toggleSessionsPane},
		{label: i18n.T("toggle_inspector"), hint: "⌘I", query: i18n.T("show_hide_inspector_right_pane"), group: i18n.T("quick_actions"), run: a.toggleInspectorPane},
		{label: i18n.T("focus_mode"), hint: "⌘⇧F", query: i18n.T("focus_side_panes"), group: i18n.T("quick_actions"), run: a.toggleFocusMode},
		{label: i18n.T("switch_to_light_appearance"), query: i18n.T("light_appearance"), group: i18n.T("appearance_app"), run: func() { a.setTheme("light") }},
		{label: i18n.T("switch_to_dark_appearance"), query: i18n.T("dark_appearance"), group: i18n.T("appearance_app"), run: func() { a.setTheme("dark") }},
		{label: i18n.T("follow_system_appearance"), query: i18n.T("system_appearance"), group: i18n.T("appearance_app"), run: func() { a.setTheme("system") }},
		{label: i18n.T("check_for_app_updates"), query: i18n.T("update_2"), group: i18n.T("appearance_app"), run: a.checkForUpdate},
	}
	if selected != "" {
		items = append(items, commandItem{label: i18n.T("session_report"), query: i18n.T("preview_review_export_report"), group: i18n.T("review_report"), run: a.openSessionReport})
	}
	if view == viewAnalytics {
		items = append(items, commandItem{label: i18n.T("project_report"), query: i18n.T("preview_review_export_project_report"), group: i18n.T("review_report"), run: a.openProjectReport})
	}
	if session != nil {
		items = append(items, commandItem{label: i18n.T("search_events"), hint: "⌘F", query: i18n.T("search_timeline_events"), group: i18n.T("quick_actions"), run: func() {
			a.setView(viewMonitor)
			a.mu.Lock()
			a.focusTimelineSearch = a.session != nil
			a.mu.Unlock()
		}})
		for index, turn := range session.Turns {
			if turn.FirstEventID == "" {
				continue
			}
			items = append(items, commandItem{label: fmt.Sprintf(i18n.T("turn_d_s"), index+1, turn.Objective), hint: turn.Model, query: turn.ID + " " + turn.Objective, group: i18n.T("current_session_turns"), run: func() { a.openSessionAt(selected, turn.FirstEventID); a.setView(viewMonitor) }})
		}
		for _, signal := range session.Signals {
			if len(signal.Evidence) == 0 {
				continue
			}
			items = append(items, commandItem{label: i18n.Text(signal.Message), hint: strings.ToUpper(signal.Level), query: signal.Rule + " " + signal.Message, group: i18n.T("risk_signal_locations"), run: func() { a.openSessionAt(selected, signal.Evidence[0]); a.setView(viewMonitor) }})
		}
	}
	for _, summary := range sessions {
		items = append(items, commandItem{label: shortSessionTitle(summary), hint: projectLabel(summary.CWD), query: summary.ID + " " + summary.CWD + " " + summary.Objective, group: i18n.T("switch_local_session"), run: func() { a.openSession(summary.Path); a.setView(viewMonitor) }})
	}
	return items
}

func commandMatches(items []commandItem, query string) []commandItem {
	matches := make([]commandItem, 0, len(items))
	needle := strings.ToLower(strings.TrimSpace(query))
	for _, item := range items {
		if needle == "" || strings.Contains(strings.ToLower(item.label+" "+item.hint+" "+item.query+" "+item.group), needle) {
			matches = append(matches, item)
		}
	}
	return matches
}

func (a *App) runCommand(item commandItem) {
	a.mu.Lock()
	a.commandOpen, a.commandQuery = false, ""
	a.mu.Unlock()
	item.run()
}

func (a *App) commandPalette(c *ui.Context) {
	a.mu.RLock()
	open, query := a.commandOpen, a.commandQuery
	view, selected := a.view, a.selected
	sessions := append([]bindings.SessionSummary(nil), a.sessions...)
	session := a.session
	a.mu.RUnlock()
	if !open {
		return
	}
	t := c.Theme()
	p := designPalette(c)
	matches := commandMatches(a.commandItems(view, selected, sessions, session), query)
	modal := auditDialog(c, "command-palette-modal", &open, 620, 540, func() {
		root := ui.Column(c.Key("command-palette-content")).Grow(1).FillWidth().Gap(14).MinHeight(0)
		if root.OverlayShortcut(ui.Cmd, ui.KeyK) {
			open = false
			return
		}
		cursor := ui.Local(root, "command-cursor", func() int { return 0 })
		revealCursor := false
		if len(matches) > 0 {
			*cursor = min(*cursor, len(matches)-1)
		}
		if root.OverlayShortcut(0, ui.KeyDown) && len(matches) > 0 {
			*cursor = (*cursor + 1) % len(matches)
			revealCursor = true
		}
		if root.OverlayShortcut(0, ui.KeyUp) && len(matches) > 0 {
			*cursor = (*cursor + len(matches) - 1) % len(matches)
			revealCursor = true
		}
		root.Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("command_palette")).Grow(1).Bold().FontSize(20)
				auditTextButton(c, "close-command-palette", i18n.T("close")).Label(i18n.T("esc_to_close")).TextColor(t.TextMuted).OnClick(func() { a.mu.Lock(); a.commandOpen, a.commandQuery = false, ""; a.mu.Unlock() })
			})
			search := query
			field := ui.TextInput(c.Key("command-query"), &search).Label(i18n.T("search_commands")).Placeholder(i18n.T("search_actions_sessions_turns_or_notices")).FillWidth().AutoFocus()
			if field.Changed() {
				a.mu.Lock()
				a.commandQuery = search
				a.mu.Unlock()
				*cursor = 0
				revealCursor = true
			}
			if field.Submitted() && len(matches) > 0 {
				a.runCommand(matches[*cursor])
			}
			ui.Divider(c)
			ui.Scroll(c.Key("command-results")).Role(ui.RoleListBox).Label(i18n.T("command_result")).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(3).FillWidth().Children(func() {
					if len(matches) == 0 {
						ui.Column(c).Padding(28, 12).Gap(7).AlignItems(ui.Center).Children(func() {
							ui.Text(c, i18n.T("no_matching_commands")).FontSize(12).TextColor(t.TextMuted)
						})
						return
					}
					group := ""
					for index, item := range matches {
						if group != item.group {
							group = item.group
							ui.Text(c, group).FontSize(11).TextColor(p.Muted).Padding(12, 8, 6)
						}
						button := auditTextButton(c, "command-item-"+item.label, "").Role(ui.RoleOption).AccessSelected(index == *cursor).Label(item.label).FillWidth().Padding(8, 10).Radius(10).OnClick(func() { a.runCommand(item) })
						if index == *cursor {
							button = button.Background(p.Tint)
							if revealCursor {
								button.ScrollIntoView()
							}
						}
						button.Children(func() {
							ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
								color := p.Muted
								if index == *cursor {
									color = p.Accent
								}
								ui.Box(c).Size(28, 28).Center().Children(func() { designGlyph(c, commandGlyph(item), 18, color) })
								ui.Text(c, item.label).Grow(1).MinWidth(0).SingleLine().FontSize(13)
								if item.hint != "" {
									ui.Text(c, item.hint).MaxWidth(140).SingleLine().FontSize(11).TextColor(p.Muted).Padding(3, 6).Background(p.Canvas).Radius(5)
								}
							})
						})
						if button.Hovered() {
							*cursor = index
						}
					}
				})
			})
			ui.Text(c, i18n.T("select_run_esc_close")).FontSize(12).TextColor(t.TextMuted)
		})
	})
	if modal.Dismissed() || !open {
		a.mu.Lock()
		a.commandOpen, a.commandQuery = false, ""
		a.mu.Unlock()
	}
}

// Each local operation has a category face; shortcuts remain text rather than
// decorative Unicode symbols. These are identities, never status assertions.
func commandGlyph(item commandItem) string {
	switch item.label {
	case i18n.T("session_monitor"), i18n.T("open_session_monitor"):
		return "monitor"
	case i18n.T("stats_audit"), i18n.T("open_stats_audit"):
		return "chart"
	case i18n.T("settings"), i18n.T("open_settings"):
		return "settings"
	case i18n.T("refresh_session"), i18n.T("refresh_local_sessions"), i18n.T("check_for_app_updates"):
		return "refresh"
	case i18n.T("toggle_session_list"):
		return "left"
	case i18n.T("toggle_inspector"):
		return "right"
	case i18n.T("focus_mode"):
		return "target"
	case i18n.T("switch_to_light_appearance"):
		return "sun"
	case i18n.T("switch_to_dark_appearance"):
		return "moon"
	case i18n.T("follow_system_appearance"):
		return "system"
	}
	switch item.group {
	case i18n.T("review_report"):
		return "file"
	case i18n.T("current_session_turns"):
		return "layers"
	case i18n.T("risk_signal_locations"):
		return "findings"
	case i18n.T("switch_local_session"):
		return "monitor"
	}
	return "search"
}
