package nativeui

import (
	"encoding/json"
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

type monitorTimelineState struct {
	path             string
	collapsed        map[string]bool
	selectedID       string
	revealID         string
	forcedID         string
	filterScope      [3]string
	navigationTicket uint64
}

// A reveal belongs to a selection change, never a render or a log append.
// Keep it pending until the row arrives (GetTimelineAround may still be loading).
func (s *monitorTimelineState) prepare(path, selectedID, filter, query, focusedPath string, events []bindings.Event) {
	if s.path != path {
		*s = monitorTimelineState{path: path, collapsed: map[string]bool{}}
	}
	if s.collapsed == nil {
		s.collapsed = map[string]bool{}
	}
	scope := [3]string{filter, query, focusedPath}
	if scope != s.filterScope {
		s.filterScope, s.forcedID = scope, ""
	}
	if selectedID != s.selectedID {
		s.selectedID, s.revealID, s.forcedID = selectedID, selectedID, selectedID
	}
	if s.revealID != "" {
		for _, event := range events {
			if event.ID == s.revealID {
				s.collapsed[monitorTurnKey(event)] = false
				break
			}
		}
	}
}

func monitorTurnKey(event bindings.Event) string {
	if event.TurnID == "" {
		return "initial"
	}
	return event.TurnID
}

type monitorTurnGroup struct {
	key    string
	turn   *bindings.Turn
	number int
	events []bindings.Event
}

func (a *App) renderTimeline(c *ui.Context) {
	t := c.Theme()
	p := designPalette(c)
	a.mu.RLock()
	session := a.session
	events := append([]bindings.Event(nil), a.events...)
	selectedID, loading := a.selectedID, a.loadingSession
	query, filter, focusedPath := a.timelineQuery, a.timelineFilter, a.focusedPath
	hasOlder, loadingOlder := a.hasOlder, a.loadingOlder
	message, errText := a.message, a.errorText
	clusterExplore, focusSearch := a.clusterExplore, a.focusTimelineSearch
	resume := a.timelineResumeRequested
	pointerID := a.timelinePointerID
	navigationTicket := a.selectionTicket
	expandedClusters := make(map[string]bool, len(a.expandedClusters))
	for key, value := range a.expandedClusters {
		expandedClusters[key] = value
	}
	a.mu.RUnlock()
	selectedTurnID := ""
	if selectedID != "" {
		for _, event := range events {
			if event.ID == selectedID {
				selectedTurnID = event.TurnID
				break
			}
		}
	}
	queryValue := query
	pane := ui.Column(c.Key("monitor-timeline-pane")).Label(i18n.T("会话时间线")).Fill().MinWidth(0).Clip().Background(p.Canvas)
	state := ui.Local(pane, "monitor-timeline-state", func() monitorTimelineState { return monitorTimelineState{collapsed: map[string]bool{}} })
	if session != nil {
		state.prepare(session.Summary.Path, selectedID, filter, query, focusedPath, events)
		if navigationTicket != state.navigationTicket && !loading && selectedID != "" && pointerID != selectedID {
			state.revealID, state.forcedID = selectedID, selectedID
			for _, event := range events {
				if event.ID == selectedID {
					state.collapsed[monitorTurnKey(event)] = false
					break
				}
			}
		}
		state.navigationTicket = navigationTicket
		if pointerID != "" && pointerID == selectedID {
			// A row clicked in view is already at the intended reading place.
			// Re-revealing it can race focus/layout when the inspector opens.
			state.revealID = ""
		}
		if resume {
			state.revealID, state.forcedID = "", ""
			if len(events) > 0 {
				state.collapsed[monitorTurnKey(events[len(events)-1])] = false
			}
			a.mu.Lock()
			a.timelineResumeRequested = false
			a.mu.Unlock()
		} else if state.revealID != "" {
			a.pauseTimelineFollow()
		}
	}
	pane.Children(func() {
		if session == nil {
			if loading {
				monitorFocusEmpty(c, i18n.T("正在打开会话"), i18n.T("正在读取时间线…"), 240)
			} else {
				monitorFocusEmpty(c, i18n.T("打开一个会话"), "", 240)
			}
			if errText != "" {
				ui.Text(c, errText).Wrap().TextColor(t.Danger).FontSize(11)
			}
			return
		}
		groups := monitorGroupTurns(events, session.Turns)
		narrowed := filter != "all" || strings.TrimSpace(query) != "" || focusedPath != ""
		matched := len(monitorFilteredEvents(events, session, filter, query, focusedPath))
		ui.Column(c).FillWidth().Padding(10, 12, 6).Gap(2).Children(func() {
			ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
				monitorIcon(c, monitorFolder, p.Accent)
				ui.Text(c, projectLabel(session.Summary.CWD)).Grow(1).MinWidth(0).SingleLine().Bold().FontSize(15)
				monitorStatus(c, session.Summary.Activity)
				ui.Text(c, activityLabel(session.Summary.Activity)).SingleLine().FontSize(11).TextColor(p.Muted)
				monitorQuietButton(c.Key("export-session-audit"), i18n.T("审查报告")).Tooltip(i18n.T("预览、脱敏并导出本会话审查报告")).OnClick(func() { a.openSessionReport() })
			})

		})
		ui.Column(c).FillWidth().Padding(2, 12, 6).Gap(5).Children(func() {
			ui.Row(c).FillWidth().Gap(2).Padding(2).Background(p.Sidebar).Radius(9).Children(func() {
				for _, item := range []struct{ id, label string }{{"all", i18n.T("全部")}, {"dialogue", i18n.T("对话")}, {"command", i18n.T("命令")}, {"file", i18n.T("文件")}, {"issue", i18n.T("异常")}} {
					count := 0
					for _, event := range events {
						if matchesEvent(event, item.id, "", focusedPath, session.Signals) {
							count++
						}
					}
					monitorSegment(c.Key("timeline-filter-"+item.id), fmt.Sprintf("%s %d", item.label, count), filter == item.id).Tooltip("计数范围：已载入事件").OnClick(func() { a.mu.Lock(); a.timelineFilter = item.id; a.timelinePaused = true; a.mu.Unlock() })
				}
			})
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				search := ui.SearchField(c.Key("timeline-search"), &queryValue).Label(i18n.T("搜索事件")).Placeholder(i18n.T("搜索事件")).Tooltip(i18n.T("搜索范围：已载入事件；可读取更早记录扩大范围。⌘F")).Grow(1).MinWidth(0).Height(28).FontSize(12)
				if focusSearch {
					search.Focus()
					a.mu.Lock()
					a.focusTimelineSearch = false
					a.mu.Unlock()
				}
				if search.Changed() {
					a.mu.Lock()
					a.timelineQuery = queryValue
					a.timelinePaused = true
					a.mu.Unlock()
				}
				// SearchField's inner input handles the first Escape natively.
				// Only an already-empty search releases focus, without scrolling.
				if query == "" && search.Focused() && search.Shortcut(0, ui.KeyEscape) {
					pane.Focus(ui.FocusOptions{PreventScroll: true})
				}
				button := monitorIconButton(c.Key("cluster-explore"), i18n.T("聚合探索"), monitorLayers).OnClick(func() { a.mu.Lock(); a.clusterExplore = !a.clusterExplore; a.mu.Unlock() })
				if clusterExplore {
					button.Background(p.Tint).TextColor(p.Accent)
				}
				monitorIconButton(c.Key("expand-all-turns"), i18n.T("展开全部任务"), monitorChevronDown).OnClick(func() {
					a.pauseTimelineFollow()
					for _, group := range groups {
						state.collapsed[group.key] = false
					}
				})
				monitorIconButton(c.Key("collapse-all-turns"), i18n.T("收起全部任务"), monitorChevronRight).Tooltip(i18n.T("收起全部任务；筛选中的匹配事件仍保持可见")).OnClick(func() {
					a.pauseTimelineFollow()
					for _, group := range groups {
						state.collapsed[group.key] = true
					}
				})
				if hasOlder {
					monitorQuietButton(c.Key("load-older"), map[bool]string{true: i18n.T("读取中…"), false: i18n.T("更早记录")}[loadingOlder]).Disabled(loadingOlder).OnClick(a.loadOlder)
				}
			})
			if focusedPath != "" {
				focus := ui.Row(c.Key("timeline-path-focus")).FillWidth().Padding(3, 6).Gap(6).Background(p.Tint).Radius(8).AlignItems(ui.Center)
				designEntrance(c, focus, "timeline-path-focus").Children(func() {
					monitorIcon(c, monitorTarget, p.Accent)
					ui.Text(c, focusedPath).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11).Tooltip(i18n.T("路径聚焦：") + focusedPath)
					monitorQuietButton(c.Key("clear-path-focus"), i18n.T("清除")).OnClick(func() { a.mu.Lock(); a.focusedPath = ""; a.mu.Unlock() })
				})
			}
			if narrowed {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Textf(c, i18n.T("匹配 %d / %d"), matched, len(events)).Grow(1).MinWidth(0).SingleLine().FontSize(11).TextColor(p.Muted).Tooltip(i18n.T("计数范围：已载入事件；显式定位的事件可能不匹配当前筛选"))
					monitorQuietButton(c.Key("clear-timeline-filters"), i18n.T("清除所有筛选")).Padding(2, 5).TextColor(p.Accent).OnClick(func() { a.mu.Lock(); a.timelineQuery, a.timelineFilter, a.focusedPath = "", "all", ""; a.mu.Unlock() })
				})
			}
		})
		ui.Divider(c)
		reading := ui.Scroll(c.Key("monitor-timeline-scroll")).Role(ui.RoleListBox).Label(i18n.T("时间线阅读区")).Fill().MinWidth(0)
		if reading.FocusWithin() && c.KeyDown(ui.KeyTab) {
			// Keyboard traversal must reveal its target before following new
			// content. Returning to latest moves focus to the toolbar button.
			a.pauseTimelineFollow()
		}
		reading.TrackScroll(a.prepareTimelineScroll()).Padding(6, 12, 14).Children(func() {
			if len(session.Turns) > 1 {
				ui.ScrollHorizontal(c).FillWidth().Height(27).Children(func() {
					for index, turn := range session.Turns {
						active := selectedTurnID != "" && selectedTurnID == turn.ID
						accessLabel := fmt.Sprintf(i18n.T("定位任务 T%d"), index+1)
						if strings.TrimSpace(turn.Objective) != "" {
							accessLabel += "：" + turn.Objective
						}
						current := ui.CurrentNone
						if active {
							current = ui.CurrentLocation
						}
						button := monitorQuietButton(c.Key("jump-turn-"+turn.ID), fmt.Sprintf("T%d", index+1)).Current(current).Label(accessLabel).Padding(3, 7).Background(colorWhen(active, p.Tint, ui.Transparent)).Radius(7).TextColor(colorWhen(active, p.Accent, p.Muted)).OnClick(func() { state.collapsed[turn.ID] = false; a.jumpToTurn(turn.ID) })
						monitorTurnTooltip(c.Key("jump-turn-tip-"+turn.ID), button, turn.Objective)
					}
				})
			}
			visible := 0
			for _, group := range groups {
				var shown []bindings.Event
				for _, event := range group.events {
					if matchesEvent(event, filter, query, focusedPath, session.Signals) || event.ID == state.forcedID {
						shown = append(shown, event)
					}
				}
				if len(shown) == 0 {
					continue
				}
				visible += len(shown)
				ui.Column(c.Key("turn-section-"+group.key)).FillWidth().MinWidth(0).Gap(1).Padding(0, 0, 6).Children(func() {
					collapsed := state.collapsed[group.key] && !narrowed
					a.monitorTurnHeader(c, group, sessionObjective(session), len(shown), collapsed, narrowed, func() { a.pauseTimelineFollow(); state.collapsed[group.key] = !state.collapsed[group.key] })
					if collapsed {
						return
					}
					canCluster := clusterExplore && !narrowed
					for index := 0; index < len(shown); {
						event := shown[index]
						if canCluster && monitorClusterSafe(event, selectedID, session) {
							end := index + 1
							for end < len(shown) && monitorClusterSafe(shown[end], selectedID, session) {
								end++
							}
							if end-index > 1 {
								run := shown[index:end]
								key := "explore-" + run[0].ID + "-" + run[len(run)-1].ID
								a.exploreCluster(c, key, run, expandedClusters[key], end < len(shown))
								index = end
								continue
							}
						}
						row := a.timelineEventRow(c, event, selectedID == event.ID, index+1 < len(shown))
						if state.revealID == event.ID {
							row.ScrollIntoView()
							state.revealID = ""
						}
						index++
					}
				})
			}
			if visible == 0 {
				label := i18n.T("暂无事件")
				if len(events) > 0 {
					label = i18n.T("没有匹配事件")
				}
				monitorFocusEmpty(c, label, "", 160)
			}
			// Following is decided from the actual user scroll before layout.
			// Reveal the end only in that mode, so tooltip anchors keep finite
			// coordinates and manual reading never inherits an end request.
			a.mu.RLock()
			following := !a.timelinePaused
			a.mu.RUnlock()
			if following {
				ui.Box(c.Key("timeline-tail-anchor")).Height(14).Margin(0, 0, -14).ScrollIntoView(ui.ScrollIntoViewOptions{Block: ui.ScrollEnd})
			}
		})
		a.renderTimelineFollow(c)
		if errText != "" || (message != "" && message != "已收到实时更新") {
			ui.Text(c, colorText(errText, message)).FillWidth().SingleLine().Padding(4, 12).FontSize(11).TextColor(colorWhen(errText != "", t.Danger, p.Muted))
		}
	})
}

