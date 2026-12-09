package nativeui

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/amlun/agentlens/internal/guardrails"
	"github.com/amlun/agentlens/internal/store"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) renderSettings(c *ui.Context) {
	t := c.Theme()
	a.mu.RLock()
	page, theme := a.settingsPage, a.theme
	rules := append([]guardrails.Rule(nil), a.rules...)
	status := a.status
	loading, errText := a.loading, a.errorText
	indexBusy := a.indexBusy
	update, updateBusy, updateMessage, updateError := a.update, a.updateBusy, a.updateMessage, a.updateError
	query, enabledFilter := a.ruleQuery, a.ruleEnabled
	editor := a.ruleEditor
	if editor != nil {
		copy := *editor
		editor = &copy
	}
	ruleBusy, ruleError := a.ruleBusy, a.ruleError
	a.mu.RUnlock()
	queryValue := query
	modules := []auditPageModule{
		{"外观与更新", "主题、更新与隐私", "settings"}, {"审查规则", "提示条件与级别", "rules"}, {"索引维护", "日志来源与本机存储", "layers"},
	}
	heading := modules[0].label
	if page >= 0 && page < len(modules) {
		heading = modules[page].label
	}
	auditPageFrame(c, "设置", heading, fmt.Sprint(page), func() {
		auditTextButton(c, "settings-back", "返回会话 ⌘1").FontSize(12).OnClick(func() { a.setView(viewMonitor) })
	}, func() {
		auditPageModules(c, "settings-page-", modules, page, func(next int) { a.mu.Lock(); a.settingsPage = next; a.mu.Unlock() })
	}, func() {
		if loading {
			ui.Row(c).Gap(8).Children(func() {
				ui.Spinner(c)
				message := "正在读取设置…"
				if indexBusy {
					message = "正在维护本机索引…"
				}
				ui.Text(c, message).TextColor(t.TextMuted).FontSize(12)
			})
		}
		if errText != "" {
			ui.Text(c, errText).Wrap().TextColor(t.Danger).FontSize(13)
		}
		switch page {
		case settingsRules:
			a.renderRuleSettings(c, rules, queryValue, enabledFilter, ruleBusy, ruleError, editor)
		case settingsIndex:
			a.renderAgentSources(c)
			a.renderIndexSettings(c, status, loading)
		default:
			a.renderAppearanceSettings(c, theme, update, updateBusy, updateMessage, updateError)
			a.renderAttentionSettings(c)
		}
	}, func() { a.auditPageFooter(c) })
	if page == settingsRules && editor != nil && editor.Open {
		a.ruleEditorModal(c, editor)
	}
}

func (a *App) renderAppearanceSettings(c *ui.Context, theme string, update *mygo.Update, updateBusy bool, updateMessage, updateError string) {
	t := c.Theme()
	p := designPalette(c)
	auditSection(c, "appearance", "外观", "", func() {
		auditRow(c, "theme", "sun", "界面外观", "立即生效并保存在本机。", p.Accent, true, func() {
			for _, option := range []struct{ id, label string }{{"light", "浅色"}, {"dark", "深色"}, {"system", "跟随系统"}} {
				settingsThemeTile(c, option.id, option.label, theme == option.id, func() { a.setTheme(option.id) })
			}
		})
	})
	auditSection(c, "updates", "更新", "", func() {
		note := "仅安装兼容的签名更新，安装后重启。"
		if !mygo.Updater.Enabled() {
			note = "此构建未配置签名更新源。"
		}
		auditRow(c, "update", "download", "应用更新", note, designSemanticColor(c, "file-read"), false, func() {
			if update != nil {
				ui.PrimaryButton(c, "下载并安装 "+update.Version).Disabled(updateBusy).OnClick(a.installUpdate)
			}
			ui.Button(c.Key("check-updates"), map[bool]string{true: "正在检查…", false: "检查更新"}[updateBusy]).Disabled(updateBusy || !mygo.Updater.Enabled()).OnClick(a.checkForUpdate)
		})
		if updateMessage != "" || updateError != "" {
			inspectorCardDivider(c)
			ui.Column(c).FillWidth().Padding(10, 16, 12, 58).Gap(4).Children(func() {
				if updateMessage != "" {
					ui.Text(c, updateMessage).Wrap().TextColor(t.Success).FontSize(12)
				}
				if updateError != "" {
					ui.Text(c, updateError).Wrap().TextColor(t.Danger).FontSize(12)
				}
			})
		}
	})
	auditSection(c, "privacy", "隐私与数据", "", func() {
		auditRow(c, "local", "local", "本地数据边界", "解析、索引与规则都在本机完成，源日志保持不变。", designSemanticColor(c, "verify"), false, nil)
		inspectorCardDivider(c)
		auditRow(c, "share", "export", "分享前核对", "日志含提示词、命令、代码和路径，导出报告前先预览并确认脱敏范围。", p.Amber, false, nil)
	})
}

