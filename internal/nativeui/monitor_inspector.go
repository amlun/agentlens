package nativeui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/amlun/agentlens/internal/bindings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderInspector(c *ui.Context) {
	p := designPalette(c)
	a.mu.RLock()
	session, detail := a.session, a.detail
	selectedID, selectedTab := a.selectedID, a.inspectorTab
	a.mu.RUnlock()
	if selectedTab < inspectorOverview || selectedTab > inspectorRisk {
		selectedTab = inspectorOverview
	}
	labels := []string{"总览", "消息详情", "提示"}
	ui.Column(c.Key("monitor-inspector-pane")).Label("证据检查器").Fill().MinWidth(0).Clip().Background(p.Sidebar).Children(func() {
		// Same rhythm as the timeline header: a 15 DIP title row, then a
		// segmented control on a recessed track.
		ui.Row(c).FillWidth().Padding(10, 12, 6).Gap(7).AlignItems(ui.Center).Children(func() {
			monitorIcon(c, designGlyphSource("overview"), p.Accent)
			ui.Text(c, "会话检视").Grow(1).MinWidth(0).SingleLine().Bold().FontSize(15).TextColor(p.Text)
			if session != nil && session.Risk.FindingCount > 0 {
				inspectorPill(c, "inspector-risk-count", fmt.Sprintf("%d 条提示", session.Risk.FindingCount), "warning", monitorRiskColor(c, session.Risk.RiskLevel))
			}
		})
		ui.Row(c).FillWidth().Padding(2, 12, 10).Children(func() {
			ui.Row(c).Role(ui.RoleTabList).Label("检查器标签").FillWidth().Gap(2).Padding(2).Radius(9).Background(p.Rim.Alpha(.45).Over(p.Sidebar)).Children(func() {
				for index, label := range labels {
					monitorSegment(c.Key("inspector-tab-"+label), label, selectedTab == index).Role(ui.RoleTab).Label(label).OnClick(func() { a.mu.Lock(); a.inspectorTab = index; a.mu.Unlock() })
				}
			})
		})
		ui.Divider(c)
		scope := fmt.Sprintf("%d", selectedTab)
		if session != nil {
			scope = session.Summary.Path + "-" + scope
		}
		if selectedTab == inspectorMessage {
			scope += "-" + selectedID
		}
		ui.Scroll(c.Key("monitor-inspector-scroll-"+scope)).Label("检查器阅读区").Fill().MinWidth(0).Padding(12, 12, 20).Children(func() {
			if session == nil {
				ui.Text(c, "选择会话查看"+labels[selectedTab]).FillWidth().Wrap().FontSize(12).TextColor(p.Muted)
				return
			}
			switch selectedTab {
			case inspectorMessage:
				a.renderMessageInspector(c, session, selectedID, detail)
			case inspectorRisk:
				a.renderRiskInspector(c, session)
			default:
				a.renderInspectorOverview(c, session)
			}
		})
	})
}

func (a *App) inspectorSessionDirectory(c *ui.Context, session *bindings.SessionView) {
	if session.Summary.CWD == "" {
		return
	}
	p := designPalette(c)
	monitorQuietButton(c.Key("inspector-copy-directory"), "").Label("复制工作目录").FillWidth().MinWidth(0).Padding(9, inspectorCardPadding).Radius(0).Tooltip(session.Summary.CWD).OnClick(func() { c.WriteClipboard(session.Summary.CWD); c.Toast("已复制工作目录") }).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			monitorIcon(c, monitorFolder, p.Muted)
			ui.Text(c, session.Summary.CWD).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11).TextColor(p.Text)
			monitorIcon(c, monitorCopy, p.Muted)
		})
	})
}

