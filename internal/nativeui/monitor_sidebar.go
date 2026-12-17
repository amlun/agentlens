package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderSessionSidebar(c *ui.Context) {
	t := c.Theme()
	p := designPalette(c)
	a.mu.RLock()
	query, filter, source := a.query, a.listFilter, a.listSource
	sessions := append([]bindings.SessionSummary(nil), a.sessions...)
	selected, loading := a.selected, a.loadingList
	notes := append([]string(nil), a.listNotes...)
	errText := a.errorText
	collapsed := make(map[string]bool, len(a.collapsedProjects))
	for key, value := range a.collapsedProjects {
		collapsed[key] = value
	}
	revealed := make(map[string]bool, len(a.revealedProjects))
	for key, value := range a.revealedProjects {
		revealed[key] = value
	}
	a.mu.RUnlock()
	queryValue := query
	filtered := make([]bindings.SessionSummary, 0, len(sessions))
	now := time.Now()
	for _, session := range sessions {
		if matchesSessionSource(session, source) && matchesSessionFilter(session, filter, now) && matchesSession(session, query) {
			filtered = append(filtered, session)
		}
	}
	groups := groupSessions(filtered)
	ui.Column(c.Key("monitor-session-pane")).Label(i18n.T("会话导航")).Fill().MinWidth(0).Clip().Background(p.Sidebar).Children(func() {
		ui.Column(c).FillWidth().Padding(14, 12, 10).Gap(9).Children(func() {
			ui.Row(c).FillWidth().Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Text(c, i18n.T("会话")).Grow(1).Bold().FontSize(14).TextColor(p.Text)
				ui.Text(c, i18n.T("本地")).FontSize(11).TextColor(p.Muted).Tooltip(i18n.T("来源：本机 Codex、Claude Code 和 Cursor 会话日志"))
				monitorIconButton(c.Key("refresh-sessions"), i18n.T("重新扫描本地会话"), monitorRefresh).Disabled(loading).OnClick(a.loadSessions)
			})
			a.sessionSourcePicker(c, source)
			if ui.SearchField(c.Key("session-search"), &queryValue).Placeholder(i18n.T("搜索任务、项目或路径")).FillWidth().MinWidth(0).FontSize(12).Height(30).Changed() {
				a.mu.Lock()
				a.query = queryValue
				a.mu.Unlock()
			}
			ui.Row(c).FillWidth().Gap(2).Padding(2).Background(p.Sidebar).Border(1, p.Rim).Radius(12).Children(func() {
				for _, item := range []struct{ id, label string }{{"all", i18n.T("全部")}, {"recent", i18n.T("最近 7 天")}, {"risk", i18n.T("有风险")}} {
					button := monitorSegment(c.Key("list-filter-"+item.id), item.label, filter == item.id).OnClick(func() { a.mu.Lock(); a.listFilter = item.id; a.mu.Unlock() })
					if item.id == "risk" {
						button.Tooltip(i18n.T("P0 / P1 规则命中，仅统计已索引会话。"))
					}
				}
			})
		})
		ui.Divider(c)
		ui.Row(c).FillWidth().Padding(7, 12, 3).Gap(5).Children(func() {
			ui.Textf(c, i18n.T("%d 条会话 · %d 个项目"), len(filtered), len(groups)).Grow(1).MinWidth(0).SingleLine().TextColor(p.Muted).FontSize(11)
			if loading {
				ui.Text(c, i18n.T("扫描中…")).TextColor(p.Accent).FontSize(11)
			}
		})
		ui.Scroll(c).Role(ui.RoleListBox).Label(i18n.T("会话列表")).Fill().MinWidth(0).Padding(2, 8, 10).Children(func() {
			if len(sessions) == 0 && loading {
				monitorFocusEmpty(c, i18n.T("正在扫描本机会话"), i18n.T("首次读取可能需要一些时间。"), 100)
				return
			}
			if len(sessions) == 0 {
				monitorFocusEmpty(c, i18n.T("尚未发现会话"), i18n.T("确认本机 Codex、Claude Code 或 Cursor 已生成会话日志。"), 100)
				monitorQuietButton(c.Key("empty-refresh"), i18n.T("重新扫描")).OnClick(a.loadSessions)
				if errText != "" {
					ui.Text(c, errText).Wrap().TextColor(t.Danger).FontSize(11)
				}
				return
			}
			if len(groups) == 0 {
				label := i18n.T("当前筛选没有会话")
				if query != "" {
					label = i18n.T("没有找到匹配的会话")
				}
				monitorFocusEmpty(c, label, i18n.T("尝试清除搜索关键词或切回“全部”。"), 100)
				monitorQuietButton(c.Key("clear-session-filter"), i18n.T("显示全部会话")).OnClick(func() { a.mu.Lock(); a.query, a.listFilter, a.listSource = "", "all", ""; a.mu.Unlock() })
				return
			}
			for _, group := range groups {
				isCollapsed := collapsed[group.Key] && strings.TrimSpace(query) == ""
				ui.Column(c.Key("session-group-"+group.Key)).FillWidth().Gap(2).Padding(4, 0, 8).Children(func() {
					monitorQuietButton(c.Key("project-"+group.Key), "").FillWidth().Padding(5, 3).Tooltip(group.Key).OnClick(func() {
						a.mu.Lock()
						if a.collapsedProjects == nil {
							a.collapsedProjects = map[string]bool{}
						}
						a.collapsedProjects[group.Key] = !a.collapsedProjects[group.Key]
						a.mu.Unlock()
					}).Children(func() {
						ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							icon := monitorChevronDown
							if isCollapsed {
								icon = monitorChevronRight
							}
							monitorContentFade(c, ui.Icon(c.Key("project-chevron"), icon).Size(14, 14).Shrink(0).TextColor(p.Muted))
							ui.Text(c, group.Label).Grow(1).MinWidth(0).SingleLine().Bold().FontSize(12).TextColor(p.Text)
							if group.P0 > 0 {
								ui.Textf(c, "P0·%d", group.P0).TextColor(t.Danger).FontSize(11)
							}
							if group.P1 > 0 {
								ui.Textf(c, "P1·%d", group.P1).TextColor(designSemanticColor(c, "warning")).FontSize(11)
							}
							ui.Textf(c, "%d", len(group.Sessions)).TextColor(p.Muted).FontSize(11)
						})
					})
					if isCollapsed {
						return
					}
					limit := 5
					if revealed[group.Key] || strings.TrimSpace(query) != "" {
						limit = len(group.Sessions)
					}
					for index, session := range group.Sessions {
						if session.Path == selected && index >= limit {
							limit = index + 1
						}
					}
					projectSessions := ui.Column(c.Key("project-sessions-"+group.Key)).FillWidth().Gap(5).Padding(2, 0, 0, 7).BorderStartWidth(1).BorderColor(p.Rim)
					designEntrance(c, projectSessions, "project-sessions-"+group.Key).Children(func() {
						for index, session := range group.Sessions {
							if index >= limit {
								break
							}
							a.sessionRow(c, session, selected == session.Path)
						}
					})
					if hidden := len(group.Sessions) - limit; hidden > 0 {
						monitorQuietButton(c.Key("reveal-"+group.Key), fmt.Sprintf(i18n.T("展开另外 %d 条历史会话"), hidden)).FillWidth().OnClick(func() {
							a.mu.Lock()
							if a.revealedProjects == nil {
								a.revealedProjects = map[string]bool{}
							}
							a.revealedProjects[group.Key] = true
							a.mu.Unlock()
						})
					} else if revealed[group.Key] && len(group.Sessions) > 5 {
						monitorQuietButton(c.Key("hide-history-"+group.Key), i18n.T("收起历史会话")).FillWidth().OnClick(func() { a.mu.Lock(); a.revealedProjects[group.Key] = false; a.mu.Unlock() })
					}
				})
			}
			if len(notes) > 0 || errText != "" {
				ui.Column(c).FillWidth().Padding(9, 8).Gap(5).Background(p.Sidebar).Border(1, p.Rim).Radius(12).Children(func() {
					ui.Text(c, i18n.T("扫描说明")).Bold().FontSize(11).TextColor(t.Warning)
					if errText != "" {
						ui.Text(c, errText).Wrap().FontSize(11).TextColor(p.Muted)
					}
					for _, note := range notes {
						ui.Text(c, note).Wrap().FontSize(11).TextColor(p.Muted)
					}
				})
			}
		})
	})
}