// settingsThemeTile previews the theme with a tiny window instead of a word.
func settingsThemeTile(c *ui.Context, id, label string, selected bool, choose func()) {
	p := designPalette(c)
	tile := monitorQuietButton(c.Key("theme-"+id), "").Label(label).Width(132).Padding(8).Radius(10).Border(1, colorWhen(selected, p.Accent, p.Rim)).OnClick(choose)
	if selected {
		tile.Background(p.Tint.Over(p.Card))
	}
	tile.Children(func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			light := themeSwatch{canvas: ui.RGB(246, 245, 241), sidebar: ui.RGB(236, 235, 229), card: ui.RGB(255, 255, 255), ink: ui.RGB(60, 66, 63)}
			dark := themeSwatch{canvas: ui.RGB(30, 33, 32), sidebar: ui.RGB(38, 42, 40), card: ui.RGB(47, 52, 50), ink: ui.RGB(200, 206, 202)}
			ui.Row(c).FillWidth().Height(64).Radius(7).Clip().Border(1, p.Rim).Children(func() {
				switch id {
				case "dark":
					themeMiniWindow(c, dark, p.Accent)
				case "system":
					ui.Row(c).Grow(1).FillHeight().Clip().Children(func() { themeMiniWindow(c, light, p.Accent) })
					ui.Row(c).Grow(1).FillHeight().Clip().Children(func() { themeMiniWindow(c, dark, p.Accent) })
				default:
					themeMiniWindow(c, light, p.Accent)
				}
			})
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ring := ui.Row(c).Size(14, 14).Shrink(0).Radius(7).Border(1.5, colorWhen(selected, p.Accent, p.Muted.Alpha(.6))).AlignItems(ui.Center).Justify(ui.Center)
				ring.Children(func() {
					if selected {
						ui.Box(c).Size(6, 6).Radius(3).Background(p.Accent)
					}
				})
				ui.Text(c, label).SingleLine().FontWeight(map[bool]int{true: 600, false: 400}[selected]).FontSize(12).TextColor(p.Text)
			})
		})
	})
}

type themeSwatch struct{ canvas, sidebar, card, ink ui.Color }

func themeMiniWindow(c *ui.Context, s themeSwatch, accent ui.Color) {
	ui.Row(c).Grow(1).FillHeight().Background(s.canvas).Children(func() {
		ui.Column(c).Width(26).FillHeight().Padding(8, 5).Gap(4).Background(s.sidebar).Children(func() {
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(accent)
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.35))
			ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.35))
		})
		ui.Column(c).Grow(1).FillHeight().Padding(8, 7).Gap(5).Children(func() {
			ui.Box(c).Width(34).Height(4).Radius(2).Background(s.ink.Alpha(.7))
			ui.Column(c).FillWidth().Grow(1).Padding(5).Gap(4).Radius(4).Background(s.card).Children(func() {
				ui.Box(c).FillWidth().Height(3).Radius(1.5).Background(s.ink.Alpha(.3))
				ui.Box(c).Width(22).Height(3).Radius(1.5).Background(s.ink.Alpha(.3))
			})
		})
	})
}

