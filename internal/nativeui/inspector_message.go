package nativeui

import (
	"fmt"
	"github.com/amlun/agentlens/internal/i18n"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo/ui"
)

// renderMessageInspector is the second tab's content, not another scroll view.
// The inspector shell owns reading position; selection immediately reveals all
// loaded message content while the complete DTO is being read asynchronously.
func (a *App) renderMessageInspector(c *ui.Context, session *bindings.SessionView, selectedID string, detail *bindings.Event) {
	p := designPalette(c)
	if session == nil {
		ui.Text(c, i18n.T("选择会话，再选择消息查看详情")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	if selectedID == "" {
		ui.Text(c, i18n.T("选择一条消息查看详情")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
		return
	}
	a.mu.RLock()
	loading, readError := a.eventDetailLoading, a.eventDetailError
	if detail == nil || detail.ID != selectedID {
		detail = nil
		for _, event := range a.events {
			if event.ID == selectedID {
				snapshot := event
				detail = &snapshot
				break
			}
		}
	}
	a.mu.RUnlock()

	ui.Column(c.Key("message-inspector-" + selectedID)).Label(i18n.T("消息详情内容")).FillWidth().MinWidth(0).Gap(10).Background(p.Sidebar).Children(func() {
		if detail != nil {
			presentation := monitorMessagePresentation(*detail)
			ink := designSemanticColor(c, presentation.Semantic)
			inspectorCard(c, "message-heading").Children(func() {
				ui.Row(c.Key("message-heading")).FillWidth().MinWidth(0).Padding(inspectorCardPadding).Gap(10).AlignItems(ui.Start).Children(func() {
					tile := ui.Row(c.Key("message-tile")).Size(32, 32).Shrink(0).Radius(8).AlignItems(ui.Center).Justify(ui.Center)
					if c.Preferences().HighContrast {
						tile = tile.Border(1, p.Rim)
					} else {
						tile = tile.Background(ink.Alpha(.14).Over(p.Card))
					}
					tile.Children(func() { designGlyphElement(c, monitorEventIcon(*detail), 16, ink) })
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, eventTitle(*detail)).Grow(1).MinWidth(0).Wrap().FontWeight(600).FontSize(workbenchTextSize(c, 14)).TextColor(p.Text)
							if mark := monitorEventOutcomeMark(*detail); mark.Label != "" {
								monitorOutcomeBadge(c, "message-outcome", mark)
							} else {
								inspectorPill(c, "message-outcome", i18n.T("已记录"), "", p.Muted)
							}
						})
						timestamp := monitorListTimestamp(detail.Time)
						if timestamp == "—" {
							timestamp = i18n.T("时间未记录")
						}
						ui.Text(c.Key("message-time"), timestamp).Label(colorWhenString(detail.Time != "", detail.Time, timestamp)).FillWidth().Wrap().Font(workbenchMonoFont).FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted).Tooltip(detail.Time)
						context := fmt.Sprintf(i18n.T("#L%d · 序号 %d"), detail.Line, detail.Sequence)
						for index, turn := range session.Turns {
							if turn.ID == detail.TurnID {
								context += fmt.Sprintf(" · T%d", index+1)
								if turn.Model != "" {
									context += " · " + turn.Model
								}
								break
							}
						}
						if presentation.Label == "未知事件" && detail.Type != "" {
							context += " · " + detail.Type
						}
						ui.Text(c, context).FillWidth().Wrap().FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted)
					})
				})
			})
		}
		if readError != "" {
			tone := inspectorToneFor(c, inspectorStateColor(c, "pending"))
			ui.Row(c.Key("message-read-error")).FillWidth().MinWidth(0).Padding(8, 10).Gap(8).Radius(8).Background(tone.Fill).AlignItems(ui.Center).Children(func() {
				designGlyph(c, "warning", 14, tone.Ink)
				ui.Text(c, i18n.T("完整证据读取失败：")+readError).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(tone.Ink)
				monitorQuietButton(c.Key("retry-event-details"), i18n.T("重试读取详情")).Shrink(0).TextColor(p.Accent).OnClick(func() { a.openEvent(selectedID) })
			})
		} else if loading {
			ui.Text(c, i18n.T("正在读取完整证据…")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
		}
		if detail == nil {
			if !loading && readError == "" {
				ui.Text(c, i18n.T("未找到选中消息，请重新选择消息")).FillWidth().Wrap().FontSize(13).TextColor(p.Muted)
			}
			return
		}

		if detail.Tool != nil {
			tool := detail.Tool
			title, shown := i18n.T("输入"), monitorPresentationCode(tool.Input)
			if isCommandEvent(*detail) {
				title, shown = i18n.T("命令"), monitorCommand(tool.Input)
			}
			a.messageInspectorEvidence(c, title, shown, tool.Input, true, p.Rim)
			if tool.Input == "" {
				ui.Text(c, i18n.T("未记录输入")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
			outputRim := p.Rim
			if mark := monitorEventOutcomeMark(*detail); mark.State == "failed" && !c.Preferences().HighContrast {
				outputRim = inspectorStateColor(c, "failed").Alpha(.55).Over(p.Card)
			}
			a.messageInspectorEvidence(c, i18n.T("输出"), tool.Output, tool.Output, true, outputRim)
			if tool.Output == "" {
				label := i18n.T("未见输出证据")
				if state := monitorToolState(tool); state == "pending" || state == "running" {
					label = i18n.T("等结果 · 还没有输出证据")
				}
				ui.Text(c, label).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
			if detail.Text != "" {
				a.messageInspectorEvidence(c, i18n.T("正文"), detail.Text, detail.Text, false, p.Rim)
			}
			if tool.StateEvidence != "" {
				ui.Row(c).FillWidth().MinWidth(0).Padding(0, 2).Gap(6).AlignItems(ui.Center).Children(func() {
					designGlyph(c, "info", 12, p.Muted)
					ui.Text(c, inspectorStateEvidence(tool.StateEvidence)).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(p.Muted)
				})
			}
			if mark := monitorEventOutcomeMark(*detail); mark.Label == "命令待结果" {
				ui.Text(c, i18n.T("调用已完成，子命令结果待后续证据确认。")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(p.Muted)
			}
		} else if detail.Text != "" {
			a.messageInspectorEvidence(c, i18n.T("正文"), detail.Text, detail.Text, false, p.Rim)
		} else {
			ui.Text(c, i18n.T("此消息没有正文，原始记录可在来源中查看。")).FillWidth().Wrap().Padding(0, 2).FontSize(13).TextColor(p.Muted)
		}
		if detail.Truncated || detail.RawLineTruncated || detail.ResultRawLineTruncated {
			ui.Text(c, i18n.T("内容过长，已截断展示；复制保留已载入原文。")).FillWidth().Wrap().Padding(0, 2).FontSize(11).TextColor(inspectorToneFor(c, inspectorStateColor(c, "pending")).Ink)
		}
		inspectorCaption(c, i18n.T("来源与关联"), "")
		inspectorCard(c, "message-source").Children(func() {
			a.monitorEventSource(c, *detail)
			inspectorCardDivider(c)
			a.messageInspectorAssociations(c, session, *detail)
		})
	})
}

// A local code surface, never a capped or nested scroll. Display normalization
// is deliberately separate from clipboard data, including whitespace and JSON.
func (a *App) messageInspectorEvidence(c *ui.Context, title, shown, original string, code bool, rim ui.Color) {
	if shown == "" && original == "" {
		return
	}
	p := designPalette(c)
	ui.Column(c.Key("message-evidence-"+title)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, rim).Radius(inspectorCardRadius).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Padding(4, 6, 4, inspectorCardPadding).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(workbenchTextSize(c, 11)).TextColor(p.Muted)
			if count := len([]rune(original)); count > 0 {
				ui.Textf(c, i18n.T("%d 字符"), count).Shrink(0).SingleLine().FontSize(workbenchTextSize(c, 10)).TextColor(p.Muted)
			}
			monitorIconButton(c.Key("copy-"+title), i18n.T("复制")+title, monitorCopy).Size(24, 24).Padding(5).Radius(6).OnClick(func() {
				c.WriteClipboard(original)
				c.Toast(i18n.T("已复制原文到剪贴板"))
			})
		})
		ui.Box(c).FillWidth().Height(1).Background(rim)
		body := ui.Column(c.Key("message-surface-"+title)).FillWidth().MinWidth(0).Padding(10, inspectorCardPadding, 12)
		if code {
			body = body.Background(p.Canvas)
		}
		body.Children(func() {
			content := ui.Text(c.Key("message-content-"+title), shown).FillWidth().Wrap().PreserveSpaces().FontSize(workbenchTextSize(c, 15)).LineHeight(1.65).TextColor(p.Text)
			if code {
				content.Font(workbenchMonoFont).FontSize(workbenchTextSize(c, 13)).LineHeight(1.6)
			}
		})
	})
}