func (a *App) sessionRow(c *ui.Context, session bindings.SessionSummary, selected bool) {
	p := designPalette(c)
	status := sessionStatusFor(c, session.Activity)
	row := monitorQuietButton(c.Key("session-"+session.Path), "").Role(ui.RoleOption).Label(i18n.T("打开会话 ")+session.ID).FillWidth().MinWidth(0).Padding(10, 9).AlignItems(ui.Start).Border(1, ui.Transparent).BorderStartWidth(3).Radius(9).OnClick(func() { a.openSession(session.Path) })
	row = monitorRowSurface(c, row, selected)
	row.Description(i18n.T("打开会话"))
	if selected {
		row = row.BorderColor(p.Accent)
	}
	row.Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				text := ui.Text(c, shortSessionTitle(session)).Grow(1).MinWidth(0).SingleLine().FontSize(workbenchTextSize(c, 14)).TextColor(p.Text)
				if selected {
					text.FontWeight(600)
				}
				if level := strings.ToLower(session.RiskLevel); level == "p0" || level == "p1" {
					color := designSemanticColor(c, "warning")
					if level == "p0" {
						color = c.Theme().Danger
					}
					ui.Text(c.Key("session-risk"), strings.ToUpper(level)).Shrink(0).SingleLine().Font(workbenchMonoFont).FontWeight(600).FontSize(workbenchTextSize(c, 10)).TextColor(designReadableColor(color, p.Text, p.Sidebar, p.Tint.Over(p.Canvas)))
				}
			})
			ui.Row(c).FillWidth().MinWidth(0).Wrap().Gap(5).AlignItems(ui.Center).Children(func() {
				sessionStatusGlyph(c, "session-status-glyph", status, 11)
				ui.Text(c.Key("session-status"), status.Label).Shrink(0).SingleLine().FontWeight(status.Weight).FontSize(workbenchTextSize(c, 12)).TextColor(status.Ink)
				ui.Spacer(c)
				ui.Text(c, monitorListStamp(session.UpdatedAt)).Shrink(0).SingleLine().FontSize(workbenchTextSize(c, 12)).TextColor(p.Muted)
			})
		})
	})
	ui.TooltipBase(c.Key("session-tip-"+session.ID), row, func(tip ui.Element) {
		tip.AttachTo(row, ui.AnchorTopRight, ui.AnchorTopLeft).MarginStart(10)
		tip.Label(i18n.T("会话简览")).Width(232).Padding(4, 0).Background(p.Card).Border(1, p.Rim).Radius(10).TextColor(p.Text)
		if !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency {
			tip.Shadow(0, 8, 24, 0, ui.RGBA(8, 19, 16, 0.16))
		}
		tip.Children(func() { sessionGlance(c, session, status) })
	})
}