func colorText(primary, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}

func monitorGroupTurns(events []bindings.Event, turns []bindings.Turn) []monitorTurnGroup {
	var groups []monitorTurnGroup
	indices := make(map[string]int)
	turnByID := make(map[string]int, len(turns))
	for index := range turns {
		turnByID[turns[index].ID] = index
	}
	for _, event := range events {
		key := monitorTurnKey(event)
		groupIndex, exists := indices[key]
		if !exists {
			groupIndex = len(groups)
			indices[key] = groupIndex
			group := monitorTurnGroup{key: key}
			if index, ok := turnByID[event.TurnID]; ok {
				group.turn = &turns[index]
				group.number = index + 1
			}
			groups = append(groups, group)
		}
		groups[groupIndex].events = append(groups[groupIndex].events, event)
	}
	return groups
}

func (a *App) monitorTurnHeader(c *ui.Context, group monitorTurnGroup, objective string, visible int, collapsed, narrowed bool, toggle func()) {
	t := c.Theme()
	p := designPalette(c)
	label := i18n.T("初始化记录")
	if group.number > 0 {
		label = fmt.Sprintf(i18n.T("任务 %d"), group.number)
	} else if group.key != "initial" {
		label = i18n.T("任务记录")
	}
	tip := label
	if group.turn != nil {
		turn := group.turn
		tip = fmt.Sprintf(i18n.T("%s · %d 工具 · %d 路径"), turn.Objective, turn.Tools, turn.Paths)
		if turn.Model != "" {
			tip += " · " + turn.Model
		}
	}
	a.mu.RLock()
	riskLevel := ""
	failures := 0
	for _, event := range group.events {
		if event.Type == "parse_warning" || (event.Tool != nil && monitorToolState(event.Tool) == "failed") {
			failures++
		}
		level := monitorEventRiskLevel(a.session, event.ID)
		if level != "" && (riskLevel == "" || level < riskLevel) {
			riskLevel = level
		}
	}
	a.mu.RUnlock()
	if group.turn != nil {
		failures = max(failures, group.turn.Failed)
	}
	monitorQuietButton(c.Key("collapse-turn-"+group.key), "").Label(label+i18n.T("，展开或折叠")).Tooltip(tip).FillWidth().Padding(5, 6).Disabled(narrowed).Radius(7).OnClick(toggle).Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
				icon := monitorChevronDown
				if collapsed {
					icon = monitorChevronRight
				}
				monitorContentFade(c, ui.Icon(c.Key("turn-chevron"), icon).Size(12, 12).Shrink(0).TextColor(p.Muted))
				ui.Text(c, label).Bold().FontSize(12)
				if group.turn != nil {
					monitorStatus(c, group.turn.Status)
					ui.Text(c, activityLabel(group.turn.Status)).SingleLine().FontSize(11).TextColor(p.Muted)
				}
				if failures > 0 {
					ui.Textf(c, i18n.T("%d 失败"), failures).FontSize(11).TextColor(t.Danger)
				}
				if riskLevel != "" {
					ui.Text(c, strings.ToUpper(riskLevel)).FontSize(11).TextColor(monitorRiskColor(c, riskLevel))
				}
				ui.Spacer(c)
				ui.Textf(c, i18n.T("%d 条"), visible).FontSize(11).TextColor(p.Muted)
			})
			if group.turn != nil && strings.TrimSpace(group.turn.Objective) != "" && !monitorSameObjective(group.turn.Objective, objective) {
				ui.Text(c, group.turn.Objective).FillWidth().MinWidth(0).SingleLine().Padding(0, 17).FontSize(12).TextColor(p.Text).Tooltip(group.turn.Objective)
			}
		})
	})
}