// Ancillary navigation remains available, but does not outrank message content.
func (a *App) messageInspectorAssociations(c *ui.Context, session *bindings.SessionView, event bindings.Event) {
	p := designPalette(c)
	box := ui.Column(c.Key("message-associations-" + event.ID)).FillWidth().MinWidth(0).Gap(6)
	open := ui.Local(box, "associations-open", func() bool { return false })
	box.Children(func() {
		monitorQuietButton(c.Key("message-associations-toggle"), "").Label(i18n.T("关联与诊断")).FillWidth().MinHeight(38).Padding(8, inspectorCardPadding).Radius(0).OnClick(func() { *open = !*open }).Children(func() {
			ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
				designGlyph(c, "target", 14, p.Muted)
				ui.Text(c, i18n.T("关联与诊断")).Grow(1).FontSize(13).TextColor(p.Text)
				icon := monitorChevronRight
				if *open {
					icon = monitorChevronDown
				}
				ui.Icon(c, icon).Size(12, 12).Shrink(0).TextColor(p.Muted)
			})
		})
		if !*open {
			return
		}
		ui.Column(c.Key("message-associations-content")).FillWidth().MinWidth(0).Padding(2, inspectorCardPadding, inspectorCardPadding).Gap(8).Children(func() {
			a.inspectorMessageRelations(c, session, event)
			if event.Tool != nil {
				if event.Tool.CallID != "" {
					a.inspectorCodeEvidence(c, i18n.T("调用 ID"), event.Tool.CallID)
				}
				for index, path := range event.Tool.Paths {
					monitorQuietButton(c.Key(fmt.Sprintf("message-path-%d", index)), "").Label(i18n.T("聚焦路径 ")+path.Path).FillWidth().Padding(5, 0).Tooltip(path.Path).OnClick(func() {
						a.mu.Lock()
						a.focusedPath, a.timelineFilter = path.Path, "all"
						a.mu.Unlock()
					}).Children(func() {
						label, semantic := monitorPathPresentation(path.Direction)
						ui.Row(c).FillWidth().Gap(6).Children(func() {
							ui.Text(c, label).FontSize(11).TextColor(designSemanticColor(c, semantic))
							ui.Text(c, path.Path).Grow(1).MinWidth(0).Wrap().FontSize(11).TextColor(p.Text)
						})
					})
				}
			}
			for _, failure := range session.Digest.Failures {
				if failure.EventID != event.ID {
					continue
				}
				label := i18n.T("未观察到后续通过")
				if failure.Resolved {
					label = i18n.T("已恢复 · 后续有通过证据")
				}
				ui.Text(c, label).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				if failure.Evidence != "" {
					ui.Text(c, failure.Evidence).FillWidth().Wrap().FontSize(11).TextColor(p.Text)
				}
				if failure.ResolvedByEventID != "" {
					monitorQuietButton(c.Key("event-recovery-"+failure.EventID), fmt.Sprintf(i18n.T("后来通过 · 第 %d 行"), failure.ResolvedLine)).OnClick(func() { a.jumpToEvent(failure.ResolvedByEventID) })
				}
			}
			for _, signal := range session.Signals {
				for _, id := range signal.Evidence {
					if id != event.ID {
						continue
					}
					ui.Text(c, i18n.T("推断 · ")+signal.Message).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
					break
				}
			}
			a.monitorEventRisk(c, session, event.ID)
			if event.TurnID == "" && event.Tool == nil && len(session.Signals) == 0 && len(session.Digest.Failures) == 0 {
				ui.Text(c, i18n.T("未记录任务或调用关联")).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			} else if event.TurnID != "" {
				known := false
				for _, turn := range session.Turns {
					known = known || turn.ID == event.TurnID
				}
				if !known {
					ui.Text(c, i18n.T("任务 · ")+strings.TrimSpace(event.TurnID)).FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
				}
			}
		})
	})
}

func colorWhenString(condition bool, yes, no string) string {
	if condition {
		return yes
	}
	return no
}