// sessionGlance only shows facts the row does not: how long ago the log was
// written, how big it is, rule hits, cost and parsing quality.
func sessionGlance(c *ui.Context, session bindings.SessionSummary, status sessionStatus) {
	p := designPalette(c)
	ui.Row(c).FillWidth().MinWidth(0).Padding(8, inspectorCardPadding, 6).Gap(8).AlignItems(ui.Center).Children(func() {
		inspectorPill(c, "glance-status", status.Label, status.Glyph, status.Color)
		ui.Spacer(c)
		agent := strings.TrimSpace(session.Agent)
		if version := strings.TrimSpace(session.Version); version != "" {
			agent = strings.TrimSpace(agent + " " + version)
		}
		if agent != "" {
			ui.Text(c, monitorListCompactText(agent, 22)).Shrink(1).MinWidth(0).SingleLine().FontSize(11).TextColor(p.Muted)
		}
	})
	for _, fact := range sessionGlanceFacts(session) {
		inspectorKeyValue(c, "glance-"+fact.label, fact.label, fact.value, colorWhen(fact.warn, designSemanticColor(c, "warning"), p.Text))
	}
}

type sessionGlanceFact struct {
	label, value string
	warn         bool
}

func sessionGlanceFacts(session bindings.SessionSummary) []sessionGlanceFact {
	facts := []sessionGlanceFact{{label: i18n.T("最近写入"), value: monitorListTimestamp(session.UpdatedAt)}}
	if session.Size > 0 {
		facts = append(facts, sessionGlanceFact{label: i18n.T("日志大小"), value: formatBytes(session.Size)})
	}
	if session.FindingCount > 0 {
		value := fmt.Sprintf(i18n.T("%d 条"), session.FindingCount)
		if level := strings.ToUpper(session.RiskLevel); level == "P0" || level == "P1" || level == "P2" {
			value = level + " · " + value
		}
		facts = append(facts, sessionGlanceFact{label: i18n.T("规则提示"), value: value, warn: true})
	}
	if session.EstimatedCostUSD > 0 {
		facts = append(facts, sessionGlanceFact{label: i18n.T("估算费用"), value: analyticsUSD(session.EstimatedCostUSD)})
	}
	switch session.IndexStatus {
	case "partial":
		facts = append(facts, sessionGlanceFact{label: i18n.T("解析"), value: i18n.T("部分记录未识别"), warn: true})
	case "failed":
		facts = append(facts, sessionGlanceFact{label: i18n.T("解析"), value: i18n.T("未完成评估"), warn: true})
	}
	return facts
}