func monitorSameObjective(left, right string) bool {
	return strings.Join(strings.Fields(left), " ") == strings.Join(strings.Fields(right), " ")
}

func sessionObjective(session *bindings.SessionView) string {
	if session.Digest.Objective != "" {
		return session.Digest.Objective
	}
	return session.Summary.Objective
}

func monitorHighForecast(session *bindings.SessionView) bool {
	for _, item := range session.Risk.Forecasts {
		if item.Level == "high" {
			return true
		}
	}
	return false
}

func (a *App) timelineEventRow(c *ui.Context, event bindings.Event, selected bool, connected ...bool) ui.Element {
	return a.monitorSummaryEventRow(c, event, selected, connected...)
}

func (a *App) monitorMessageBody(c *ui.Context, event bindings.Event, presentation messagePresentation, expanded *bool) {
	p := designPalette(c)
	if event.Tool == nil {
		// An empty reasoning record is not an invitation to invent thoughts.
		if event.Text == "" {
			return
		}
		compact := presentation.Format == "notice"
		monitorMessageText(c.Key("event-body"), event.Text, false, compact, presentation.Format == "warning", *expanded)
		_, long := monitorMessageSummary(event.Text)
		if long {
			monitorMessageToggle(c, expanded, a.pauseTimelineFollow)
		}
		return
	}
	tool := event.Tool
	if presentation.Format == "file" || len(tool.Paths) > 0 {
		ui.Column(c.Key("event-paths")).FillWidth().MinWidth(0).Padding(4, 6).Gap(3).Background(p.Sidebar).Radius(5).Children(func() {
			for _, touch := range tool.Paths {
				label, semantic := monitorPathPresentation(touch.Direction)
				ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Start).Children(func() {
					ui.Text(c, label).Shrink(0).FontSize(11).TextColor(designSemanticColor(c, semantic))
					ui.Text(c, touch.Path).Grow(1).MinWidth(0).Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text).Tooltip(touch.ResolvedPath)
				})
			}
			if len(tool.Paths) == 0 {
				ui.Text(c, i18n.T("未记录路径")).FontSize(11).TextColor(p.Muted)
			}
		})
	}
	input := tool.Input
	if presentation.Format == "command" || monitorIsShellTool(tool.Name) {
		input = monitorCommand(tool.Input) // Keep line breaks and intra-command whitespace.
	}
	long := false
	if input != "" {
		ui.Column(c.Key("event-input")).FillWidth().MinWidth(0).Padding(4, 6).Background(p.Sidebar).Radius(5).Children(func() {
			monitorMessageText(c, input, true, false, false, *expanded)
		})
		_, long = monitorMessageSummary(monitorPresentationCode(input))
	}
	failed := monitorToolState(tool) == "failed"
	if tool.StateEvidence != "" && failed {
		ui.Text(c, tool.StateEvidence).FillWidth().MinWidth(0).Wrap().FontSize(11).TextColor(c.Theme().Danger)
	}
	if tool.Output != "" {
		ui.Column(c.Key("event-output")).FillWidth().MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, i18n.T("输出")).FontSize(10).TextColor(p.Muted)
			// Key original error lines remain visible beside a long preview.
			monitorMessageText(c, tool.Output, true, false, failed, *expanded)
		})
		_, outputLong := monitorMessageSummary(monitorPresentationCode(tool.Output))
		long = long || outputLong
	}
	if event.Text != "" {
		monitorMessageText(c, event.Text, false, false, failed, *expanded)
		_, textLong := monitorMessageSummary(event.Text)
		long = long || textLong
	}
	if long {
		monitorMessageToggle(c, expanded, a.pauseTimelineFollow)
	}
}