func (a *App) renderRuleSettings(c *ui.Context, rules []guardrails.Rule, queryValue, enabledFilter string, busy bool, errText string, editor *ruleEditorState) {
	t := c.Theme()
	p := designPalette(c)
	enabled := 0
	for _, rule := range rules {
		if rule.Enabled {
			enabled++
		}
	}
	ui.Column(c).FillWidth().Gap(18).Children(func() {
		auditSection(c, "rules-toolbar", "规则只为本机日志生成提示，不修改 Agent 配置或拦截操作", fmt.Sprintf("%d / %d 已启用", enabled, len(rules)), func() {
			ui.Row(c).FillWidth().MinWidth(0).Wrap().Padding(12, 14).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.SearchField(c.Key("rule-query"), &queryValue).Label("查找审查规则").Placeholder("搜索名称、说明或正则").Grow(1).MinWidth(180).Height(28).FontSize(12).Changed() {
					a.mu.Lock()
					a.ruleQuery = queryValue
					a.mu.Unlock()
				}
				filter := "全部状态"
				if enabledFilter == "enabled" {
					filter = "仅启用"
				} else if enabledFilter == "disabled" {
					filter = "仅停用"
				}
				if ui.Select(c.Key("rule-enabled-filter"), &filter, []string{"全部状态", "仅启用", "仅停用"}).Label("规则启用状态").Width(112).MinWidth(0).Height(28).FontSize(12).Changed() {
					switch filter {
					case "仅启用":
						filter = "enabled"
					case "仅停用":
						filter = "disabled"
					default:
						filter = "all"
					}
					a.mu.Lock()
					a.ruleEnabled = filter
					a.mu.Unlock()
				}
				auditTextButton(c, "reset-guardrail-rules", "恢复默认").FontSize(12).Disabled(busy).OnClick(a.resetRules)
				designFeedback(c, ui.Button(c.Key("new-guardrail-rule"), "").Label("＋ 新增自定义规则").Height(28).Disabled(busy).OnClick(a.newCustomRule)).Children(func() {
					ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() { designGlyph(c, "rules", 14, p.Accent); ui.Text(c, "新增规则").FontSize(12) })
				})
			})
			if errText != "" {
				inspectorCardDivider(c)
				ui.Text(c, errText).FillWidth().Padding(10, 14).Wrap().TextColor(colorWhen(strings.HasPrefix(errText, "规则已保存"), t.Success, t.Danger)).FontSize(12)
			}
		})
		groups := []struct{ id, title string }{{"security", "敏感访问与高影响操作"}, {"quality", "工程质量与供应链"}, {"cost", "成本与重复操作"}, {"custom", "自定义规则"}}
		shown := 0
		for _, group := range groups {
			var items []guardrails.Rule
			for _, rule := range rules {
				if group.id == "custom" {
					if rule.BuiltIn {
						continue
					}
				} else if !rule.BuiltIn || rule.Category != group.id {
					continue
				}
				if enabledFilter == "enabled" && !rule.Enabled || enabledFilter == "disabled" && rule.Enabled {
					continue
				}
				needle := strings.ToLower(strings.TrimSpace(queryValue))
				if needle != "" && !strings.Contains(strings.ToLower(rule.Name+" "+rule.Description+" "+rule.Pattern), needle) {
					continue
				}
				items = append(items, rule)
			}
			if len(items) == 0 {
				continue
			}
			shown += len(items)
			auditSection(c, "settings-rule-group-"+group.id, group.title, fmt.Sprintf("%d 条", len(items)), func() {
				for index, rule := range items {
					if index > 0 {
						inspectorCardDivider(c)
					}
					a.ruleRow(c, rule, busy)
				}
			})
		}
		if len(rules) == 0 {
			ui.Text(c, "暂无规则").FillWidth().Padding(12, 0).FontSize(12).TextColor(t.TextMuted)
		} else if shown == 0 {
			settingsCard(c, "没有匹配的规则", "", func() {
				ui.Button(c.Key("clear-rule-filters"), "清除筛选").OnClick(func() {
					a.mu.Lock()
					a.ruleQuery, a.ruleEnabled = "", "all"
					a.mu.Unlock()
				})
			})
		}
	})
}