type sessionStatus struct {
	Label, Glyph string
	Color, Ink   ui.Color
	Weight       int
	Running      bool
}

func sessionStatusFor(c *ui.Context, activity string) sessionStatus {
	p, t := designPalette(c), c.Theme()
	status := sessionStatus{Label: i18n.T("状态未知"), Glyph: "pending", Color: p.Muted, Weight: 400}
	switch activity {
	case "started", "running":
		status = sessionStatus{Label: i18n.T("进行中"), Glyph: "loader", Color: p.Accent, Weight: 600, Running: true}
	case "ended", "completed":
		status = sessionStatus{Label: i18n.T("已结束"), Glyph: "check", Color: t.Success, Weight: 400}
	case "failed":
		status = sessionStatus{Label: i18n.T("失败"), Glyph: "stop", Color: t.Danger, Weight: 600}
	case "aborted":
		status = sessionStatus{Label: i18n.T("已中止"), Glyph: "stop", Color: t.Danger, Weight: 600}
	}
	status.Ink = designReadableColor(status.Color, p.Text, p.Sidebar, p.Tint.Over(p.Canvas))
	if status.Glyph == "pending" {
		status.Ink = p.Muted
	}
	return status
}

// sessionStatusGlyph turns only while the log says the session is running,
// and stays still with Reduce Motion.
func sessionStatusGlyph(c *ui.Context, key string, status sessionStatus, size float32) {
	glyph := designGlyphElement(c.Key(key), designGlyphSource(status.Glyph), size, status.Ink)
	if status.Running && !c.Preferences().ReduceMotion {
		glyph.Rotate(glyph.Loop("spin", 1100*time.Millisecond, ui.Linear) * 360)
	}
}

func monitorListStamp(value string) string {
	return readableTime(value, time.Now())
}