func monitorMessageToggle(c *ui.Context, expanded *bool, pause func()) {
	label := i18n.T("展开正文")
	if *expanded {
		label = i18n.T("收起正文")
	}
	monitorQuietButton(c.Key("message-toggle"), label).Padding(2, 4).Tooltip(i18n.T("仅展开已载入正文；完整证据在右侧详情")).OnClick(func() {
		pause()
		*expanded = !*expanded
	})
}

func monitorMessageText(c *ui.Context, text string, code, compact, keepFull, expanded bool) {
	p := designPalette(c)
	if code {
		text = monitorPresentationCode(text)
	}
	var errorLines []string
	if !expanded {
		original := text
		var long bool
		text, long = monitorMessageSummary(text)
		if keepFull && long {
			errorLines = monitorMessageErrorLines(original, text)
		}
	}
	semantics := monitorPatchLineSemantics(text)
	patch := false
	for _, semantic := range semantics {
		patch = patch || semantic != ""
	}
	if code && patch {
		ui.Column(c).FillWidth().MinWidth(0).Gap(0).Children(func() {
			for index, line := range strings.Split(text, "\n") {
				ink := p.Text
				background := ui.Transparent
				if semantic := semantics[index]; semantic != "" {
					ink = designSemanticColor(c, semantic)
					if !c.Preferences().HighContrast {
						background = p.Sidebar.Mix(ink, .045)
					}
				}
				ui.Text(c, line).FillWidth().MinWidth(0).Wrap().Font(workbenchMonoFont).FontSize(11).TextColor(ink).Padding(1, 2).Background(background)
			}
		})
		monitorMessageExcerpts(c, errorLines, code)
		return
	}
	// Native Text preserves natural paragraphs, avoids Markdown link/selection
	// children intercepting the outer row, and never interprets unknown text.
	body := ui.Text(c, text).FillWidth().MinWidth(0).Wrap().FontSize(13).TextColor(p.Text)
	if code {
		body.Font(workbenchMonoFont).FontSize(11)
	} else if compact {
		body.FontSize(11)
	}
	monitorMessageExcerpts(c, errorLines, code)
}