func (a *App) ruleRow(c *ui.Context, rule guardrails.Rule, busy bool) {
	t := c.Theme()
	p := designPalette(c)
	width := auditContentWidth(c)
	severity := map[string]ui.Color{"p0": t.Danger, "p1": p.Amber}[rule.Severity]
	if severity == (ui.Color{}) {
		severity = p.Muted
	}
	row := ui.Row(c.Key("settings-rule-row-"+rule.ID)).FillWidth().MinWidth(0).Gap(12).Padding(14, 16).AlignItems(ui.Start)
	if width < 560 {
		row = row.Column()
	}
	row.Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).Gap(12).AlignItems(ui.Start).Children(func() {
			ui.Row(c).Width(30).Shrink(0).Padding(1, 0, 0).Children(func() {
				inspectorPill(c, "rule-severity-"+rule.ID, strings.ToUpper(rule.Severity), "", severity)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, rule.Name).Shrink(1).MinWidth(0).SingleLine().FontWeight(600).FontSize(13).TextColor(colorWhen(rule.Enabled, p.Text, p.Muted))
					if !rule.BuiltIn {
						inspectorPill(c, "rule-custom-"+rule.ID, "自定义", "", p.Violet)
					}
				})
				if rule.Description != "" {
					ui.Text(c, rule.Description).FillWidth().Wrap().FontSize(12).LineHeight(1.45).TextColor(p.Muted)
				}
				meta := ""
				if rule.ThresholdUnit != "" {
					meta = fmt.Sprintf("阈值 %s %s", strconv.FormatFloat(rule.Threshold, 'f', -1, 64), rule.ThresholdUnit)
					if rule.ThresholdUnit == "USD" {
						meta += " · 估算"
					}
				}
				if rule.Pattern != "" {
					target := "路径"
					if rule.Target == "command_regex" {
						target = "命令"
					}
					meta = target + " ~ " + rule.Pattern
				}
				if meta != "" {
					ui.Text(c, meta).FillWidth().SingleLine().Tooltip(rule.Pattern).Font(workbenchMonoFont).FontSize(11).TextColor(p.Muted)
				}
			})
		})
		ui.Row(c).Shrink(0).Gap(10).AlignItems(ui.Center).Children(func() {
			enabled := rule.Enabled
			if ui.Switch(c.Key("toggle-rule-"+rule.ID), &enabled).Label("启用 " + rule.Name).Disabled(busy).Changed() {
				rule.Enabled = enabled
				a.saveRule(rule)
			}
			auditTextButton(c, "edit-rule-"+rule.ID, "调整").FontSize(12).Disabled(busy).OnClick(func(rule guardrails.Rule) func() {
				return func() { a.editRule(rule) }
			}(rule))
			if !rule.BuiltIn {
				auditTextButton(c, "delete-rule-"+rule.ID, "删除").FontSize(12).TextColor(t.Danger).Disabled(busy).OnClick(func(id string) func() {
					return func() { a.deleteRule(id) }
				}(rule.ID))
			}
		})
	})
}

func (a *App) newCustomRule() {
	rule := guardrails.Rule{ID: fmt.Sprintf("custom_%d", timeNowUnixNano()), Name: "", Description: "", Category: "custom", Severity: "p1", Enabled: true, BuiltIn: false, Target: "path_regex"}
	a.mu.Lock()
	a.ruleEditor = &ruleEditorState{Draft: rule, Original: rule, Creating: true, Open: true}
	a.ruleError = ""
	a.mu.Unlock()
}

func (a *App) editRule(rule guardrails.Rule) {
	a.mu.Lock()
	a.ruleEditor = &ruleEditorState{Draft: rule, Original: rule, ThresholdInput: strconv.FormatFloat(rule.Threshold, 'f', -1, 64), Open: true}
	a.ruleError = ""
	a.mu.Unlock()
}

func (a *App) updateRuleDraft(update func(*guardrails.Rule)) {
	a.mu.Lock()
	if a.ruleEditor != nil {
		update(&a.ruleEditor.Draft)
		a.ruleError = ""
	}
	a.mu.Unlock()
}

func (a *App) currentRuleError() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ruleError
}

func (a *App) editorBusy() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ruleBusy
}

func (a *App) closeRuleEditor() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ruleBusy || a.ruleEditor == nil {
		return
	}
	if settingsRuleEditorChanged(a.ruleEditor) {
		a.ruleEditor.ConfirmDiscard = true
		return
	}
	a.ruleEditor = nil
	a.ruleError = ""
}

func (a *App) commitRuleEditor() {
	a.mu.Lock()
	if a.ruleEditor == nil || a.ruleBusy {
		a.mu.Unlock()
		return
	}
	rule := a.ruleEditor.Draft
	if !rule.BuiltIn {
		rule.Name = strings.TrimSpace(rule.Name)
		rule.Description = strings.TrimSpace(rule.Description)
		if rule.Name == "" {
			a.ruleError = "请填写规则名称。"
			a.mu.Unlock()
			return
		}
		if strings.TrimSpace(rule.Pattern) == "" {
			a.ruleError = "请填写匹配正则表达式。"
			a.mu.Unlock()
			return
		}
	}
	if rule.ThresholdUnit != "" {
		threshold, err := strconv.ParseFloat(strings.TrimSpace(a.ruleEditor.ThresholdInput), 64)
		if err != nil || math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 {
			a.ruleError = "阈值必须是大于或等于 0 的有效数字。"
			a.mu.Unlock()
			return
		}
		rule.Threshold = threshold
	}
	if rule.ThresholdUnit != "" && rule.ThresholdUnit != "USD" && math.Trunc(rule.Threshold) != rule.Threshold {
		a.ruleError = "次数和文件数阈值必须是整数。"
		a.mu.Unlock()
		return
	}
	if rule.Pattern != "" {
		if _, err := regexp.Compile(rule.Pattern); err != nil {
			a.ruleError = "正则表达式无效：" + err.Error()
			a.mu.Unlock()
			return
		}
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
				a.ruleError = err.Error()
				return
			}
			a.rules = rules
			a.ruleEditor = nil
			a.ruleError = "规则已保存到本机；历史统计会随索引更新。"
		})
	}()
}

