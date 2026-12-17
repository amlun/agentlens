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
		{label: i18n.T("会话监控"), hint: "⌘1", query: i18n.T("监控 会话"), group: i18n.T("快捷操作"), run: func() { a.setView(viewMonitor) }},
		{label: i18n.T("统计与审计"), hint: "⌘2", query: i18n.T("统计 报告"), group: i18n.T("快捷操作"), run: func() { a.setView(viewAnalytics) }},
		{label: i18n.T("设置"), hint: "⌘3", query: i18n.T("规则 索引 主题 更新"), group: i18n.T("快捷操作"), run: func() { a.setView(viewSettings) }},
		{label: i18n.T("刷新会话"), query: i18n.T("本地 扫描 刷新"), group: i18n.T("快捷操作"), run: a.loadSessions},
		{label: i18n.T("切换会话列表"), hint: "⌘B", query: i18n.T("显示 隐藏 左栏"), group: i18n.T("快捷操作"), run: a.toggleSessionsPane},
		{label: i18n.T("切换检查器"), hint: "⌘I", query: i18n.T("显示 隐藏 检查器 右栏"), group: i18n.T("快捷操作"), run: a.toggleInspectorPane},
		{label: i18n.T("专注模式"), hint: "⌘⇧F", query: i18n.T("专注 focus 左右栏"), group: i18n.T("快捷操作"), run: a.toggleFocusMode},
		{label: i18n.T("切换浅色外观"), query: i18n.T("浅色 外观"), group: i18n.T("外观与应用"), run: func() { a.setTheme("light") }},
		{label: i18n.T("切换深色外观"), query: i18n.T("深色 外观"), group: i18n.T("外观与应用"), run: func() { a.setTheme("dark") }},
		{label: i18n.T("跟随系统外观"), query: i18n.T("系统 外观"), group: i18n.T("外观与应用"), run: func() { a.setTheme("system") }},
		{label: i18n.T("检查应用更新"), query: i18n.T("更新 update"), group: i18n.T("外观与应用"), run: a.checkForUpdate},
	}
	if selected != "" {
		items = append(items, commandItem{label: i18n.T("会话报告"), query: i18n.T("预览 审查 导出 报告"), group: i18n.T("审查报告"), run: a.openSessionReport})
	}
	if view == viewAnalytics {
		items = append(items, commandItem{label: i18n.T("项目报告"), query: i18n.T("预览 审查 导出 项目报告"), group: i18n.T("审查报告"), run: a.openProjectReport})
	}
	if session != nil {
		items = append(items, commandItem{label: i18n.T("搜索事件"), hint: "⌘F", query: i18n.T("搜索 时间线 事件"), group: i18n.T("快捷操作"), run: func() {
			a.setView(viewMonitor)
			a.mu.Lock()
			a.focusTimelineSearch = a.session != nil
			a.mu.Unlock()
		}})
		for index, turn := range session.Turns {
			if turn.FirstEventID == "" {
				continue
			}
			items = append(items, commandItem{label: fmt.Sprintf(i18n.T("任务 %d · %s"), index+1, turn.Objective), hint: turn.Model, query: turn.ID + " " + turn.Objective, group: i18n.T("当前会话任务"), run: func() { a.openSessionAt(selected, turn.FirstEventID); a.setView(viewMonitor) }})
		}
		for _, signal := range session.Signals {
			if len(signal.Evidence) == 0 {
				continue
			}
			items = append(items, commandItem{label: signal.Message, hint: strings.ToUpper(signal.Level), query: signal.Rule + " " + signal.Message, group: i18n.T("风险信号定位"), run: func() { a.openSessionAt(selected, signal.Evidence[0]); a.setView(viewMonitor) }})
		}
	}
	for _, summary := range sessions {
		items = append(items, commandItem{label: shortSessionTitle(summary), hint: projectLabel(summary.CWD), query: summary.ID + " " + summary.CWD + " " + summary.Objective, group: i18n.T("切换本地会话"), run: func() { a.openSession(summary.Path); a.setView(viewMonitor) }})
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
				ui.Text(c, i18n.T("命令面板")).Grow(1).Bold().FontSize(20)
				auditTextButton(c, "close-command-palette", i18n.T("关闭")).Label(i18n.T("Esc 关闭")).TextColor(t.TextMuted).OnClick(func() { a.mu.Lock(); a.commandOpen, a.commandQuery = false, ""; a.mu.Unlock() })
			})
			search := query
			field := ui.TextInput(c.Key("command-query"), &search).Label(i18n.T("搜索命令")).Placeholder(i18n.T("搜索操作、会话、任务或提示")).FillWidth().AutoFocus()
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
			ui.Scroll(c.Key("command-results")).Role(ui.RoleListBox).Label(i18n.T("命令结果")).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(3).FillWidth().Children(func() {
					if len(matches) == 0 {
						ui.Column(c).Padding(28, 12).Gap(7).AlignItems(ui.Center).Children(func() {
							ui.Text(c, i18n.T("没有匹配命令")).FontSize(12).TextColor(t.TextMuted)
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
			ui.Text(c, i18n.T("↑ ↓ 选择  ·  ↵ 执行  ·  Esc 关闭")).FontSize(12).TextColor(t.TextMuted)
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
	case "会话监控", "打开会话监控":
		return "monitor"
	case "统计与审计", "打开统计与审计":
		return "chart"
	case "设置", "打开设置":
		return "settings"
	case "刷新会话", "刷新本地会话", "检查应用更新":
		return "refresh"
	case "切换会话列表":
		return "left"
	case "切换检查器":
		return "right"
	case "专注模式":
		return "target"
	case "切换浅色外观":
		return "sun"
	case "切换深色外观":
		return "moon"
	case "跟随系统外观":
		return "system"
	}
	switch item.group {
	case "审查报告":
		return "file"
	case "当前会话任务":
		return "layers"
	case "风险信号定位":
		return "findings"
	case "切换本地会话":
		return "monitor"
	}
	return "search"
}