func (a *App) monitorEventSource(c *ui.Context, event bindings.Event) {
	t := c.Theme()
	p := designPalette(c)
	box := ui.Column(c.Key("event-source-box")).FillWidth().MinWidth(0)
	open := ui.Local(box, "source-open", func() bool { return false })
	reviewRequest := ui.Local(box, "review-source-request", func() uint64 { return 0 })
	if location := a.reviewSourceLocation(event.ID); location.Pending && location.Request != *reviewRequest {
		*open, *reviewRequest = true, location.Request
	}
	box.Children(func() {
		monitorQuietButton(c.Key("event-source-"+event.ID), "").Label("来源原始证据").FillWidth().MinHeight(38).Padding(8, inspectorCardPadding).Radius(0).OnClick(func() { *open = !*open }).Children(func() {
			ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
				designGlyph(c, "file", 14, p.Muted)
				ui.Text(c, "来源").Grow(1).MinWidth(0).FontSize(13).TextColor(p.Text)
				ui.Textf(c, "#L%d", event.Line).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				icon := monitorChevronRight
				if *open {
					icon = monitorChevronDown
				}
				monitorContentFade(c, ui.Icon(c.Key("source-chevron"), icon).Size(12, 12).Shrink(0).TextColor(p.Muted))
			})
		})
		if !*open {
			return
		}
		sourcePanel := ui.Column(c.Key("source-content-"+event.ID)).FillWidth().MinWidth(0).Padding(2, inspectorCardPadding, inspectorCardPadding).Gap(9)
		designEntrance(c, sourcePanel, "source-content-"+event.ID).Children(func() {
			monitorProperty(c, "时间", event.Time)
			monitorProperty(c, "序号", fmt.Sprintf("#%d", event.Sequence))
			monitorProperty(c, "记录类型", event.Record)
			if event.Tool != nil && event.Tool.CallID != "" {
				a.inspectorCodeEvidence(c, "调用 ID", event.Tool.CallID)
			}
			a.mu.RLock()
			path := a.selected
			if path == "" && a.session != nil {
				path = a.session.Summary.Path
			}
			a.mu.RUnlock()
			if path != "" {
				a.inspectorCodeEvidence(c, "源日志路径", path)
			}
			a.reviewSourceEvidence(c, event.ID, event.Line, fmt.Sprintf("来源日志 · 第 %d 行", event.Line), event.RawLine)
			if event.RawLine == "" {
				ui.Text(c, "当前事件没有可展示的日志原文。").FillWidth().Wrap().FontSize(11).TextColor(p.Muted)
			}
			if event.ResultRawLine != "" {
				line := event.Line
				if event.Tool != nil && event.Tool.ResultLine > 0 {
					line = event.Tool.ResultLine
				}
				a.reviewSourceEvidence(c, event.ID, line, fmt.Sprintf("结果日志 · 第 %d 行", line), event.ResultRawLine)
			}
			for index, evidence := range event.EvidenceRawLines {
				ui.Column(c.Key(fmt.Sprintf("raw-evidence-%d", index))).FillWidth().Children(func() {
					a.reviewSourceEvidence(c, event.ID, evidence.Line, fmt.Sprintf("关联证据 · 第 %d 行", evidence.Line), evidence.RawLine)
					if evidence.Truncated {
						ui.Text(c, "原文已截断").FontSize(11).TextColor(t.Warning)
					}
				})
			}
		})
	})
}

func (a *App) evidenceBlock(c *ui.Context, title, value string, limit int) {
	a.presentationEvidenceBlock(c, title, value, limit, messagePresentation{Glyph: "terminal", Semantic: "unknown", Format: "code"})
}