func ruleChanged(a, b guardrails.Rule) bool {
	return strings.TrimSpace(a.Name) != strings.TrimSpace(b.Name) || strings.TrimSpace(a.Description) != strings.TrimSpace(b.Description) || a.Severity != b.Severity || a.Enabled != b.Enabled || a.Target != b.Target || a.Pattern != b.Pattern || a.Threshold != b.Threshold || a.ActionTemplate != b.ActionTemplate
}

func (a *App) renderIndexSettings(c *ui.Context, status *store.Status, busy bool) {
	t := c.Theme()
	p := designPalette(c)
	if status == nil {
		auditSection(c, "index-missing", "本机索引", "", func() {
			auditRow(c, "index-missing", "layers", "索引状态暂不可用", "可以重新读取，源日志不受影响。", p.Muted, false, func() {
				ui.Button(c.Key("reload-index-status"), "重新读取状态").OnClick(a.loadSettings)
			})
		})
		return
	}
	columns := 3
	if auditContentWidth(c) < 560 {
		columns = 1
	}
	ui.Grid(c).FillWidth().Columns(columns).Gap(12).Children(func() {
		auditStat(c, "indexed", "layers", "已索引会话", analyticsDigits(int64(status.IndexedSessions)), "", p.Accent, nil)
		auditStat(c, "findings", "findings", "规则命中记录", analyticsDigits(int64(status.TotalFindings)), "", p.Amber, nil)
		auditStat(c, "size", "file", "索引占用", formatBytes(status.FileSize), "", designSemanticColor(c, "file-read"), nil)
	})
	auditSection(c, "index", "本机索引", "由源日志生成，可随时重建", func() {
		ui.Row(c.Key("index-db-path")).FillWidth().MinWidth(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, "数据库路径").SingleLine().FontSize(12).TextColor(p.Muted)
				ui.Text(c, status.DBPath).FillWidth().SingleLine().Tooltip(status.DBPath).Font(workbenchMonoFont).FontSize(12).TextColor(p.Text)
			})
			monitorIconButton(c.Key("copy-index-path"), "复制", monitorCopy).OnClick(func() { mygo.Clipboard.WriteText(status.DBPath); c.Toast("数据库路径已复制") })
		})
		inspectorCardDivider(c)
		inspectorKeyValueWide(c, "synced", "最近同步", relativeWrite(status.LastSyncedAt, time.Now()))
		if status.Indexing {
			inspectorCardDivider(c)
			ui.Column(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
				ui.Textf(c, "正在索引 %d / %d 个会话…", status.IndexDone, status.IndexTotal).TextColor(p.Accent).FontSize(12)
				progress := float32(0)
				if status.IndexTotal > 0 {
					progress = float32(status.IndexDone) / float32(status.IndexTotal)
				}
				inspectorProgress(c, "index", progress, p.Accent)
			})
		}
	})
	auditSection(c, "index-actions", "维护", "", func() {
		auditRow(c, "rebuild", "refresh", "重建索引", "重新扫描源日志，原始日志与规则保留。", p.Accent, false, func() {
			ui.Button(c.Key("rebuild-index"), "重建索引").Disabled(busy || status.Indexing).OnClick(a.rebuildIndex)
		})
		inspectorCardDivider(c)
		auditRow(c, "clear", "stop", "清空索引", "删除统计与规则命中缓存；后台同步时会重新生成。", t.Danger, false, func() {
			auditTextButton(c, "clear-index", "清空索引").TextColor(t.Danger).Disabled(busy || status.Indexing).OnClick(a.clearIndex)
		})
	})
}

func inspectorKeyValueWide(c *ui.Context, key, label, value string) {
	p := designPalette(c)
	ui.Row(c.Key("kv-wide-"+key)).FillWidth().MinWidth(0).Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(p.Muted)
		ui.Text(c, value).Shrink(0).SingleLine().FontSize(12).TextColor(p.Text)
	})
}

func settingsCard(c *ui.Context, title, description string, content func()) {
	auditCard(c, "settings-card-"+title).Gap(12).Padding(16).Children(func() {
		ui.Text(c, title).FontWeight(600).FontSize(14).Tooltip(description)
		content()
	})
}

func timeNowUnixNano() int64 { return time.Now().UnixNano() }