func monitorMessageExcerpts(c *ui.Context, errorLines []string, code bool) {
	p := designPalette(c)
	for _, line := range errorLines {
		lineBody := ui.Text(c, line).FillWidth().MinWidth(0).Wrap().FontSize(12).TextColor(p.Text)
		if code {
			lineBody.Font(workbenchMonoFont).FontSize(11)
		}
	}
}

func monitorEventHeadline(event bindings.Event) string {
	if event.Tool != nil {
		if isCommandEvent(event) {
			command := monitorCommand(event.Tool.Input)
			if command != "" {
				return clip(strings.Join(strings.Fields(command), " "), 180)
			}
		}
		if len(event.Tool.Paths) > 0 {
			return categoryLabel(event.Tool.Category) + " · " + event.Tool.Paths[0].Path
		}
		return eventTitle(event)
	}
	if event.Text != "" {
		return clip(strings.Join(strings.Fields(event.Text), " "), 160)
	}
	return eventTitle(event)
}

// Normalize only presentation. Input and every raw line remain verbatim evidence.
func monitorCommand(value string) string {
	value = strings.TrimSpace(value)
	var envelope map[string]json.RawMessage
	if json.Unmarshal([]byte(value), &envelope) == nil {
		for _, key := range []string{"cmd", "command"} {
			var command string
			if json.Unmarshal(envelope[key], &command) == nil && command != "" {
				value = command
				break
			}
		}
	}
	for _, prefix := range []string{"/bin/zsh -lc ", "/bin/bash -lc ", "bash -lc ", "zsh -lc ", "sh -c "} {
		if strings.HasPrefix(value, prefix) {
			wrapped := strings.TrimSpace(strings.TrimPrefix(value, prefix))
			if len(wrapped) >= 2 && ((wrapped[0] == '\'' && wrapped[len(wrapped)-1] == '\'') || (wrapped[0] == '"' && wrapped[len(wrapped)-1] == '"')) {
				value = wrapped[1 : len(wrapped)-1]
			}
			break
		}
	}
	return value
}