func (a *App) presentationEvidenceBlock(c *ui.Context, title, value string, limit int, presentation messagePresentation) {
	if value == "" {
		return
	}
	t := c.Theme()
	p := designPalette(c)
	box := ui.Column(c.Key("evidence-"+title)).FillWidth().MinWidth(0).Clip().Background(p.Card).Border(1, p.Rim).Radius(12)
	pretty := ui.Local(box, "pretty-json", func() bool { return title == "输入" || title == "输出" })
	formatted := bytes.Buffer{}
	isJSON := json.Indent(&formatted, []byte(value), "", "  ") == nil
	shown := value
	if isJSON && *pretty {
		shown = formatted.String()
	}
	truncated := len([]rune(shown)) > limit
	if truncated {
		shown = clip(shown, limit)
	}
	box.Children(func() {
		ui.Row(c).FillWidth().Padding(4, 8).Gap(5).Background(p.Sidebar).AlignItems(ui.Center).Children(func() {
			monitorIcon(c, designGlyphSource(presentation.Glyph), designSemanticColor(c, presentation.Semantic))
			ui.Text(c, title).Grow(1).MinWidth(0).SingleLine().Bold().FontSize(11).TextColor(p.Text)
			if isJSON {
				label := "格式化 JSON"
				if *pretty {
					label = "紧凑原文"
				}
				monitorQuietButton(c.Key("pretty-"+title), label).FontSize(11).Padding(3, 4).OnClick(func() { *pretty = !*pretty })
			}
			monitorIconButton(c.Key("copy-"+title), "复制"+title, monitorCopy).OnClick(func() { mygo.Clipboard.WriteText(value); c.Toast("已复制原文到剪贴板") })
		})
		ui.Divider(c)
		ui.Scroll(c).FillWidth().MinWidth(0).MaxHeight(240).Children(func() {
			semantics := monitorPatchLineSemantics(shown)
			patch := false
			for _, semantic := range semantics {
				patch = patch || semantic != ""
			}
			if patch {
				ui.Column(c).FillWidth().MinWidth(0).Padding(11, 12).Children(func() {
					for index, line := range strings.Split(shown, "\n") {
						color := p.Text
						if semantics[index] != "" {
							color = designSemanticColor(c, semantics[index])
						}
						if line == "" {
							line = " "
						}
						ui.Text(c, line).FillWidth().Wrap().PreserveSpaces().Font(workbenchMonoFont).FontSize(11).LineHeight(1.65).TextColor(color)
					}
				})
				return
			}
			content := ui.Text(c.Key("evidence-content"), shown).FillWidth().Wrap().PreserveSpaces().Padding(11, 12).LineHeight(1.65).TextColor(p.Text)
			if presentation.Format == "code" || presentation.Format == "command" || isJSON {
				content.Font(workbenchMonoFont).FontSize(11)
			} else {
				content.FontSize(12)
			}
			monitorContentFade(c, content)
		})
		if truncated {
			ui.Text(c, "展示已截断 · 复制保留已载入原文").FillWidth().Wrap().Padding(3, 8).FontSize(11).TextColor(t.Warning)
		}
	})
}

func (a *App) copyRow(c *ui.Context, label, value string) {
	p := designPalette(c)
	monitorQuietButton(c.Key("copy-value-"+label), "").FillWidth().Padding(9, 10).Background(p.Card).Border(1, p.Rim).Radius(12).Tooltip("仅复制，不执行：" + value).OnClick(func() { mygo.Clipboard.WriteText(value); c.Toast("已复制到剪贴板，未执行") }).Children(func() {
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(p.Muted)
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, value).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11)
				monitorIcon(c, monitorCopy, p.Muted)
			})
		})
	})
}

func monitorProperty(c *ui.Context, label, value string) {
	p := designPalette(c)
	if strings.TrimSpace(value) == "" {
		value = "未记录"
	}
	ui.Row(c).FillWidth().Gap(8).Padding(3, 0).AlignItems(ui.Center).Children(func() {
		name := ui.Text(c, label).FontSize(11).TextColor(p.Muted)
		if strings.Contains(label, "估算") {
			name.Tooltip("按参考模型费率估算，不是实际账单")
		}
		ui.Text(c, value).Grow(1).MinWidth(0).SingleLine().Font(workbenchMonoFont).FontSize(11).Tooltip(value)
	})
}

// Evidence is already an observed fact or explicitly unknown; do not stack a
// presentation prefix on top of the parser's wording.
func inspectorStateEvidence(value string) string {
	value = strings.TrimSpace(value)
	for strings.HasPrefix(value, "观察到的状态：") {
		value = strings.TrimSpace(strings.TrimPrefix(value, "观察到的状态："))
	}
	return value
}

func monitorDirection(direction string) string {
	switch direction {
	case "read":
		return "读"
	case "write":
		return "写"
	case "delete":
		return "删"
	default:
		return "触碰"
	}
}