func monitorToolState(tool *bindings.Tool) string {
	if tool == nil {
		return ""
	}
	if tool.State != "" {
		return tool.State
	}
	if tool.Outcome != nil && tool.Outcome.State != "" {
		return tool.Outcome.State
	}
	return tool.State
}
func monitorToolStateLabel(state string) string {
	switch state {
	case "failed":
		return i18n.T("失败")
	case "succeeded":
		return i18n.T("成功")
	case "completed":
		return i18n.T("已完成")
	case "pending", "running":
		return i18n.T("待结果")
	case "aborted":
		return i18n.T("中止")
	case "", "unknown":
		return i18n.T("未知")
	default:
		return state
	}
}

func monitorClusterSafe(event bindings.Event, selectedID string, session *bindings.SessionView) bool {
	if !isExploreEvent(event) || event.ID == selectedID || monitorToolState(event.Tool) == "failed" || isIssueEvent(event, session.Signals) {
		return false
	}
	for _, finding := range session.Risk.Findings {
		if finding.Severity == "p0" || finding.Severity == "p1" {
			for _, id := range finding.EvidenceIDs {
				if id == event.ID {
					return false
				}
			}
		}
	}
	return true
}

func (a *App) exploreCluster(c *ui.Context, key string, events []bindings.Event, expanded bool, connected ...bool) {
	p := designPalette(c)
	first, last := events[0], events[len(events)-1]
	now := time.Now()
	stamp := readableTime(first.Time, now)
	if endStamp := readableTime(last.Time, now); endStamp != stamp {
		stamp += " → " + endStamp
	}
	fullStamp := monitorListEventTime(first)
	if endStamp := monitorListEventTime(last); endStamp != fullStamp {
		fullStamp += " → " + endStamp
	}
	mark := monitorEventOutcomeMark(first)
	for _, event := range events[1:] {
		if monitorEventOutcomeMark(event) != mark {
			mark = monitorOutcomeMark{Label: i18n.T("不同结果"), State: "unknown"}
			break
		}
	}
	monitorQuietButton(c.Key("cluster-"+key), "").Label(i18n.T("展开或收起只读探索")).Tooltip(i18n.T("聚合展示；展开后保留全部原始事件")).FillWidth().Padding(6, 7).Radius(7).OnClick(func() {
		a.mu.Lock()
		if a.expandedClusters == nil {
			a.expandedClusters = map[string]bool{}
		}
		a.expandedClusters[key] = !a.expandedClusters[key]
		a.mu.Unlock()
	}).Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				monitorIcon(c, monitorLayers, p.Muted)
				ui.Textf(c, i18n.T("%d 次连续只读探索"), len(events)).Grow(1).MinWidth(0).SingleLine().FontSize(12)
				ui.Text(c, mark.Label).FontSize(10).TextColor(monitorOutcomeMarkColor(c, mark))
				icon := monitorChevronRight
				if expanded {
					icon = monitorChevronDown
				}
				monitorContentFade(c, ui.Icon(c.Key("cluster-chevron"), icon).Size(12, 12).Shrink(0).TextColor(p.Muted))
			})
			ui.Text(c, stamp).FillWidth().MinWidth(0).SingleLine().Padding(0, 20).FontSize(10).TextColor(p.Muted).Tooltip(fullStamp)
		})
	})
	if expanded {
		a.mu.RLock()
		selected := a.selectedID
		a.mu.RUnlock()
		for index, event := range events {
			continues := index+1 < len(events) || len(connected) > 0 && connected[0]
			a.timelineEventRow(c, event, selected == event.ID, continues)
		}
	}
}

func isExploreEvent(event bindings.Event) bool {
	return event.Tool != nil && event.Tool.Category == "explore" && event.Tool.State != "failed"
}
